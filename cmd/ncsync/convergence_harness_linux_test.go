//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/publisher"
	"ncsync/internal/reconcile"
	"ncsync/internal/resource"
	"ncsync/internal/state"
	"ncsync/internal/transfer"
)

// This file is a convergence harness. It runs the production reconciler,
// repository, transfer, staging and publisher against an in-memory Nextcloud
// model, faking only the network. The product contract it checks is the
// end-user one: after any sequence of legitimate server-side changes stops,
// the local mirror becomes an exact copy of the server tree, with no work
// retried forever and no removed file kept.

const convBaseMTime = 1_700_000_000

type convNode struct {
	dir       bool
	encrypted bool
	id        string
	etag      int
	mtime     int64
	content   []byte
}

// convRemote models the parts of Nextcloud that the mirror observes: stable
// file ids across moves, new ids when something is recreated, and etags that
// change on every ancestor of a changed path.
type convRemote struct {
	mu        sync.Mutex
	admission *resource.Admission
	nodes     map[string]*convNode
	ids, tick int

	// Hooks let a test change the server in the middle of a reconciliation
	// pass: they run, without the model lock held, when the mirror asks.
	// maintain runs during every listing, as concurrent maintenance may.
	maintain func()

	onList func(path string)
	onOpen func(path string)

	listErrors map[string]error // directories the server currently fails to list
}

func newConvRemote(admission *resource.Admission) *convRemote {
	remote := &convRemote{admission: admission, nodes: map[string]*convNode{}}
	remote.nodes[""] = &convNode{dir: true, id: "id-root", etag: 1, mtime: convBaseMTime}
	return remote
}

func (r *convRemote) nextIDLocked() string { r.ids++; return fmt.Sprintf("id-%d", r.ids) }
func (r *convRemote) touchLocked() int     { r.tick++; return r.tick }

func (r *convRemote) bumpAncestorsLocked(path string) {
	for current := path; current != ""; {
		current = parentOf(current)
		r.nodes[current].etag = r.touchLocked()
	}
}

// ensureParentsLocked creates missing parent directories. It reports false when
// a parent exists as a file, which a real server would also refuse.
func (r *convRemote) ensureParentsLocked(path string) bool {
	parent := parentOf(path)
	if parent == "" {
		return true
	}
	if node, ok := r.nodes[parent]; ok {
		return node.dir
	}
	if !r.ensureParentsLocked(parent) {
		return false
	}
	r.nodes[parent] = &convNode{dir: true, id: r.nextIDLocked(), etag: r.touchLocked(), mtime: convBaseMTime + int64(r.tick)}
	return true
}

func (r *convRemote) removeSubtreeLocked(path string) {
	for name := range r.nodes {
		if name == path || strings.HasPrefix(name, path+"/") {
			delete(r.nodes, name)
		}
	}
}

// Mkdir creates path and any missing parents.
func (r *convRemote) Mkdir(path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.nodes[path]; exists || path == "" || !r.ensureParentsLocked(path) {
		return false
	}
	r.nodes[path] = &convNode{dir: true, id: r.nextIDLocked(), etag: r.touchLocked(), mtime: convBaseMTime + int64(r.tick)}
	r.bumpAncestorsLocked(path)
	return true
}

// Put creates or modifies a file. Modifying keeps the file id.
func (r *convRemote) Put(path string, content []byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if path == "" || !r.ensureParentsLocked(path) {
		return false
	}
	node, exists := r.nodes[path]
	if exists && node.dir {
		return false
	}
	if !exists {
		node = &convNode{id: r.nextIDLocked()}
		r.nodes[path] = node
	}
	node.content = append([]byte(nil), content...)
	node.etag = r.touchLocked()
	node.mtime = convBaseMTime + int64(r.tick)
	r.bumpAncestorsLocked(path)
	return true
}

// Remove deletes a file or a whole directory tree.
func (r *convRemote) Remove(path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.nodes[path]; !exists || path == "" {
		return false
	}
	r.removeSubtreeLocked(path)
	r.bumpAncestorsLocked(path)
	return true
}

