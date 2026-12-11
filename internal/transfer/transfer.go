// Package transfer downloads remote versions into private, checkpoint-owned
// staging artifacts and hands only verified files to the journaled publisher.
package transfer

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/resource"
	"ncsync/internal/staging"
	"ncsync/internal/state"
)

const (
	transferBufferBytes = 256 << 10
	checkpointBytes     = int64(8 << 20)
	maxInt64            = int64(1<<63 - 1)
)

// CheckpointStore is the durable per-path ownership index used by staging.
type CheckpointStore interface {
	GetCheckpoint(context.Context, string) (state.Checkpoint, bool, error)
}

// Repository adds the immutable mirror/source identity required to scope a
// staged checkpoint to one enrollment.
type Repository interface {
	CheckpointStore
	Identity() state.Identity
}

// Client is the bounded DAV transfer interface used by the replacement engine.
type Client interface {
	RootIdentity() string
	Admission() *resource.Admission
	OpenDownload(context.Context, string, dav.DownloadOptions) (*dav.DownloadResponse, error)
}

// Artifact is the small staging surface needed by a transfer.
type Artifact interface {
	Ref() string
	Write(context.Context, []byte) (int, error)
	Read([]byte) (int, error)
	SyncCheckpoint(context.Context, []byte) error
	Close() error
}

// Stager is implemented by ManagerAdapter and can be substituted by isolated
// transfer fixtures without bypassing the staging contract in production.
type Stager interface {
	Create(context.Context, staging.Owner, int64) (Artifact, error)
	ResumeOwned(context.Context, staging.Owner, int64) (Artifact, error)
	DiscardOwned(context.Context, string) error
}

// ManagerAdapter exposes the concrete staging manager through the transfer's
// narrow artifact boundary.
type ManagerAdapter struct{ Manager *staging.Manager }

func (m ManagerAdapter) Create(ctx context.Context, owner staging.Owner, size int64) (Artifact, error) {
	return m.Manager.Create(ctx, owner, size)
}

func (m ManagerAdapter) ResumeOwned(ctx context.Context, owner staging.Owner, size int64) (Artifact, error) {
	return m.Manager.ResumeOwned(ctx, owner, size)
}

func (m ManagerAdapter) DiscardOwned(ctx context.Context, path string) error {
	return m.Manager.DiscardOwned(ctx, path)
}

// Publisher is the only mirror mutation path accepted by Transferer.
type Publisher interface {
	PublishFile(context.Context, state.Entry, string) error
}

type Options struct {
	Admission           *resource.Admission
	Monitor             *diagnostics.Monitor
	Now                 func() time.Time
	ValidateObservation func(context.Context, state.Entry) error
}

type Transferer struct {
	client              Client
	repo                Repository
	stager              Stager
	publisher           Publisher
	admission           *resource.Admission
	monitor             *diagnostics.Monitor
	now                 func() time.Time
	sourceID            string
	validateObservation func(context.Context, state.Entry) error
}

