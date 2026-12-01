package syncer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ncsync/internal/dav"
)

const (
	partialKind                  = "ncsync-range-partial"
	partialVersion               = 1
	partialCheckpointBytes int64 = 64 << 20
	maxPartialManifest           = 64 << 10
)

type partialScope struct {
	Root  string `json:"root"`
	Dest  string `json:"dest"`
	State string `json:"state"`
	Hash  string `json:"hash"`
}

func makePartialScope(root, dest, state string) (partialScope, error) {
	dest, err := filepath.Abs(dest)
	if err != nil {
		return partialScope{}, err
	}
	state, err = filepath.Abs(state)
	if err != nil {
		return partialScope{}, err
	}
	dest, state = filepath.Clean(dest), filepath.Clean(state)
	identity, err := json.Marshal(struct{ Root, Dest, State string }{root, dest, state})
	if err != nil {
		return partialScope{}, err
	}
	sum := sha256.Sum256(identity)
	return partialScope{Root: root, Dest: dest, State: state, Hash: hex.EncodeToString(sum[:])}, nil
}

func (s *Syncer) resumeScope() (partialScope, error) {
	s.scopeOnce.Do(func() {
		s.scope, s.scopeErr = makePartialScope(s.dav.RootIdentity(), s.cfg.Dest, s.cfg.StatePath)
	})
	return s.scope, s.scopeErr
}

func pathHash(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}

type partialManifest struct {
	Kind         string       `json:"kind"`
	Version      int          `json:"version"`
	Scope        partialScope `json:"scope"`
	RemotePath   string       `json:"remote_path"`
	Payload      string       `json:"payload"`
	ETag         string       `json:"etag"`
	Size         int64        `json:"size"`
	MTime        int64        `json:"mtime"`
	Checksum     string       `json:"checksum"`
	FileID       string       `json:"file_id"`
	Offset       int64        `json:"offset"`
	PrefixSHA256 string       `json:"prefix_sha256"`
}

type partialCandidate struct {
	dir      string
	metaPath string
	manifest partialManifest
}

func partialBase(scope partialScope, path string) string {
	return ".ncsync-r-" + scope.Hash + "-" + pathHash(path)
}

func (c partialCandidate) payloadPath() string { return filepath.Join(c.dir, c.manifest.Payload) }

func partialEligible(enabled bool, minBytes int64, e dav.Entry) bool {
	_, strong := dav.StrongETag(e.HTTPETag)
	return enabled && !e.IsDir && e.Size > 0 && e.Size >= minBytes && strong
}

func manifestMatches(m partialManifest, scope partialScope, e dav.Entry) bool {
	tag, ok := dav.StrongETag(e.HTTPETag)
	return ok && m.Kind == partialKind && m.Version == partialVersion && m.Scope.Hash == scope.Hash && m.Scope.Root == scope.Root && m.Scope.Dest == scope.Dest && m.Scope.State == scope.State && m.RemotePath == e.Path && m.ETag == tag && m.Size == e.Size && m.MTime == e.MTime && m.Checksum == e.Checksum && m.FileID == e.FileID
}

func validRemotePath(p string) bool {
	if p == "" {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsRune(seg, 0) {
			return false
		}
	}
	return true
}

func readManifest(path string) (partialManifest, bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return partialManifest{}, false, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxPartialManifest {
		return partialManifest{}, false, errors.New("manifest is not a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return partialManifest{}, false, err
	}
	b, rerr := io.ReadAll(io.LimitReader(f, maxPartialManifest+1))
	cerr := f.Close()
	if rerr != nil {
		return partialManifest{}, false, rerr
	}
	if cerr != nil {
		return partialManifest{}, false, cerr
	}
	if len(b) > maxPartialManifest {
		return partialManifest{}, false, errors.New("manifest exceeds size limit")
	}
	var m partialManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return partialManifest{}, false, err
	}
	return m, m.Version > partialVersion, nil
}

