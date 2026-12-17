package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/state"
)

var (
	auditStart = time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC)
	notFound   = &dav.StatusError{Method: "PROPFIND", Code: http.StatusNotFound, Status: "404 Not Found"}
)

// shiftingRepository serves a stale page: by the time an item is checked, the
// durable entry may differ from, or be missing compared with, what was paged.
type shiftingRepository struct {
	*auditRepository
	now map[string]*state.Entry
}

func (r shiftingRepository) GetEntry(ctx context.Context, path string) (state.Entry, bool, error) {
	if entry, changed := r.now[path]; changed {
		if entry == nil {
			return state.Entry{}, false, nil
		}
		return *entry, true, nil
	}
	return r.auditRepository.GetEntry(ctx, path)
}

func finishPass(t *testing.T, auditor *Auditor, kind int) {
	t.Helper()
	for range 1000 {
		result, err := auditor.RunBatch(context.Background(), kind)
		if err != nil {
			t.Fatal(err)
		}
		if result.CycleComplete {
			return
		}
	}
	t.Fatal("audit pass did not finish")
}

func TestExpectedChangesDoNotBlockThePass(t *testing.T) {
	body, edited := []byte("recorded"), []byte("edited on the server")
	updated := auditEntry("file", edited)
	for name, arrange := range map[string]func(*auditRepository, *auditRemote, map[string]*state.Entry){
		"deletion pending": func(repo *auditRepository, remote *auditRemote, _ map[string]*state.Entry) {
			remote.err = errors.New("404")
			repo.absent = map[string]bool{"file": true}
		},
		"gone before reconciliation noticed": func(_ *auditRepository, remote *auditRemote, _ map[string]*state.Entry) {
			remote.err = errors.New("404")
			remote.listErrors = map[string]error{"file": notFound}
		},
		"edited before reconciliation noticed": func(_ *auditRepository, remote *auditRemote, _ map[string]*state.Entry) {
			remote.body = edited
			remote.etags = map[string]string{"file": `"new"`}
		},
		"download pending": func(repo *auditRepository, remote *auditRemote, _ map[string]*state.Entry) {
			remote.body = edited
			repo.work = map[string]state.Work{"file": {Path: "file", Kind: state.WorkContent}}
		},
		"downloaded while being checked": func(_ *auditRepository, remote *auditRemote, now map[string]*state.Entry) {
			remote.body = edited
			now["file"] = &updated
		},
		"removed while being checked": func(_ *auditRepository, remote *auditRemote, now map[string]*state.Entry) {
			remote.err = errors.New("404")
			now["file"] = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &auditRepository{entries: []state.Entry{auditEntry("file", body)}}
			remote := &auditRemote{body: body}
			current := map[string]*state.Entry{}
			arrange(repo, remote, current)
			auditor := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, auditStart)
			auditor.repository = shiftingRepository{repo, current}

			finishPass(t, auditor, state.AuditRemote)

			if repo.progress.LastMissed != 0 || repo.progress.LastComplete != auditStart.UnixNano() || len(repo.repairs) != 0 {
				t.Fatalf("progress=%+v repairs=%v; want a complete pass and no repair", repo.progress, repo.repairs)
			}
		})
	}
}

func TestUnexplainedFailuresStillCount(t *testing.T) {
	body := []byte("recorded")
	for name, tc := range map[string]struct {
		arrange func(*auditRepository, *auditRemote)
		repairs int
	}{
		"download fails for an unchanged file": {arrange: func(_ *auditRepository, remote *auditRemote) {
			remote.err = errors.New("423 Locked")
		}},
		"bytes drift without an ETag change": {repairs: 1, arrange: func(_ *auditRepository, remote *auditRemote) {
			remote.body = []byte("rotten!!")
		}},
		"server cannot confirm a change": {arrange: func(_ *auditRepository, remote *auditRemote) {
			remote.err = errors.New("timeout")
			remote.listErrors = map[string]error{"file": errors.New("timeout")}
		}},
		"everything answers 404": {arrange: func(_ *auditRepository, remote *auditRemote) {
			remote.err = errors.New("404")
			remote.listErrors = map[string]error{"file": notFound, "": notFound}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &auditRepository{entries: []state.Entry{auditEntry("file", body)}}
			remote := &auditRemote{body: body}
			tc.arrange(repo, remote)

			finishPass(t, makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, auditStart), state.AuditRemote)

			if repo.progress.LastMissed != 1 || repo.progress.LastComplete != 0 || len(repo.repairs) != tc.repairs {
				t.Fatalf("progress=%+v repairs=%v; want one unverified file and %d repairs", repo.progress, repo.repairs, tc.repairs)
			}
		})
	}
}

// failingOnce returns a three-file mirror whose "b" cannot be downloaded.
func failingOnce(t *testing.T) (*auditRepository, *auditRemote, []byte) {
	t.Helper()
	body := []byte("recorded")
	repo := &auditRepository{entries: []state.Entry{auditEntry("a", body), auditEntry("b", body), auditEntry("c", body)}}
	remote := &auditRemote{body: body, responses: map[string]*dav.AuditResponse{
		"b": {Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: 503},
	}}
	return repo, remote, body
}