func New(client Client, repo Repository, stager Stager, publisher Publisher, options Options) (*Transferer, error) {
	if client == nil || repo == nil || stager == nil || publisher == nil || options.Admission == nil {
		return nil, errors.New("transfer requires DAV, repository, private staging, publisher and shared admission")
	}
	if client.Admission() != options.Admission {
		return nil, errors.New("transfer and DAV transport must share one admission controller")
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	sourceID, err := sourceIdentity(repo.Identity(), client.RootIdentity())
	if err != nil {
		return nil, err
	}
	return &Transferer{client: client, repo: repo, stager: stager, publisher: publisher,
		admission: options.Admission, monitor: options.Monitor, now: options.Now, sourceID: sourceID,
		validateObservation: options.ValidateObservation}, nil
}

func sourceIdentity(identity state.Identity, davRoot string) (string, error) {
	if identity.MirrorID == "" || davRoot == "" {
		return "", errors.New("transfer source identity is incomplete")
	}
	value := struct {
		MirrorID   string
		SourceURL  string
		Account    string
		RemoteRoot string
		DAVRoot    string
	}{identity.MirrorID, identity.SourceURL, identity.Account, identity.RemoteRoot, davRoot}
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode transfer source identity: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// checkpointSourceIdentity derives an opaque checkpoint identity from the
// locally computed source digest. The base must not come from a remote
// validator; eligibility is selected separately by validated transfer logic.
func checkpointSourceIdentity(base string, eligible bool) string {
	domain := "ncsync/transfer/response-ineligible/v1\x00"
	if eligible {
		domain = "ncsync/transfer/response-eligible/v1\x00"
	}
	sum := sha256.Sum256([]byte(domain + base))
	return hex.EncodeToString(sum[:])
}

// Process transfers one current file observation. It returns success only after
// verified bytes have passed through the sole journaled publisher.
func (t *Transferer) Process(ctx context.Context, observed state.Entry) (retErr error) {
	if observed.Kind != state.EntryFile || observed.Path == "" {
		return errors.New("transfer requires a non-root file observation")
	}
	if observed.RemoteSize < 0 {
		return errors.New("remote size must be nonnegative; unknown size is represented separately")
	}
	releaseWorker, err := t.admission.Acquire(ctx, resource.Worker, 1)
	if err != nil {
		return fmt.Errorf("admit transfer worker: %w", err)
	}
	defer releaseWorker()
	releaseMemory, err := t.admission.Acquire(ctx, resource.Memory, transferBufferBytes)
	if err != nil {
		return fmt.Errorf("admit transfer buffer: %w", err)
	}
	defer releaseMemory()
	if err := ctx.Err(); err != nil {
		return err
	}

	validator, strong := dav.StrongETag(observed.Validator)
	serverHash, err := newServerChecksum(observed.RemoteChecksum)
	if err != nil {
		return err
	}
	eligibleSource := checkpointSourceIdentity(t.sourceID, true)
	ineligibleSource := checkpointSourceIdentity(t.sourceID, false)
	owner := staging.Owner{Path: observed.Path, SourceIdentity: ineligibleSource, Validator: observed.Validator}
	canResume := observed.RemoteSizeKnown && strong
	var artifact Artifact
	localHash := sha256.New()
	checkpoint, exists, err := t.repo.GetCheckpoint(ctx, observed.Path)
	if err != nil {
		return fmt.Errorf("inspect transfer checkpoint: %w", err)
	}
	resumeCandidate := exists && canResume &&
		checkpoint.SourceIdentity == eligibleSource &&
		checkpoint.Validator == observed.Validator &&
		checkpoint.Offset > 0 && checkpoint.Offset < observed.RemoteSize
	if resumeCandidate {
		endWait := diagnostics.Waiting(ctx)
		owner.SourceIdentity = eligibleSource
		artifact, err = t.stager.ResumeOwned(ctx, owner, observed.RemoteSize)
		endWait()
		if err != nil {
			if !errors.Is(err, staging.ErrArtifact) && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("reopen verified transfer checkpoint: %w", err)
			}
			if discardErr := t.discardCheckpoint(ctx, observed.Path); discardErr != nil && !errors.Is(discardErr, fs.ErrNotExist) {
				return errors.Join(fmt.Errorf("invalid transfer checkpoint: %w", err), discardErr)
			}
			artifact = nil
		}
	} else if exists {
		if err := t.discardCheckpoint(ctx, observed.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("discard incompatible transfer checkpoint: %w", err)
		}
	}
	resumed := artifact != nil
	if artifact != nil {
		if err := hashPrefix(ctx, artifact, checkpoint.Offset, localHash, serverHash); err != nil {
			return errors.Join(fmt.Errorf("verify resumable prefix: %w", err), t.discardAndClose(ctx, observed.Path, artifact))
		}
	}

	offset := int64(0)
	if resumed {
		offset = checkpoint.Offset
	}
	response, err := t.client.OpenDownload(ctx, observed.Path, dav.DownloadOptions{Offset: offset, ETag: validatorIfStrong(validator, strong)})
	if err != nil {
		err = dav.WrapRemoteError(http.MethodGet, observed.Path, "open download", err)
		if artifact != nil {
			return t.failedRequest(ctx, observed, artifact, true, err)
		}
		return fmt.Errorf("open fresh DAV response: %w", err)
	}
	if response == nil || response.Body == nil {
		if artifact != nil {
			return errors.Join(errors.New("DAV response has no body"), t.discardAndClose(ctx, observed.Path, artifact))
		}
		return errors.New("DAV response has no body")
	}
	response.Body = wrapRemoteResponseBody(response.Body, observed.Path)
	if offset > 0 && response.StatusCode == http.StatusOK {
		closeErr := response.Body.Close()
		discardErr := t.discardAndClose(ctx, observed.Path, artifact)
		if err := errors.Join(closeErr, discardErr); err != nil {
			return fmt.Errorf("restart ignored-range transfer: %w", err)
		}
		artifact = nil
		response, err = t.client.OpenDownload(ctx, observed.Path, dav.DownloadOptions{ETag: validatorIfStrong(validator, strong)})
		if err != nil {
			return fmt.Errorf("reopen fresh DAV response after ignored range: %w",
				dav.WrapRemoteError(http.MethodGet, observed.Path, "open download", err))
		}
		if response == nil || response.Body == nil {
			return errors.New("fresh DAV response has no body")
		}
		response.Body = wrapRemoteResponseBody(response.Body, observed.Path)
		localHash = sha256.New()
		serverHash.reset()
		offset = 0
	}
	defer func() { retErr = errors.Join(retErr, response.Body.Close()) }()

	if offset == 0 {
		if err := validateFullResponse(observed, validator, strong, response); err != nil {
			if artifact != nil {
				return errors.Join(err, t.discardAndClose(ctx, observed.Path, artifact))
			}
			return err
		}
		if artifact == nil {
			canCheckpointResponse := canResume && response.ETag == validator
			owner.SourceIdentity = ineligibleSource
			if canCheckpointResponse {
				owner.SourceIdentity = eligibleSource
			}
			reserveSize := int64(0)
			if observed.RemoteSizeKnown {
				reserveSize = observed.RemoteSize
			}
			endWait := diagnostics.Waiting(ctx)
			artifact, err = t.stager.Create(ctx, owner, reserveSize)
			endWait()
			if err != nil {
				return errors.Join(fmt.Errorf("create private transfer artifact: %w", err), response.Body.Close())
			}
			canResume = canCheckpointResponse
		}
	} else {
		if err := validateRangeResponse(observed, validator, strong, offset, response); err != nil {
			if response.StatusCode == http.StatusPreconditionFailed || response.StatusCode == http.StatusRequestedRangeNotSatisfiable {
				return errors.Join(err, t.discardAndClose(ctx, observed.Path, artifact))
			}
			if response.StatusCode == http.StatusPartialContent {
				return errors.Join(err, t.discardAndClose(ctx, observed.Path, artifact))
			}
			return errors.Join(err, t.failedResponse(ctx, observed, artifact, true, response))
		}
	}

	if response.StatusCode == http.StatusPreconditionFailed || response.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return errors.Join(&dav.StatusError{Method: "GET", Path: observed.Path, Code: response.StatusCode, Status: response.Status}, t.discardAndClose(ctx, observed.Path, artifact))
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return t.failedResponse(ctx, observed, artifact, canResume, response)
	}
	return t.consume(ctx, observed, artifact, response, offset, canResume, localHash, serverHash)
}