func (s *Syncer) candidateFromManifest(dir, name string, scope partialScope) (partialCandidate, bool, bool) {
	path := filepath.Join(dir, name)
	m, future, err := readManifest(path)
	if err != nil || future {
		s.log.Debug("manifest read failed", "name", name, "err", err, "future", future)
		return partialCandidate{}, false, future
	}
	base := partialBase(scope, m.RemotePath)
	if m.Kind != partialKind || m.Version != partialVersion || m.Scope.Hash != scope.Hash || !validRemotePath(m.RemotePath) || name != base+"-meta.~"+generationFromMeta(name) {
		s.log.Debug("manifest identity/name invalid", "name", name, "kind", m.Kind, "version", m.Version, "scope_equal", m.Scope.Hash == scope.Hash, "path", m.RemotePath, "expected", base+"-meta.~"+generationFromMeta(name))
		return partialCandidate{}, false, false
	}
	gen := generationFromMeta(name)
	if len(gen) != 8 || !isLowerHex(gen) || m.Payload != base+"-data.~"+gen || m.Offset < 0 || m.Offset > m.Size || m.Size <= 0 {
		s.log.Debug("manifest fields invalid", "name", name, "generation", gen, "payload", m.Payload, "expected_payload", base+"-data.~"+gen, "offset", m.Offset, "size", m.Size)
		return partialCandidate{}, false, false
	}
	if _, ok := dav.StrongETag(m.ETag); !ok || len(m.PrefixSHA256) != 64 {
		s.log.Debug("manifest validators invalid", "name", name, "etag", m.ETag, "prefix_digest_length", len(m.PrefixSHA256))
		return partialCandidate{}, false, false
	}
	if _, err := hex.DecodeString(m.PrefixSHA256); err != nil {
		s.log.Debug("manifest prefix digest invalid", "name", name, "err", err)
		return partialCandidate{}, false, false
	}
	payload := filepath.Join(dir, m.Payload)
	fi, err := os.Lstat(payload)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() < m.Offset || fi.Size() > m.Size {
		if err != nil {
			s.log.Debug("partial payload invalid", "name", name, "err", err, "offset", m.Offset)
		} else {
			s.log.Debug("partial payload invalid", "name", name, "mode", fi.Mode(), "size", fi.Size(), "offset", m.Offset, "expected", m.Size)
		}
		return partialCandidate{}, false, false
	}
	return partialCandidate{dir: dir, metaPath: path, manifest: m}, true, false
}

func generationFromMeta(name string) string {
	i := strings.LastIndex(name, ".~")
	if i < 0 {
		return ""
	}
	return name[i+2:]
}

func isLowerHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func parsePartialArtifact(name, scopeHash string) (string, bool) {
	prefix := ".ncsync-r-" + scopeHash + "-"
	if !strings.HasPrefix(name, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(name, prefix)
	for _, kind := range []string{"data", "meta", "pending"} {
		marker := "-" + kind + ".~"
		if len(rest) != 64+len(marker)+8 || rest[64:64+len(marker)] != marker {
			continue
		}
		if !isLowerHex(rest[:64]) || !isLowerHex(rest[64+len(marker):]) {
			return "", false
		}
		return kind, true
	}
	return "", false
}

func removeCandidate(c partialCandidate) error {
	var errs []error
	for _, name := range []string{c.manifest.Payload, filepath.Base(c.metaPath), strings.Replace(filepath.Base(c.metaPath), "-meta.~", "-pending.~", 1)} {
		if err := os.Remove(filepath.Join(c.dir, name)); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Syncer) partialIndex(dir string, children []dav.Entry) (map[string][]partialCandidate, error) {
	out := make(map[string][]partialCandidate)
	if !s.cfg.Resume {
		return out, s.cleanupOwnedPartials(dir)
	}
	scope, err := s.resumeScope()
	if err != nil {
		return out, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	var cleanupErrs []error
	if err := cleanupLegacyTemps(dir, entries); err != nil {
		cleanupErrs = append(cleanupErrs, err)
	}
	futureArtifacts := make(map[string]struct{})
	pairedPayloads := make(map[string]struct{})
	for _, de := range entries {
		kind, valid := parsePartialArtifact(de.Name(), scope.Hash)
		if !valid || kind != "meta" {
			continue
		}
		pairedPayloads[strings.Replace(de.Name(), "-meta.~", "-data.~", 1)] = struct{}{}
		m, future, readErr := readManifest(filepath.Join(dir, de.Name()))
		if readErr == nil && future {
			futureArtifacts[strings.Replace(de.Name(), "-meta.~", "-data.~", 1)] = struct{}{}
			futureArtifacts[strings.Replace(de.Name(), "-meta.~", "-pending.~", 1)] = struct{}{}
			if filepath.Base(m.Payload) == m.Payload {
				futureArtifacts[m.Payload] = struct{}{}
			}
		}
	}
	childByPath := make(map[string]dav.Entry, len(children))
	for _, e := range children {
		childByPath[e.Path] = e
	}
	keep := make(map[string][]partialCandidate)
	ownedPrefix := ".ncsync-r-" + scope.Hash + "-"
	for _, de := range entries {
		name := de.Name()
		kind, valid := parsePartialArtifact(name, scope.Hash)
		if !strings.HasPrefix(name, ownedPrefix) || !valid {
			continue
		} // ignore foreign scopes and names outside the owned artifact format
		if _, ok := futureArtifacts[name]; ok {
			continue
		}
		if kind == "pending" {
			if err := removeArtifact(filepath.Join(dir, name)); err != nil {
				cleanupErrs = append(cleanupErrs, err)
			}
			continue
		}
		if kind != "meta" { // owned orphan payload
			if kind == "data" {
				if _, paired := pairedPayloads[name]; paired {
					continue
				}
				if err := removeArtifact(filepath.Join(dir, name)); err != nil {
					cleanupErrs = append(cleanupErrs, err)
				}
			}
			continue
		}
		c, ok, future := s.candidateFromManifest(dir, name, scope)
		if future {
			s.log.Debug("preserving future partial format", "name", name)
			continue
		} // preserve unknown future formats
		if !ok {
			s.log.Debug("removing invalid partial metadata", "name", name)
			for _, artifact := range []string{name, strings.Replace(name, "-meta.~", "-data.~", 1), strings.Replace(name, "-meta.~", "-pending.~", 1)} {
				if err := removeArtifact(filepath.Join(dir, artifact)); err != nil {
					cleanupErrs = append(cleanupErrs, err)
				}
			}
			continue
		}
		e, exists := childByPath[c.manifest.RemotePath]
		if !exists || !partialEligible(true, s.cfg.ResumeMinBytes, e) || !manifestMatches(c.manifest, scope, e) {
			s.log.Debug("removing stale partial", "path", c.manifest.RemotePath, "listed", exists, "eligible", exists && partialEligible(true, s.cfg.ResumeMinBytes, e), "identity_match", exists && manifestMatches(c.manifest, scope, e))
			if err := removeCandidate(c); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("remove stale partial %q: %w", c.manifest.RemotePath, err))
			}
			continue
		}
		if s.upToDate(e) {
			if err := removeCandidate(c); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("remove completed partial %q: %w", e.Path, err))
			}
			continue
		}
		keep[e.Path] = append(keep[e.Path], c)
		s.log.Debug("retained resume checkpoint", "path", e.Path, "offset", c.manifest.Offset)
	}
	for p := range keep {
		sort.Slice(keep[p], func(i, j int) bool {
			if keep[p][i].manifest.Offset != keep[p][j].manifest.Offset {
				return keep[p][i].manifest.Offset > keep[p][j].manifest.Offset
			}
			return filepath.Base(keep[p][i].metaPath) < filepath.Base(keep[p][j].metaPath)
		})
	}
	return keep, errors.Join(cleanupErrs...)
}