// Move renames a file or directory tree, preserving every file id.
func (r *convRemote) Move(from, to string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.nodes[from]; !exists || from == "" || to == "" || to == from || strings.HasPrefix(to, from+"/") {
		return false
	}
	if _, taken := r.nodes[to]; taken || !r.ensureParentsLocked(to) {
		return false
	}
	moved := map[string]*convNode{}
	for name, node := range r.nodes {
		if name == from || strings.HasPrefix(name, from+"/") {
			moved[to+strings.TrimPrefix(name, from)] = node
			delete(r.nodes, name)
		}
	}
	for name, node := range moved {
		r.nodes[name] = node
	}
	r.bumpAncestorsLocked(from)
	r.bumpAncestorsLocked(to)
	return true
}

// Replace deletes path and creates a new object of the other kind (or a new
// object of the same kind) at the same name, with a new id.
func (r *convRemote) Replace(path string, dir bool, content []byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.nodes[path]; !exists || path == "" {
		return false
	}
	r.removeSubtreeLocked(path)
	node := &convNode{dir: dir, id: r.nextIDLocked(), etag: r.touchLocked(), mtime: convBaseMTime + int64(r.tick)}
	if !dir {
		node.content = append([]byte(nil), content...)
	}
	r.nodes[path] = node
	r.bumpAncestorsLocked(path)
	return true
}

// SetEncrypted marks an existing directory as end-to-end encrypted or not.
func (r *convRemote) SetEncrypted(path string, encrypted bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	node, exists := r.nodes[path]
	if !exists || !node.dir || path == "" {
		return false
	}
	node.encrypted = encrypted
	node.etag = r.touchLocked()
	r.bumpAncestorsLocked(path)
	return true
}

func (r *convRemote) Exists(path string) (exists, dir bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	node, ok := r.nodes[path]
	return ok, ok && node.dir
}

// Paths lists every non-root path, optionally restricted to one kind.
func (r *convRemote) Paths(kind string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for name, node := range r.nodes {
		if name == "" || (kind == "dir" && !node.dir) || (kind == "file" && node.dir) {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func convDigest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:8])
}

// Snapshot describes the tree the mirror must reproduce. Directories hidden
// behind encryption are expected to be absent below the encrypted directory.
func (r *convRemote) Snapshot() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]string{}
	for name, node := range r.nodes {
		if name == "" {
			continue
		}
		out[name] = "file:" + convDigest(node.content)
		if node.dir {
			out[name] = "dir"
		}
	}
	return out
}

func (r *convRemote) entryLocked(name string, node *convNode) dav.Entry {
	validator := fmt.Sprintf(`"e%d"`, node.etag)
	entry := dav.Entry{Path: name, IsDir: node.dir, ETag: validator, HTTPETag: validator, MTime: node.mtime, FileID: node.id, Encrypted: node.encrypted}
	if node.dir {
		entry.Size = -1
	} else {
		entry.Size = int64(len(node.content))
	}
	return entry
}

func convNotFound(method, path string) error {
	return &dav.StatusError{Method: method, Path: path, Code: http.StatusNotFound, Status: "404 Not Found"}
}

// SetListError makes the server fail every listing of path until it is cleared
// with a nil error, as a struggling or misconfigured server would.
func (r *convRemote) SetListError(path string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.listErrors == nil {
		r.listErrors = map[string]error{}
	}
	if err == nil {
		delete(r.listErrors, path)
		return
	}
	r.listErrors[path] = err
}