func validateFullResponse(observed state.Entry, validator string, strong bool, response *dav.DownloadResponse) error {
	if response.StatusCode == http.StatusPreconditionFailed || response.StatusCode == http.StatusRequestedRangeNotSatisfiable ||
		(response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent) {
		return &dav.StatusError{Method: "GET", Path: observed.Path, Code: response.StatusCode, Status: response.Status}
	}
	if response.StatusCode != http.StatusOK {
		return errors.New("server returned a partial response to a fresh transfer")
	}
	if strong && response.ETag != "" && response.ETag != validator {
		return errors.New("download response validator differs from the listed strong version")
	}
	if observed.RemoteSizeKnown && response.ContentLength >= 0 && response.ContentLength != observed.RemoteSize {
		return fmt.Errorf("response Content-Length %d does not match listed size %d", response.ContentLength, observed.RemoteSize)
	}
	return nil
}

func validateRangeResponse(observed state.Entry, validator string, strong bool, offset int64, response *dav.DownloadResponse) error {
	if response.StatusCode == http.StatusPreconditionFailed || response.StatusCode == http.StatusRequestedRangeNotSatisfiable ||
		(response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent) {
		return &dav.StatusError{Method: "GET", Path: observed.Path, Code: response.StatusCode, Status: response.Status}
	}
	if response.StatusCode != http.StatusPartialContent {
		return errors.New("server returned a full response to a nonzero transfer offset")
	}
	if !strong || response.ETag != validator || response.ContentRange == nil ||
		response.ContentRange.Start != offset || response.ContentRange.End != observed.RemoteSize-1 ||
		response.ContentRange.Total != observed.RemoteSize {
		return errors.New("range response does not match the requested object version and bounds")
	}
	remaining := observed.RemoteSize - offset
	if response.ContentLength >= 0 && response.ContentLength != remaining {
		return fmt.Errorf("range Content-Length %d does not match remaining size %d", response.ContentLength, remaining)
	}
	return nil
}

