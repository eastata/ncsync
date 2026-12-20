//go:build linux

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/dav"
	"ncsync/internal/publisher"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const auditOverlapDeadline = 20 * time.Second

// auditOverlapLinuxFixture owns real guarded storage and the production staging
// and publication path used by Linux audit-overlap regressions.
type auditOverlapLinuxFixture struct {
	root      string // allocation root; the published mirror is root/mirror
	guard     *volume.Guard
	repo      *state.Repository
	stager    *staging.Manager
	publisher *publisher.Publisher
	admission *resource.Admission
}

func newAuditOverlapLinuxFixture(t *testing.T) *auditOverlapLinuxFixture {
	t.Helper()
	generation, root := storageFixture(t)
	guard, err := volume.Open(generation)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := state.CreateRepository(guard, 0, state.Options{})
	if err != nil {
		if closeErr := guard.Close(); closeErr != nil {
			t.Errorf("close audit-overlap guard after repository creation failure: %v", closeErr)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(repo.Close(), guard.Close()); err != nil {
			t.Errorf("close audit-overlap storage: %v", err)
		}
	})

	plan, err := resource.Derive(generation.ResourceRequest(), resource.Host{
		CPUs: 1, DescriptorLimit: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	admission := resource.NewAdmission(plan)
	stager, err := staging.NewManager(guard, repo, admission,
		staging.Policy{RecoveryBytes: 1 << 20, RecoveryInodes: 16})
	if err != nil {
		t.Fatal(err)
	}
	published, err := publisher.New(guard, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := published.Replay(context.Background()); err != nil {
		t.Fatalf("replay initial audit-overlap publications: %v", err)
	}
	return &auditOverlapLinuxFixture{
		root: root, guard: guard, repo: repo, stager: stager, publisher: published,
		admission: admission,
	}
}

func (f *auditOverlapLinuxFixture) publish(
	ctx context.Context,
	entry state.Entry,
	payload []byte,
) (state.Entry, error) {
	if entry.Path == "" || entry.Kind != state.EntryFile || entry.Validator == "" {
		return state.Entry{}, fmt.Errorf("invalid audit-overlap publication entry: %+v", entry)
	}
	digest := sha256.Sum256(payload)
	entry.Digest = append([]byte(nil), digest[:]...)
	entry.RemoteSize = int64(len(payload))
	entry.RemoteSizeKnown = true
	entry.Owned = true

	artifact, err := f.stager.Create(ctx, staging.Owner{
		Path: entry.Path, SourceIdentity: "audit-overlap-fixture:" + entry.Path,
		Validator: entry.Validator,
	}, int64(len(payload)))
	if err != nil {
		return state.Entry{}, fmt.Errorf("create audit-overlap staged artifact: %w", err)
	}
	n, writeErr := artifact.Write(ctx, payload)
	if writeErr != nil || n != len(payload) {
		return state.Entry{}, errors.Join(
			fmt.Errorf("write audit-overlap staged artifact: wrote %d/%d bytes: %w", n, len(payload), writeErr),
			artifact.Close(),
		)
	}
	if err := artifact.SyncCheckpoint(ctx, digest[:]); err != nil {
		return state.Entry{}, errors.Join(
			fmt.Errorf("sync audit-overlap staged artifact checkpoint: %w", err),
			artifact.Close(),
		)
	}
	ref := artifact.Ref()
	if err := artifact.Close(); err != nil {
		return state.Entry{}, fmt.Errorf("close audit-overlap staged artifact: %w", err)
	}
	if err := f.publisher.PublishFile(ctx, entry, ref); err != nil {
		return state.Entry{}, fmt.Errorf("publish audit-overlap file %q: %w", entry.Path, err)
	}
	return entry, nil
}

func readAuditOverlapGuardedFile(t *testing.T, guard *volume.Guard, path string) []byte {
	t.Helper()
	file, err := (audit.GuardedLocalFiles{Guard: guard}).OpenMirrorFile(path)
	if err != nil {
		t.Fatalf("open guarded audit-overlap mirror file %q: %v", path, err)
	}
	content, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read guarded audit-overlap mirror file %q: read=%v close=%v", path, readErr, closeErr)
	}
	return content
}

type auditOverlapRemote struct {
	auditFollowUp
	path    string
	content []byte
	opened  chan string
	body    *auditOverlapBody
}

func newAuditOverlapRemote(path string, content []byte) *auditOverlapRemote {
	body := &auditOverlapBody{
		content: append([]byte(nil), content...),
		entered: make(chan struct{}),
		release: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	return &auditOverlapRemote{
		path: path, content: append([]byte(nil), content...),
		opened: make(chan string, 1), body: body,
	}
}

func (r *auditOverlapRemote) OpenAudit(ctx context.Context, path string) (*dav.AuditResponse, error) {
	if path != r.path {
		return nil, fmt.Errorf("unexpected audit-overlap remote path %q, want %q", path, r.path)
	}
	r.body.setContext(ctx)
	r.opened <- path
	return &dav.AuditResponse{
		Body: r.body, StatusCode: 200, ContentLength: int64(len(r.content)),
	}, nil
}

func (r *auditOverlapRemote) release() {
	r.body.releaseRead()
}

type auditOverlapBody struct {
	mu      sync.Mutex
	ctx     context.Context
	content []byte
	offset  int

	entered     chan struct{}
	release     chan struct{}
	closed      chan struct{}
	enterOnce   sync.Once
	releaseOnce sync.Once
	closeOnce   sync.Once
}

func (b *auditOverlapBody) setContext(ctx context.Context) {
	b.mu.Lock()
	b.ctx = ctx
	b.mu.Unlock()
}

func (b *auditOverlapBody) Read(p []byte) (int, error) {
	b.enterOnce.Do(func() {
		close(b.entered)
		b.mu.Lock()
		ctx := b.ctx
		b.mu.Unlock()
		select {
		case <-b.release:
		case <-ctx.Done():
		}
	})
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return 0, b.ctx.Err()
	}
	if b.offset == len(b.content) {
		return 0, io.EOF
	}
	n := copy(p, b.content[b.offset:])
	b.offset += n
	return n, nil
}

func (b *auditOverlapBody) Close() error {
	b.closeOnce.Do(func() { close(b.closed) })
	return nil
}

func (b *auditOverlapBody) releaseRead() {
	b.releaseOnce.Do(func() { close(b.release) })
}

func awaitAuditOverlapSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	timer := time.NewTimer(auditOverlapDeadline)
	defer timer.Stop()
	select {
	case <-signal:
	case <-timer.C:
		t.Fatalf("timed out waiting for audit-overlap %s", name)
	}
}