func (r *convRemote) ListTo(ctx context.Context, name string, depth int, fn func(dav.Entry) error) error {
	if r.onList != nil {
		r.onList(name)
	}
	if r.maintain != nil {
		r.maintain()
	}
	r.mu.Lock()
	if err := r.listErrors[name]; err != nil {
		r.mu.Unlock()
		return err
	}
	self, found := r.nodes[name]
	var entries []dav.Entry
	if found {
		entries = append(entries, r.entryLocked(name, self))
		if depth >= 1 && self.dir {
			var children []string
			for childPath := range r.nodes {
				if childPath != "" && parentOf(childPath) == name {
					children = append(children, childPath)
				}
			}
			sort.Strings(children)
			for _, childPath := range children {
				entries = append(entries, r.entryLocked(childPath, r.nodes[childPath]))
			}
		}
	}
	r.mu.Unlock()
	if !found {
		return convNotFound("PROPFIND", name)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(entry); err != nil {
			return err
		}
	}
	return nil
}

func (r *convRemote) RootIdentity() string           { return "convergence-root" }
func (r *convRemote) Admission() *resource.Admission { return r.admission }
func (r *convRemote) hookOpen(path string) {
	if r.onOpen != nil {
		r.onOpen(path)
	}
}

func (r *convRemote) OpenDownload(_ context.Context, name string, options dav.DownloadOptions) (*dav.DownloadResponse, error) {
	r.hookOpen(name)
	r.mu.Lock()
	node, found := r.nodes[name]
	var content []byte
	if found && !node.dir {
		content = append([]byte(nil), node.content...)
	}
	r.mu.Unlock()
	if !found || node.dir {
		return nil, convNotFound("GET", name)
	}
	if options.Offset != 0 {
		return nil, errors.New("convergence server does not support ranged reads")
	}
	return &dav.DownloadResponse{
		Body: io.NopCloser(bytes.NewReader(content)), StatusCode: http.StatusOK, Status: "200 OK",
		ContentLength: int64(len(content)),
	}, nil
}

// convLocalSnapshot walks the published mirror on disk.
func convLocalSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	base := filepath.Join(root, "mirror")
	out := map[string]string{}
	err := filepath.WalkDir(base, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(base, name)
		if err != nil || relative == "." {
			return err
		}
		key := filepath.ToSlash(relative)
		switch {
		case entry.IsDir():
			out[key] = "dir"
		case entry.Type().IsRegular():
			content, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			out[key] = "file:" + convDigest(content)
		default:
			out[key] = "other"
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk published mirror: %v", err)
	}
	return out
}