func validatorIfStrong(value string, strong bool) string {
	if strong {
		return value
	}
	return ""
}

func hashPrefix(ctx context.Context, artifact Artifact, size int64, digest hash.Hash, serverHash *serverChecksum) error {
	buffer := make([]byte, transferBufferBytes)
	var count int64
	for count < size {
		want := int64(len(buffer))
		if remaining := size - count; remaining < want {
			want = remaining
		}
		endWait := diagnostics.Waiting(ctx)
		n, err := artifact.Read(buffer[:int(want)])
		endWait()
		if n > 0 {
			_, _ = digest.Write(buffer[:n])
			serverHash.write(buffer[:n])
			count += int64(n)
			diagnostics.MarkProgress(ctx)
		}
		if err != nil || n == 0 {
			return errors.Join(io.ErrUnexpectedEOF, err)
		}
	}
	return nil
}

func (t *Transferer) consume(ctx context.Context, observed state.Entry, artifact Artifact, response *dav.DownloadResponse, offset int64, resumable bool, digest hash.Hash, serverHash *serverChecksum) error {
	limit := observed.RemoteSize
	known := observed.RemoteSizeKnown
	if !known && response.ContentLength >= 0 {
		limit, known = response.ContentLength, true
	}
	if known && limit < 0 {
		return errors.Join(errors.New("response body has a negative validated size"), t.discardAndClose(ctx, observed.Path, artifact))
	}
	if response.StatusCode == http.StatusPartialContent {
		limit = observed.RemoteSize
		known = true
	}
	buffer := make([]byte, transferBufferBytes)
	position := offset
	lastCheckpoint := position
	for {
		if err := ctx.Err(); err != nil {
			return t.interrupted(ctx, observed, artifact, resumable, digest, err)
		}
		readSize, err := transferReadSize(len(buffer), position, limit, known)
		if err != nil {
			return errors.Join(err, t.discardAndClose(ctx, observed.Path, artifact))
		}
		n, readErr := response.Body.Read(buffer[:readSize])
		if n < 0 || n > readSize {
			return errors.Join(fmt.Errorf("response reader returned invalid byte count %d for a %d-byte request", n, readSize),
				t.discardAndClose(ctx, observed.Path, artifact))
		}
		if n > 0 {
			nextPosition, positionErr := checkedTransferPosition(position, n, limit, known)
			if positionErr != nil {
				return errors.Join(positionErr, t.discardAndClose(ctx, observed.Path, artifact))
			}
			endWait := diagnostics.Waiting(ctx)
			written, writeErr := artifact.Write(ctx, buffer[:n])
			endWait()
			if written < 0 || written > n {
				return errors.Join(fmt.Errorf("staging writer returned invalid byte count %d for a %d-byte write", written, n),
					t.discardAndClose(ctx, observed.Path, artifact))
			}
			if written > 0 {
				_, _ = digest.Write(buffer[:written])
				serverHash.write(buffer[:written])
				position, positionErr = checkedTransferPosition(position, written, limit, known)
				if positionErr != nil {
					return errors.Join(positionErr, t.discardAndClose(ctx, observed.Path, artifact))
				}
				diagnostics.MarkProgress(ctx)
			}
			if writeErr != nil || written != n {
				writeErr = errors.Join(writeErr, io.ErrShortWrite)
				return t.interrupted(ctx, observed, artifact, resumable, digest, fmt.Errorf("write verified staging bytes: %w", writeErr))
			}
			if checkpointDue(position, lastCheckpoint) && (!known || position < limit) {
				if err := t.syncCheckpoint(ctx, artifact, digest); err != nil {
					return t.checkpointFailed(ctx, observed, artifact, resumable, err)
				}
				lastCheckpoint = position
			}
			if position != nextPosition {
				return errors.Join(errors.New("staging write position does not match the validated response position"),
					t.discardAndClose(ctx, observed.Path, artifact))
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				return t.interrupted(ctx, observed, artifact, resumable, digest, readErr)
			}
			break
		}
		if n == 0 {
			continue
		}
	}
	if known && position != limit {
		return errors.Join(fmt.Errorf("download size %d differs from expected size %d", position, limit), t.discardAndClose(ctx, observed.Path, artifact))
	}
	if response.ContentLength >= 0 && position-offset != response.ContentLength {
		return errors.Join(fmt.Errorf("downloaded body length %d differs from Content-Length %d", position-offset, response.ContentLength), t.discardAndClose(ctx, observed.Path, artifact))
	}
	if err := serverHash.verify(); err != nil {
		return errors.Join(err, t.discardAndClose(ctx, observed.Path, artifact))
	}
	if err := t.syncCheckpoint(ctx, artifact, digest); err != nil {
		return t.checkpointFailed(ctx, observed, artifact, resumable, err)
	}
	if err := response.Body.Close(); err != nil {
		return t.interrupted(ctx, observed, artifact, resumable, digest, fmt.Errorf("close completed DAV response: %w", err))
	}
	return t.finish(ctx, observed, artifact, position, digest, serverHash)
}