// cleanupOwnedPartials removes only this exact scope's ncsync resume namespace.
func (s *Syncer) cleanupOwnedPartials(dir string) error {
	scope, err := s.resumeScope()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var cleanupErrs []error
	if err := cleanupLegacyTemps(dir, entries); err != nil {
		cleanupErrs = append(cleanupErrs, err)
	}
	futureArtifacts := make(map[string]struct{})
	for _, de := range entries {
		kind, valid := parsePartialArtifact(de.Name(), scope.Hash)
		if !valid || kind != "meta" {
			continue
		}
		m, future, readErr := readManifest(filepath.Join(dir, de.Name()))
		if readErr == nil && future {
			futureArtifacts[strings.Replace(de.Name(), "-meta.~", "-data.~", 1)] = struct{}{}
			futureArtifacts[strings.Replace(de.Name(), "-meta.~", "-pending.~", 1)] = struct{}{}
			if filepath.Base(m.Payload) == m.Payload {
				futureArtifacts[m.Payload] = struct{}{}
			}
		}
	}
	for _, de := range entries {
		kind, valid := parsePartialArtifact(de.Name(), scope.Hash)
		if !valid {
			continue
		}
		if _, ok := futureArtifacts[de.Name()]; ok {
			continue
		}
		if kind == "pending" || kind == "data" {
			if err := removeArtifact(filepath.Join(dir, de.Name())); err != nil {
				cleanupErrs = append(cleanupErrs, err)
			}
		}
		if kind == "meta" {
			if _, future, e := readManifest(filepath.Join(dir, de.Name())); e == nil && future {
				continue
			}
			if err := removeArtifact(filepath.Join(dir, de.Name())); err != nil {
				cleanupErrs = append(cleanupErrs, err)
			}
		}
	}
	return errors.Join(cleanupErrs...)
}

func removeArtifact(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove resume artifact %q: %w", filepath.Base(path), err)
	}
	return nil
}