func TestOnlyUnverifiedFilesAreRetried(t *testing.T) {
	repo, remote, body := failingOnce(t)
	clock := auditStart
	auditor := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, auditStart)
	auditor.now = func() time.Time { return clock }
	run := func() BatchResult {
		t.Helper()
		result, err := auditor.RunBatch(context.Background(), state.AuditRemote)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	finishPass(t, auditor, state.AuditRemote)

	if result := run(); result.Examined != 0 || len(remote.paths) != 3 {
		t.Fatalf("retried before the delay: %+v %v", result, remote.paths)
	}
	clock = clock.Add(61 * time.Minute)
	remote.responses = map[string]*dav.AuditResponse{"b": {Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: 503}}
	if result := run(); result.Examined != 1 || result.Missed != 1 || repo.progress.LastMissed != 1 {
		t.Fatalf("persistent failure: %+v progress=%+v", result, repo.progress)
	}
	if result := run(); result.Examined != 0 {
		t.Fatalf("failed retry was not rescheduled: %+v", result)
	}
	clock = clock.Add(61 * time.Minute)
	remote.responses, remote.body = nil, body
	if result := run(); result.Examined != 1 || result.Missed != 0 {
		t.Fatalf("successful retry: %+v", result)
	}
	if got := strings.Join(remote.paths, ","); got != "a,b,c,b,b" {
		t.Fatalf("downloads = %s; want only b read again", got)
	}
	if repo.progress.LastMissed != 0 || repo.progress.LastComplete != auditStart.UnixNano() {
		t.Fatalf("progress=%+v; want the pass complete as of when it finished", repo.progress)
	}
}

func TestRememberedFailuresDoNotDelayTheNextFullPass(t *testing.T) {
	repo, remote, _ := failingOnce(t)
	clock := auditStart
	auditor := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, auditStart)
	auditor.now = func() time.Time { return clock }
	finishPass(t, auditor, state.AuditRemote)

	clock = clock.Add(31 * 24 * time.Hour)
	remote.responses = nil
	finishPass(t, auditor, state.AuditRemote)

	if got := strings.Join(remote.paths, ","); got != "a,b,c,a,b,c" || repo.progress.LastMissed != 0 {
		t.Fatalf("downloads=%s progress=%+v; want a full pass at the target age", got, repo.progress)
	}
}

func TestRestartRepeatsTheWholePass(t *testing.T) {
	repo, remote, _ := failingOnce(t)
	finishPass(t, makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, auditStart), state.AuditRemote)
	remote.responses = nil

	restarted := makeAuditor(t, repo, &auditLocalFiles{}, remote, 8, auditStart.Add(61*time.Minute))
	finishPass(t, restarted, state.AuditRemote)

	if got := strings.Join(remote.paths, ","); got != "a,b,c,a,b,c" || repo.progress.LastMissed != 0 {
		t.Fatalf("downloads=%s progress=%+v; want a full pass after restart", got, repo.progress)
	}
}

func TestTooManyFailuresRepeatTheWholePass(t *testing.T) {
	repo := &auditRepository{}
	for i := range maxRemembered + 1 {
		repo.entries = append(repo.entries, auditEntry(fmt.Sprintf("%04d", i), []byte("x")))
	}
	remote := &auditRemote{err: errors.New("503")}
	clock := auditStart
	auditor := makeAuditor(t, repo, &auditLocalFiles{}, remote, 32, auditStart)
	auditor.now = func() time.Time { return clock }
	finishPass(t, auditor, state.AuditRemote)

	clock = clock.Add(61 * time.Minute)
	finishPass(t, auditor, state.AuditRemote)

	if len(remote.paths) != 2*(maxRemembered+1) {
		t.Fatalf("downloads = %d; want two full passes", len(remote.paths))
	}
}

func TestLocalScrubOnlyExcusesChangesToLocalBytes(t *testing.T) {
	for name, tc := range map[string]struct {
		files   map[string]*auditFile
		missed  int64
		repairs int
	}{
		"missing while being removed": {},
		"corrupt during a removal hold": {missed: 1, repairs: 1, files: map[string]*auditFile{"file": {
			reader: strings.NewReader("rotten!!"),
			stats:  []os.FileInfo{auditFileInfo{size: 8, mode: 0o600}},
		}}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &auditRepository{entries: []state.Entry{auditEntry("file", []byte("recorded"))}, absent: map[string]bool{"file": true}}

			finishPass(t, makeAuditor(t, repo, &auditLocalFiles{files: tc.files}, &auditRemote{}, 8, auditStart), state.AuditLocal)

			if repo.progress.LastMissed != tc.missed || len(repo.repairs) != tc.repairs {
				t.Fatalf("progress=%+v repairs=%v", repo.progress, repo.repairs)
			}
		})
	}
}

// Every failed path must reach the operator: repeated warnings would not.
func TestEveryFailedPathIsLogged(t *testing.T) {
	var sink bytes.Buffer
	logger, handler := diagnostics.NewLogger(&sink, diagnostics.LogOptions{})
	repo := &auditRepository{entries: []state.Entry{auditEntry("docs/one", nil), auditEntry("docs/two", nil)}}
	auditor := makeAuditor(t, repo, &auditLocalFiles{}, &auditRemote{err: errors.New("423 Locked")}, 8, auditStart)
	auditor.logger = logger

	finishPass(t, auditor, state.AuditRemote)
	if err := handler.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`docs/one`, `docs/two`, "423 Locked"} {
		if !strings.Contains(sink.String(), want) {
			t.Errorf("log lacks %q: %s", want, sink.String())
		}
	}
}