// transferReadSize leaves room for one byte beyond a validated boundary so an
// overlong response can be detected without requesting an unbounded buffer.
func transferReadSize(bufferSize int, position, limit int64, known bool) (int, error) {
	if bufferSize <= 0 || position < 0 || position > maxInt64 {
		return 0, errors.New("invalid transfer read bounds")
	}
	boundary := maxInt64
	if known {
		if limit < 0 || position > limit {
			return 0, errors.New("position exceeds validated transfer size")
		}
		boundary = limit
	}
	remaining := boundary - position
	if remaining < int64(bufferSize) {
		return int(remaining) + 1, nil
	}
	return bufferSize, nil
}

func checkedTransferPosition(position int64, count int, limit int64, known bool) (int64, error) {
	if position < 0 || count < 0 || position > maxInt64 || int64(count) > maxInt64-position {
		return 0, errors.New("transfer position overflows int64")
	}
	incremented := int64(count)
	if known && (limit < 0 || position > limit || incremented > limit-position) {
		return 0, errors.New("response body exceeds validated size")
	}
	return position + incremented, nil
}

func checkpointDue(position, lastCheckpoint int64) bool {
	return position >= lastCheckpoint && position-lastCheckpoint >= checkpointBytes
}

func (t *Transferer) syncCheckpoint(ctx context.Context, artifact Artifact, digest hash.Hash) error {
	checkpointCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	endWait := diagnostics.Waiting(checkpointCtx)
	if err := artifact.SyncCheckpoint(checkpointCtx, digest.Sum(nil)); err != nil {
		endWait()
		return fmt.Errorf("durably checkpoint staged transfer prefix: %w", err)
	}
	endWait()
	diagnostics.MarkProgress(ctx)
	return nil
}