func cleanupLegacyTemps(dir string, entries []os.DirEntry) error {
	var errs []error
	for _, de := range entries {
		if strings.HasPrefix(de.Name(), ".ncsync-r-") || de.IsDir() || !tempRe.MatchString(de.Name()) {
			continue
		}
		if err := removeArtifact(filepath.Join(dir, de.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type partialFile struct {
	candidate    partialCandidate
	f            *os.File
	committed    int64
	written      int64
	resumeOffset int64
	localHash    hash.Hash
	serverHash   hash.Hash
	want         string
	size         int64
	network      int64
}

func makePartial(ctx context.Context, dir string, scope partialScope, e dav.Entry, serverHash hash.Hash, want string) (*partialFile, error) {
	base := partialBase(scope, e.Path)
	var random [4]byte
	var f *os.File
	var gen string
	var err error
	for i := 0; i < 10; i++ {
		if _, err := rand.Read(random[:]); err != nil {
			return nil, fmt.Errorf("generate partial name: %w", err)
		}
		gen = hex.EncodeToString(random[:])
		payload := base + "-data.~" + gen
		meta := base + "-meta.~" + gen
		pending := base + "-pending.~" + gen
		collision := false
		for _, name := range []string{payload, meta, pending} {
			if _, statErr := os.Lstat(filepath.Join(dir, name)); statErr == nil {
				collision = true
				break
			} else if !os.IsNotExist(statErr) {
				return nil, statErr
			}
		}
		if collision {
			continue
		}
		f, err = os.OpenFile(filepath.Join(dir, payload), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		reserved, reserveErr := os.OpenFile(filepath.Join(dir, meta), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(reserveErr) {
			_ = f.Close()
			_ = os.Remove(filepath.Join(dir, payload))
			f = nil
			continue
		}
		if reserveErr != nil {
			_ = f.Close()
			_ = os.Remove(filepath.Join(dir, payload))
			return nil, reserveErr
		}
		if reserveErr = reserved.Close(); reserveErr != nil {
			_ = f.Close()
			_ = os.Remove(filepath.Join(dir, payload))
			_ = os.Remove(filepath.Join(dir, meta))
			return nil, reserveErr
		}
		break
	}
	if f == nil {
		return nil, errors.New("could not allocate unique partial generation")
	}
	c := partialCandidate{dir: dir, metaPath: filepath.Join(dir, base+"-meta.~"+gen)}
	tag, _ := dav.StrongETag(e.HTTPETag)
	p := &partialFile{candidate: c, f: f, localHash: sha256.New(), serverHash: serverHash, want: want, size: e.Size}
	p.candidate.manifest = partialManifest{Kind: partialKind, Version: partialVersion, Scope: scope, RemotePath: e.Path, Payload: base + "-data.~" + gen, ETag: tag, Size: e.Size, MTime: e.MTime, Checksum: e.Checksum, FileID: e.FileID}
	if err := p.checkpoint(false); err != nil {
		return nil, errors.Join(err, p.close())
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, p.close())
	}
	return p, nil
}

func openPartial(ctx context.Context, c partialCandidate, e dav.Entry, serverHash hash.Hash, want string, buf []byte) (*partialFile, error) {
	fi, err := os.Lstat(c.payloadPath())
	if err != nil || !fi.Mode().IsRegular() || fi.Size() < c.manifest.Offset || fi.Size() > c.manifest.Size {
		return nil, errors.New("partial payload is missing or shorter than checkpoint")
	}
	f, err := os.OpenFile(c.payloadPath(), os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*partialFile, error) { return nil, errors.Join(err, f.Close()) }
	if err := f.Truncate(c.manifest.Offset); err != nil {
		return fail(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	local := sha256.New()
	p := &partialFile{candidate: c, f: f, committed: c.manifest.Offset, written: c.manifest.Offset, resumeOffset: c.manifest.Offset, localHash: local, serverHash: serverHash, want: want, size: e.Size}
	var n int64
	for n < c.manifest.Offset {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		wantRead := int64(len(buf))
		if left := c.manifest.Offset - n; left < wantRead {
			wantRead = left
		}
		nr, er := f.Read(buf[:int(wantRead)])
		if nr > 0 {
			_, _ = local.Write(buf[:nr])
			if serverHash != nil {
				_, _ = serverHash.Write(buf[:nr])
			}
			n += int64(nr)
		}
		if er != nil && er != io.EOF {
			return fail(er)
		}
		if nr == 0 {
			return fail(io.ErrUnexpectedEOF)
		}
	}
	if hex.EncodeToString(local.Sum(nil)) != c.manifest.PrefixSHA256 {
		return fail(errors.New("partial prefix SHA256 mismatch"))
	}
	if _, err := f.Seek(c.manifest.Offset, io.SeekStart); err != nil {
		return fail(err)
	}
	return p, nil
}

func (p *partialFile) checkpoint(final bool) error {
	if p.written == p.size && !final {
		return nil
	}
	if err := p.f.Sync(); err != nil {
		return err
	}
	m := p.candidate.manifest
	m.Offset = p.written
	m.PrefixSHA256 = hex.EncodeToString(p.localHash.Sum(nil))
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > maxPartialManifest {
		return fmt.Errorf("partial manifest exceeds %d-byte limit", maxPartialManifest)
	}
	pending := strings.Replace(p.candidate.metaPath, "-meta.~", "-pending.~", 1)
	f, err := os.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(b)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	writeErr = errors.Join(writeErr, closeErr)
	if writeErr != nil {
		return errors.Join(writeErr, removeArtifact(pending))
	}
	if err := os.Rename(pending, p.candidate.metaPath); err != nil {
		return errors.Join(err, removeArtifact(pending))
	}
	d, err := os.Open(p.candidate.dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	p.candidate.manifest = m
	p.committed = p.written
	return nil
}

func (p *partialFile) close() error { return p.f.Close() }

func (p *partialFile) write(data []byte) error {
	n, err := p.f.Write(data)
	if n > 0 {
		_, _ = p.localHash.Write(data[:n])
		if p.serverHash != nil {
			_, _ = p.serverHash.Write(data[:n])
		}
		p.written += int64(n)
		p.network += int64(n)
	}
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

func (p *partialFile) reset(serverHash hash.Hash) error {
	if err := p.f.Truncate(0); err != nil {
		return err
	}
	if _, err := p.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	p.localHash = sha256.New()
	p.serverHash = serverHash
	p.written = 0
	p.committed = 0
	p.resumeOffset = 0
	return p.checkpoint(false)
}

func (p *partialFile) preserve() error {
	if p.written > p.committed && p.written < p.size {
		return p.checkpoint(false)
	}
	return nil
}

func (p *partialFile) remove() error {
	var errs []error
	if p.f != nil {
		if err := p.f.Close(); err != nil {
			errs = append(errs, err)
		}
		p.f = nil
	}
	if err := removeCandidate(p.candidate); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
