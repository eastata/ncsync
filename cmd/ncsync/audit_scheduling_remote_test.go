package main

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"ncsync/internal/audit"
	"ncsync/internal/dav"
	"ncsync/internal/resource"
	"ncsync/internal/state"
)

func TestAuditSchedulingRemote(t *testing.T) {
	fixture := newAuditSchedulingFixture(t)
	remote := newAuditSchedulingControlledRemote(map[string][]byte{
		"/a-first":  []byte("first matching local audit body"),
		"/b-second": []byte("second matching local audit body"),
	})
	plan, err := resource.Derive(resource.Requested{}, resource.Host{CPUs: 1, DescriptorLimit: 64})
	if err != nil {
		t.Fatal(err)
	}
	fixture.engine.auditor, err = audit.New(fixture.repository, fixture.local, remote,
		audit.Options{Admission: resource.NewAdmission(plan), BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		remote.releaseAll()
		fixture.close()
	}()

	fixture.started = true
	go func() {
		defer close(fixture.done)
		fixture.engine.runAuditLoopWithTicks(fixture.ctx, state.AuditRemote, func(error) {}, fixture.ticks)
	}()
	fixture.engine.auditGate.Resume()
	fixture.tick(t)
	first := remote.awaitOpen(t, "/a-first")
	awaitAuditSchedulingSignal(t, first.entered, "/a-first", "first remote body read")

	for transition := 0; transition < 3; transition++ {
		fixture.engine.auditGate.Pause()
		fixture.engine.auditGate.Resume()
		assertRemoteStillOpen(t, remote, first, transition+1)
	}
	if got := remote.openSnapshot(); len(got) != 1 || got[0] != "/a-first" {
		t.Fatalf("remote opens across three pause/resume transitions = %v, want only [/a-first]", got)
	}

	fixture.engine.auditGate.Pause()
	first.releaseRead()
	awaitAuditSchedulingSignal(t, first.closed, "/a-first", "first remote body close")
	awaitAuditSchedulingAdvance(t, fixture.repository.advanced, "/a-first")

	snapshot := auditSchedulingRemoteSnapshot(fixture.repository)
	if len(snapshot.advances) != 1 || snapshot.advances[0].kind != state.AuditRemote ||
		snapshot.advances[0].path != "/a-first" || snapshot.advances[0].seen != 1 ||
		snapshot.advances[0].missed != 0 || snapshot.advances[0].complete {
		t.Fatalf("remote cursor advances = %+v, want exactly one successful advance for /a-first", snapshot.advances)
	}
	if !snapshot.progress.CursorValid || snapshot.progress.Cursor != "/a-first" {
		t.Fatalf("remote progress = %+v, want cursor /a-first", snapshot.progress)
	}
	if got := remote.openSnapshot(); len(got) != 1 || got[0] != "/a-first" {
		t.Fatalf("remote opens while final-pause admission is closed = %v, want only [/a-first]", got)
	}
	select {
	case path := <-remote.opened:
		t.Fatalf("opened next remote body while gate paused: %s", path)
	default:
	}

	fixture.engine.auditGate.Resume()
	fixture.tick(t)
	second := remote.awaitOpen(t, "/b-second")
	awaitAuditSchedulingSignal(t, second.entered, "/b-second", "second remote body read after later tick")

	remote.releaseAll()
	fixture.close()
	final := auditSchedulingRemoteSnapshot(fixture.repository)
	if len(final.advances) != 1 || final.progress.Cursor != "/a-first" || !final.progress.CursorValid {
		t.Fatalf("remote progress after canceling second read = %+v, advances %+v; want only /a-first advanced",
			final.progress, final.advances)
	}
}

func assertRemoteStillOpen(t *testing.T, remote *auditSchedulingControlledRemote, body *auditSchedulingControlledBody, transition int) {
	t.Helper()
	select {
	case path := <-body.closed:
		t.Fatalf("remote body closed during pause/resume transition %d: %s", transition, path)
	default:
	}
	if body.contextErr() != nil {
		t.Fatalf("remote audit context canceled during pause/resume transition %d: %v", transition, body.contextErr())
	}
	if got := remote.openSnapshot(); len(got) != 1 || got[0] != "/a-first" {
		t.Fatalf("remote opens during pause/resume transition %d = %v, want only [/a-first]", transition, got)
	}
}

type auditSchedulingControlledRemote struct {
	auditFollowUp
	mu     sync.Mutex
	bodies map[string]*auditSchedulingControlledBody
	opens  []string
	opened chan string
}

func newAuditSchedulingControlledRemote(contents map[string][]byte) *auditSchedulingControlledRemote {
	bodies := make(map[string]*auditSchedulingControlledBody, len(contents))
	for path, content := range contents {
		bodies[path] = &auditSchedulingControlledBody{
			path: path, content: append([]byte(nil), content...),
			entered: make(chan string, 1), closed: make(chan string, 1), release: make(chan struct{}),
		}
	}
	return &auditSchedulingControlledRemote{bodies: bodies, opened: make(chan string, len(contents))}
}

func (r *auditSchedulingControlledRemote) OpenAudit(ctx context.Context, path string) (*dav.AuditResponse, error) {
	r.mu.Lock()
	body := r.bodies[path]
	if body == nil {
		r.mu.Unlock()
		return nil, errors.New("unexpected remote audit path")
	}
	body.ctx = ctx
	r.opens = append(r.opens, path)
	r.mu.Unlock()
	r.opened <- path
	return &dav.AuditResponse{Body: body, StatusCode: 200, ContentLength: int64(len(body.content))}, nil
}

func (r *auditSchedulingControlledRemote) awaitOpen(t *testing.T, want string) *auditSchedulingControlledBody {
	t.Helper()
	awaitAuditSchedulingSignal(t, r.opened, want, "remote body open")
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bodies[want]
}

func (r *auditSchedulingControlledRemote) openSnapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.opens...)
}

func (r *auditSchedulingControlledRemote) releaseAll() {
	r.mu.Lock()
	bodies := make([]*auditSchedulingControlledBody, 0, len(r.bodies))
	for _, body := range r.bodies {
		bodies = append(bodies, body)
	}
	r.mu.Unlock()
	for _, body := range bodies {
		body.releaseRead()
	}
}

type auditSchedulingControlledBody struct {
	path    string
	content []byte
	offset  int
	ctx     context.Context

	entered     chan string
	closed      chan string
	release     chan struct{}
	enterOnce   sync.Once
	closeOnce   sync.Once
	releaseOnce sync.Once
}

func (b *auditSchedulingControlledBody) Read(p []byte) (int, error) {
	b.enterOnce.Do(func() {
		b.entered <- b.path
		<-b.release
	})
	if b.offset == len(b.content) {
		return 0, io.EOF
	}
	n := copy(p, b.content[b.offset:])
	b.offset += n
	return n, nil
}

func (b *auditSchedulingControlledBody) Close() error {
	b.closeOnce.Do(func() { b.closed <- b.path })
	return nil
}

func (b *auditSchedulingControlledBody) releaseRead() {
	b.releaseOnce.Do(func() { close(b.release) })
}

func (b *auditSchedulingControlledBody) contextErr() error {
	if b.ctx == nil {
		return errors.New("remote body was not opened")
	}
	return b.ctx.Err()
}

func auditSchedulingRemoteSnapshot(repository *auditSchedulingRepository) auditSchedulingSnapshot {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	return auditSchedulingSnapshot{
		progress: repository.progress[state.AuditRemote],
		advances: append([]auditSchedulingAdvance(nil), repository.advances...),
		repairs:  append([]string(nil), repository.repairs...),
	}
}