func (t *Transferer) finish(ctx context.Context, observed state.Entry, artifact Artifact, size int64, digest hash.Hash, serverHash *serverChecksum) error {
	if t.validateObservation != nil {
		if err := t.validateObservation(ctx, observed); err != nil {
			return errors.Join(fmt.Errorf("revalidate file observation before publication: %w", err), t.discardAndClose(ctx, observed.Path, artifact))
		}
	}
	actual := digest.Sum(nil)
	if err := serverHash.verify(); err != nil {
		return errors.Join(err, t.discardAndClose(ctx, observed.Path, artifact))
	}
	entry := observed
	entry.RemoteSize = size
	entry.RemoteSizeKnown = true
	entry.ObservedUnixNano = t.now().UnixNano()
	entry.Owned = true
	entry.Digest = append([]byte(nil), actual...)
	publishCtx := ctx
	finishActivity := func() {}
	if t.monitor != nil {
		publishCtx, finishActivity = t.monitor.Begin(ctx, diagnostics.WorkerPublisher)
	}
	defer finishActivity()
	endWait := diagnostics.Waiting(publishCtx)
	publishErr := t.publisher.PublishFile(publishCtx, entry, artifact.Ref())
	endWait()
	closeErr := artifact.Close()
	if publishErr != nil {
		publishErr = fmt.Errorf("publish verified transfer: %w", publishErr)
	}
	if closeErr != nil {
		closeErr = fmt.Errorf("close verified staged transfer: %w", closeErr)
	}
	if err := errors.Join(publishErr, closeErr); err != nil {
		return err
	}
	diagnostics.MarkProgress(publishCtx)
	return nil
}

func (t *Transferer) interrupted(ctx context.Context, observed state.Entry, artifact Artifact, resumable bool, digest hash.Hash, cause error) error {
	if resumable {
		checkpointErr := t.syncCheckpoint(ctx, artifact, digest)
		return errors.Join(cause, checkpointErr, artifact.Close())
	}
	return errors.Join(cause, t.discardAndClose(ctx, observed.Path, artifact))
}

// A failed barrier must not be retried through interrupted: doing so could
// advance a checkpoint after its caller already treated durability as failed.
func (t *Transferer) checkpointFailed(ctx context.Context, observed state.Entry, artifact Artifact, resumable bool, cause error) error {
	if resumable {
		return errors.Join(cause, artifact.Close())
	}
	return errors.Join(cause, t.discardAndClose(ctx, observed.Path, artifact))
}

func (t *Transferer) failedRequest(ctx context.Context, observed state.Entry, artifact Artifact, resumable bool, cause error) error {
	if resumable {
		return errors.Join(cause, artifact.Close())
	}
	return errors.Join(cause, t.discardAndClose(ctx, observed.Path, artifact))
}

