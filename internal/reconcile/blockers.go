package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// BlockKind says why a pass could not finish, as a small finite set that the
// runtime maps to status without exposing paths.
type BlockKind string

const (
	// BlockLocalContent: a removal is refused because the folder holds content
	// ncsync did not publish. The mirror is read-only, so something else wrote
	// it and only an operator can resolve that.
	BlockLocalContent BlockKind = "local_content"
	// BlockWork: a removal, or the pass, waits for saved work, which retries
	// by itself.
	BlockWork BlockKind = "work"
	// BlockExcluded: an encrypted or inaccessible scope that ncsync does not
	// mirror.
	BlockExcluded BlockKind = "excluded_scope"
)

const (
	maxBlockers        = 8   // blockers kept on the error
	maxCauses          = 16  // causes kept per blocker
	maxMessageBlockers = 3   // blockers rendered by Error
	maxMessageCauses   = 3   // causes rendered per blocker by Error
	maxMessagePath     = 96  // bytes of a path rendered by Error
	maxDetailPath      = 200 // bytes of a path rendered by Details
)

// Cause is one path that explains a blocker.
type Cause struct {
	Path string
	// Note is short fixed wording about the path, such as the kind of work and
	// how often it has failed.
	Note string
}

// Blocker is one reason a pass is incomplete.
type Blocker struct {
	Kind BlockKind
	// Path is the removal that cannot proceed. It is empty for work that holds
	// back the pass as a whole.
	Path   string
	Causes []Cause
	// Extra counts causes beyond those listed.
	Extra int
}

// IncompleteError is ErrIncomplete with the reasons: errors.Is(err,
// ErrIncomplete) holds, so callers that only need to know that work remains
// are unaffected. Its lists are bounded, and it carries paths, never content.
type IncompleteError struct {
	Blockers []Blocker
	// Omitted counts blockers beyond those listed.
	Omitted int
	kinds   map[BlockKind]bool
}

func (*IncompleteError) Is(target error) bool { return target == ErrIncomplete }

// Primary names the blocker kind that should drive status: local content
// first, because only an operator can clear it, then retrying work, then
// excluded scopes alone. It is empty when no reason is known.
func (e *IncompleteError) Primary() BlockKind {
	present := e.kinds
	if present == nil {
		// Built by hand rather than collected: the listed blockers are all there is.
		present = map[BlockKind]bool{}
		for _, blocker := range e.Blockers {
			present[blocker.Kind] = true
		}
	}
	for _, kind := range []BlockKind{BlockLocalContent, BlockWork, BlockExcluded} {
		if present[kind] {
			return kind
		}
	}
	return ""
}

// Error is short enough to survive the runtime's log detail limit.
func (e *IncompleteError) Error() string {
	return e.render(maxMessageBlockers, maxMessageCauses, maxMessagePath)
}

// Details renders every kept blocker and cause for a log record of its own.
func (e *IncompleteError) Details() string {
	return e.render(len(e.Blockers), maxCauses, maxDetailPath)
}

// Key identifies the set of blocked paths, ignoring counters that change on
// every retry, so a log can tell when the causes themselves change.
func (e *IncompleteError) Key() string {
	var identity strings.Builder
	for _, blocker := range e.Blockers {
		identity.WriteString(string(blocker.Kind) + "\x00" + blocker.Path + "\x00")
		for _, cause := range blocker.Causes {
			identity.WriteString(cause.Path + "\x00")
		}
		identity.WriteByte(1)
	}
	sum := sha256.Sum256([]byte(identity.String()))
	return hex.EncodeToString(sum[:12])
}

func (e *IncompleteError) render(blockers, causes, pathBytes int) string {
	text := ErrIncomplete.Error()
	shown := min(len(e.Blockers), blockers)
	if shown == 0 {
		return text
	}
	parts := make([]string, 0, shown)
	for _, blocker := range e.Blockers[:shown] {
		parts = append(parts, blocker.describe(causes, pathBytes))
	}
	text += ": " + strings.Join(parts, "; ")
	if rest := len(e.Blockers) - shown + e.Omitted; rest > 0 {
		text += fmt.Sprintf("; and %d more", rest)
	}
	return text
}

func (b Blocker) describe(causes, pathBytes int) string {
	list := renderCauses(b.Causes, b.Extra, causes, pathBytes)
	removal := ""
	if b.Path != "" {
		removal = "removal of " + displayPath(b.Path, pathBytes)
	}
	switch b.Kind {
	case BlockLocalContent:
		return fmt.Sprintf("%s is blocked by local content that ncsync did not publish: %s", removal, list)
	case BlockExcluded:
		if removal == "" {
			return "encrypted or inaccessible scope that ncsync does not mirror: " + list
		}
		return fmt.Sprintf("%s is inside an encrypted or inaccessible scope that ncsync does not mirror: %s", removal, list)
	default:
		if removal == "" {
			return "waiting on " + list
		}
		return fmt.Sprintf("%s waits for unresolved work: %s", removal, list)
	}
}

func renderCauses(causes []Cause, extra, show, pathBytes int) string {
	shown := min(len(causes), show)
	parts := make([]string, 0, shown)
	for _, cause := range causes[:shown] {
		part := displayPath(cause.Path, pathBytes)
		if cause.Note != "" {
			part += " (" + cause.Note + ")"
		}
		parts = append(parts, part)
	}
	text := strings.Join(parts, ", ")
	if rest := len(causes) - shown + extra; rest > 0 {
		text += fmt.Sprintf(" and %d more", rest)
	}
	return text
}

// displayPath quotes a mirror-relative path, shortened on a character boundary.
func displayPath(path string, limit int) string {
	if path == "" {
		return "the mirror root"
	}
	shortened := false
	if len(path) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(path[cut]) {
			cut--
		}
		path, shortened = path[:cut], true
	}
	quoted := strconv.Quote(path)
	if shortened {
		quoted = quoted[:len(quoted)-1] + "…\""
	}
	return quoted
}

// blockerSet collects blockers within fixed bounds. A kind that is dropped for
// lack of room still decides Primary.
type blockerSet struct {
	err IncompleteError
}

func (s *blockerSet) add(blocker Blocker) {
	if len(blocker.Causes) > maxCauses {
		blocker.Extra += len(blocker.Causes) - maxCauses
		blocker.Causes = blocker.Causes[:maxCauses]
	}
	if s.err.kinds == nil {
		s.err.kinds = map[BlockKind]bool{}
	}
	s.err.kinds[blocker.Kind] = true
	if len(s.err.Blockers) < maxBlockers {
		s.err.Blockers = append(s.err.Blockers, blocker)
		return
	}
	s.err.Omitted++
}

func (s *blockerSet) empty() bool { return len(s.err.Blockers)+s.err.Omitted == 0 }

// result returns the error, or nil when nothing blocked.
func (s *blockerSet) result() *IncompleteError {
	if s.empty() {
		return nil
	}
	result := s.err
	return &result
}

// Blocked returns the blockers of err, if it carries any. Status uses it to
// choose a reason; the paths stay in logs.
func Blocked(err error) (*IncompleteError, bool) {
	var blocked *IncompleteError
	if errors.As(err, &blocked) {
		return blocked, true
	}
	return nil, false
}