func convDiff(want, got map[string]string) string {
	var lines []string
	for name, value := range want {
		switch have, ok := got[name]; {
		case !ok:
			lines = append(lines, fmt.Sprintf("  missing locally: %s (%s)", name, value))
		case have != value:
			lines = append(lines, fmt.Sprintf("  differs: %s server=%s local=%s", name, value, have))
		}
	}
	for name, value := range got {
		if _, ok := want[name]; !ok {
			lines = append(lines, fmt.Sprintf("  kept after removal on the server: %s (%s)", name, value))
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

type convHarness struct {
	t      *testing.T
	ctx    context.Context
	fx     *auditOverlapLinuxFixture
	remote *convRemote
	clock  *nestedRemovalClock
	rec    *reconcile.Reconciler
	passes int
	trace  []string // server-side changes applied so far, for failure reports
	// extra is local content the mirror must keep because it never owned it.
	extra map[string]string
}

func newConvHarness(t *testing.T) *convHarness {
	t.Helper()
	fx := newAuditOverlapLinuxFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	remote := newConvRemote(fx.admission)
	clock := &nestedRemovalClock{wall: time.Unix(1_800_000_000, 0), mono: time.Hour}
	transferer, err := transfer.New(remote, fx.repo, transfer.ManagerAdapter{Manager: fx.stager}, fx.publisher,
		transfer.Options{Admission: fx.admission, Now: clock.Now})
	if err != nil {
		t.Fatalf("create transfer: %v", err)
	}
	rec, err := reconcile.New(fx.repo, remote, transferer.Process, reconcile.Options{
		Workers: convWorkers(), Now: clock.Now, MonotonicNow: clock.Monotonic,
		DeleteRemote: true, PolicyGeneration: 31,
		Publisher: fx.publisher, Directories: fx.publisher,
	})
	if err != nil {
		t.Fatalf("create reconciler: %v", err)
	}
	remote.maintain = func() {
		if _, _, err := fx.repo.ReclaimSupersededScans(ctx, 512, 8192); err != nil {
			t.Errorf("reclaim superseded scans: %v", err)
		}
	}
	return &convHarness{t: t, ctx: ctx, fx: fx, remote: remote, clock: clock, rec: rec, extra: map[string]string{}}
}

func (h *convHarness) advance(d time.Duration) { h.clock.Advance(d) }

// pass runs one reconciliation pass the way the poll loop does. A one-second
// coverage deferral is retried at once; an ordinary item failure (for example a
// download that raced a server-side change) is returned for the caller to
// ignore, because the item is retried on a later pass. A publisher recovery
// signal is fatal: in production it rebuilds the engine, which resets every
// deletion hold, so it must never be provoked by a legitimate server change.
func (h *convHarness) pass() error {
	h.t.Helper()
	h.passes++
	var err error
	for attempt := 0; attempt < 10; attempt++ {
		err = h.rec.Run(h.ctx)
		if err == nil {
			return nil
		}
		if errors.Is(err, publisher.ErrBlocked) || errors.Is(err, publisher.ErrNeedsReplay) {
			h.t.Fatalf("pass %d at +%v paused the publisher, which forces engine recovery: %v\n%s", h.passes, h.clock.Monotonic()-time.Hour, err, h.dump())
		}
		if !errors.Is(err, reconcile.ErrIncomplete) {
			return err
		}
		h.clock.Advance(2 * time.Second)
	}
	return err
}

func (h *convHarness) minutes(n int) {
	h.t.Helper()
	for i := 0; i < n; i++ {
		h.advance(time.Minute)
		_ = h.pass()
	}
}

// settle lets the mirror run past every deletion hold (72 hours for bulk loss)
// with the daily full scan the service schedules, so a correct implementation
// must have converged by the end of it. A few minute-spaced passes first let
// discovery and transfers finish; then one pass per simulated day follows the
// daily tick, which is all the hold and fresh-scan rules need.
func (h *convHarness) settle() {
	h.t.Helper()
	h.minutes(2)
	for day := 0; day < 6; day++ {
		if err := h.rec.ScheduleFullScan(h.ctx); err != nil {
			h.t.Fatalf("schedule daily full scan: %v", err)
		}
		h.advance(24 * time.Hour)
		_ = h.pass()
	}
	h.minutes(1)
}

func convWorkStateName(workState int) string {
	return map[int]string{
		state.WorkDirectoryScan: "scan", state.WorkContent: "content", state.WorkDirectoryCheck: "check",
		state.WorkFullScan: "fullscan", state.WorkExcluded: "excluded",
	}[workState]
}

// pendingWork lists unresolved work, optionally ignoring excluded scopes, which
// are retained on purpose as incomplete coverage rather than retried.
func (h *convHarness) pendingWork(includeExcluded bool) []string {
	var out []string
	for workState := state.WorkDirectoryScan; workState <= state.WorkExcluded; workState++ {
		if workState == state.WorkExcluded && !includeExcluded {
			continue
		}
		items, err := h.fx.repo.DueWork(h.ctx, workState, math.MaxInt64, state.WorkCursor{}, 64)
		if err != nil {
			out = append(out, fmt.Sprintf("work(%s): %v", convWorkStateName(workState), err))
			continue
		}
		for _, item := range items {
			out = append(out, fmt.Sprintf("pending %s work %q attempts=%d", convWorkStateName(workState), item.Path, item.Attempts))
		}
	}
	return out
}

// candidates lists every pending absence candidate with its observation count.
func (h *convHarness) candidates() map[string]int64 {
	out := map[string]int64{}
	before := (*string)(nil)
	for {
		page, err := h.fx.repo.AbsenceCandidatesPage(h.ctx, before, 64)
		if err != nil || len(page) == 0 {
			return out
		}
		for _, candidate := range page {
			out[candidate.Path] = candidate.Observations
		}
		last := page[len(page)-1].Path
		before = &last
		if len(page) < 64 {
			return out
		}
	}
}

func (h *convHarness) dump() string {
	out := "server-side changes so far:\n  " + strings.Join(h.trace, "\n  ") + "\n" + strings.Join(h.pendingWork(true), "\n")
	names := make([]string, 0)
	candidates := h.candidates()
	for name := range candidates {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		out += fmt.Sprintf("\nabsence candidate %q observations=%d", name, candidates[name])
	}
	return out + "\n"
}

// requireConverged asserts the end-user contract: the mirror is a copy of the
// server, nothing is retried forever and no absence evidence is left over.
func (h *convHarness) requireConverged(label string) {
	h.t.Helper()
	h.requireConvergedWith(label, false)
}

// requireConvergedExceptExcluded is requireConverged for servers that hold
// encrypted scopes: those stay reported as incomplete coverage by design.
func (h *convHarness) requireConvergedExceptExcluded(label string) {
	h.t.Helper()
	h.requireConvergedWith(label, true)
}

func (h *convHarness) requireConvergedWith(label string, allowExcluded bool) {
	h.t.Helper()
	want := h.remote.Snapshot()
	for name, value := range h.extra {
		want[name] = value
	}
	got := convLocalSnapshot(h.t, h.fx.root)
	if diff := convDiff(want, got); diff != "" {
		h.t.Fatalf("%s: mirror is not a copy of the server after settling:\n%s\n%s", label, diff, h.dump())
	}
	// A confirmed removal that cannot be applied because the directory holds
	// content the service does not own stays pending and reported as incomplete.
	// That is the only candidate allowed to remain.
	heldBack := false
	for name := range h.candidates() {
		if _, kept := h.extra[name]; !kept {
			h.t.Fatalf("%s: absence candidate %q remains although the mirror should have removed it\n%s", label, name, h.dump())
		}
		heldBack = true
	}
	err := h.pass()
	if err != nil && ((!allowExcluded && !heldBack) || !errors.Is(err, reconcile.ErrIncomplete)) {
		h.t.Fatalf("%s: reconciliation never became quiet: %v\n%s", label, err, h.dump())
	}
	if pending := h.pendingWork(!allowExcluded); len(pending) > 0 {
		h.t.Fatalf("%s: durable work remains after settling:\n%s", label, h.dump())
	}
}

// keepLocalDir creates a directory in the mirror that the service did not
// create. The service never owns it, so it is expected to remain.
func (h *convHarness) keepLocalDir(name string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Join(h.fx.root, "mirror", filepath.FromSlash(name)), 0o755); err != nil {
		h.t.Fatalf("create local directory %q: %v", name, err)
	}
	h.expectLocal(name, "dir")
}

// keepLocalFile creates a file in the mirror that the service did not publish.
func (h *convHarness) keepLocalFile(name, content string) {
	h.t.Helper()
	full := filepath.Join(h.fx.root, "mirror", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		h.t.Fatalf("create parent of local file %q: %v", name, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		h.t.Fatalf("write local file %q: %v", name, err)
	}
	h.expectLocal(name, "file:"+convDigest([]byte(content)))
}

func (h *convHarness) expectLocal(name, value string) {
	for parent := parentOf(name); parent != ""; parent = parentOf(parent) {
		h.extra[parent] = "dir"
	}
	h.extra[name] = value
}

// convWorkers is the reconciliation worker count. It defaults to one so runs
// are reproducible; NCSYNC_CONVERGENCE_WORKERS raises it to exercise the races
// that concurrent workers allow, such as work discarded while it is processed.
func convWorkers() int {
	if value, err := strconv.Atoi(os.Getenv("NCSYNC_CONVERGENCE_WORKERS")); err == nil && value > 0 {
		return value
	}
	return 1
}