func (t *Transferer) failedResponse(ctx context.Context, observed state.Entry, artifact Artifact, resumable bool, response *dav.DownloadResponse) error {
	statusErr := &dav.StatusError{Method: "GET", Path: observed.Path, Code: response.StatusCode, Status: response.Status}
	if resumable {
		return errors.Join(statusErr, artifact.Close())
	}
	return errors.Join(statusErr, t.discardAndClose(ctx, observed.Path, artifact))
}

func (t *Transferer) discardAndClose(ctx context.Context, path string, artifact Artifact) error {
	closeErr := artifact.Close()
	return errors.Join(closeErr, t.discardCheckpoint(ctx, path))
}

func (t *Transferer) discardCheckpoint(ctx context.Context, path string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return t.stager.DiscardOwned(cleanupCtx, path)
}

type serverChecksum struct {
	algorithm string
	expected  []byte
	hasher    hash.Hash
}

func newServerChecksum(listing string) (*serverChecksum, error) {
	sums := make(map[string][]byte)
	for _, value := range strings.Fields(listing) {
		algorithm, encoded, ok := strings.Cut(value, ":")
		algorithm = strings.ToUpper(algorithm)
		if algorithm == "SHA-256" {
			algorithm = "SHA256"
		}
		if !ok && (algorithm == "SHA256" || algorithm == "SHA1" || algorithm == "MD5") {
			return nil, errors.New("server checksum metadata is malformed")
		}
		switch algorithm {
		case "SHA256", "SHA1", "MD5":
		default:
			continue
		}
		if !ok {
			return nil, errors.New("server checksum metadata is malformed")
		}
		decoded, err := hex.DecodeString(encoded)
		want := map[string]int{"SHA256": sha256.Size, "SHA1": sha1.Size, "MD5": md5.Size}[algorithm]
		if err != nil || len(decoded) != want {
			return nil, fmt.Errorf("server %s checksum metadata is malformed", algorithm)
		}
		if previous := sums[algorithm]; previous != nil && !equalDigest(previous, decoded) {
			return nil, fmt.Errorf("server reported conflicting %s checksums", algorithm)
		}
		sums[algorithm] = decoded
	}
	for _, algorithm := range []string{"SHA256", "SHA1", "MD5"} {
		if expected := sums[algorithm]; expected != nil {
			checksum := &serverChecksum{algorithm: algorithm, expected: expected}
			checksum.reset()
			return checksum, nil
		}
	}
	return &serverChecksum{}, nil
}

func (c *serverChecksum) reset() {
	switch c.algorithm {
	case "SHA256":
		c.hasher = sha256.New()
	case "SHA1":
		c.hasher = sha1.New()
	case "MD5":
		c.hasher = md5.New()
	}
}

func (c *serverChecksum) write(value []byte) {
	if c.hasher != nil {
		_, _ = c.hasher.Write(value)
	}
}

func (c *serverChecksum) verify() error {
	if c.hasher != nil && !equalDigest(c.hasher.Sum(nil), c.expected) {
		return fmt.Errorf("server %s checksum mismatch", c.algorithm)
	}
	return nil
}

func equalDigest(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for index := range left {
		difference |= left[index] ^ right[index]
	}
	return difference == 0
}

type closeOnceBody struct {
	io.ReadCloser
	once sync.Once
	err  error
}

func (b *closeOnceBody) Close() error {
	b.once.Do(func() { b.err = b.ReadCloser.Close() })
	return b.err
}

type remoteResponseBody struct {
	io.ReadCloser
	path string
}

func (b *remoteResponseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	return n, dav.WrapRemoteError(http.MethodGet, b.path, "read response body", err)
}

func (b *remoteResponseBody) Close() error {
	return dav.WrapRemoteError(http.MethodGet, b.path, "close response body", b.ReadCloser.Close())
}

func wrapRemoteResponseBody(body io.ReadCloser, path string) io.ReadCloser {
	return &closeOnceBody{ReadCloser: &remoteResponseBody{ReadCloser: body, path: path}}
}
