//go:build linux

package main

import (
	"fmt"
	"net/http"
	"testing"

	"ncsync/internal/dav"
)

func convContent(label string) []byte { return []byte("content of " + label) }

// convTree builds a server tree from alternating path and content values; a
// path ending in "/" is a directory.
func convSeed(remote *convRemote, paths ...string) {
	for _, name := range paths {
		if name[len(name)-1] == '/' {
			remote.Mkdir(name[:len(name)-1])
			continue
		}
		remote.Put(name, convContent(name))
	}
}

// convScenario is one legitimate sequence of server-side changes. setup builds
// the tree that is mirrored first; mutate then changes the server, optionally
// pacing the mirror with h.minutes between steps.
type convScenario struct {
	name   string
	setup  []string
	mutate func(h *convHarness)
	// before runs ahead of the first sync, to prepare local content.
	before func(h *convHarness)
	// encrypted marks scenarios whose server keeps encrypted folders, which the
	// mirror reports as incomplete coverage forever instead of resolving.
	encrypted bool
}

var convScenarios = []convScenario{
	{name: "initial copy only", setup: []string{"a/", "a/b/c.txt", "top.txt"}, mutate: func(*convHarness) {}},
	{name: "delete file at depth one", setup: []string{"d/x", "d/y", "top"}, mutate: func(h *convHarness) { h.remote.Remove("d/x") }},
	{name: "delete file at depth four", setup: []string{"a/b/c/d/leaf", "a/b/c/d/keep", "a/other"}, mutate: func(h *convHarness) { h.remote.Remove("a/b/c/d/leaf") }},
	{name: "delete a whole subtree", setup: []string{"a/b/c/f1", "a/b/f2", "a/f3", "keep"}, mutate: func(h *convHarness) { h.remote.Remove("a") }},
	{name: "delete every file but keep the directory", setup: []string{"d/x", "d/y"}, mutate: func(h *convHarness) { h.remote.Remove("d/x"); h.remote.Remove("d/y") }},
	{name: "modify nested file and delete its sibling", setup: []string{"d/x", "d/y"}, mutate: func(h *convHarness) { h.remote.Put("d/x", []byte("new")); h.remote.Remove("d/y") }},
	{name: "create new nested tree", setup: []string{"keep"}, mutate: func(h *convHarness) { h.remote.Put("n/m/o/file", []byte("fresh")) }},
	{name: "delete and restore the same path", setup: []string{"d/x", "d/y"}, mutate: func(h *convHarness) {
		h.remote.Remove("d/x")
		h.minutes(20)
		h.remote.Put("d/x", convContent("d/x"))
	}},
	{name: "recreate a directory with different contents", setup: []string{"d/x", "d/y", "keep"}, mutate: func(h *convHarness) {
		h.remote.Remove("d")
		h.remote.Put("d/z", []byte("z"))
	}},
	{name: "move a file between directories", setup: []string{"a/x", "b/keep"}, mutate: func(h *convHarness) { h.remote.Move("a/x", "b/x") }},
	{name: "rename a directory with contents", setup: []string{"a/b/c", "a/d", "keep"}, mutate: func(h *convHarness) { h.remote.Move("a", "renamed") }},
	{name: "move a directory deeper", setup: []string{"a/b/c", "x/keep"}, mutate: func(h *convHarness) { h.remote.Move("a", "x/y/a") }},
	{name: "replace a file with a directory", setup: []string{"n", "keep"}, mutate: func(h *convHarness) {
		h.remote.Replace("n", true, nil)
		h.remote.Put("n/inside", []byte("in"))
	}},
	{name: "replace a directory with a file", setup: []string{"n/inside", "n/deep/leaf", "keep"}, mutate: func(h *convHarness) { h.remote.Replace("n", false, []byte("now a file")) }},
	{name: "staggered deletions then the directory", setup: []string{"d/a", "d/b", "d/c", "keep"}, mutate: func(h *convHarness) {
		h.remote.Remove("d/a")
		h.minutes(30)
		h.remote.Remove("d/b")
		h.minutes(30)
		h.remote.Remove("d/c")
		h.minutes(30)
		h.remote.Remove("d")
	}},
	{name: "file created then deleted before it is downloaded", setup: []string{"keep"}, mutate: func(h *convHarness) {
		h.remote.Put("d/transient", []byte("brief"))
		h.remote.onOpen = func(path string) {
			if path == "d/transient" {
				h.remote.onOpen = nil
				h.remote.Remove("d/transient")
			}
		}
	}},
	{name: "directory deleted after its parent listed it", setup: []string{"keep"}, mutate: func(h *convHarness) {
		h.remote.Put("d/f", []byte("f"))
		h.remote.onList = func(path string) {
			if path == "d" {
				h.remote.onList = nil
				h.remote.Remove("d")
			}
		}
	}},
	{name: "foreign local file blocks only its own directory", setup: []string{"a-gone", "d/x", "d/sub/y", "keep"}, mutate: func(h *convHarness) {
		h.keepLocalFile("d/foreign.txt", "not from the server")
		h.remote.Remove("a-gone")
		h.remote.Remove("d")
	}},
	// A directory that already existed locally is adopted as a container; its
	// presence never authorizes removing it, but everything the service
	// published inside it is still removed.
	{name: "adopted local directory keeps only itself", setup: []string{"pre/f", "pre/deep/g", "keep"}, before: func(h *convHarness) {
		h.keepLocalDir("pre")
	}, mutate: func(h *convHarness) { h.remote.Remove("pre") }},
	{name: "deleting a file while an encrypted folder exists", encrypted: true, setup: []string{"gone", "keep", "secret/"}, mutate: func(h *convHarness) {
		h.remote.SetEncrypted("secret", true)
		h.minutes(5)
		h.remote.Remove("gone")
	}},
	{name: "deleting nested files beside an encrypted folder", encrypted: true, setup: []string{"a/b/gone", "a/b/keep", "secret/doc"}, mutate: func(h *convHarness) {
		h.remote.SetEncrypted("secret", true)
		h.minutes(5)
		h.remote.Remove("a/b/gone")
	}},
	{name: "mirrored content is retained while its folder is encrypted", encrypted: true, setup: []string{"secret/doc", "secret/deep/doc2", "keep"}, mutate: func(h *convHarness) {
		h.remote.SetEncrypted("secret", true)
	}},
	{name: "encrypted folder is deleted on the server", setup: []string{"secret/doc", "secret/deep/doc2", "keep"}, mutate: func(h *convHarness) {
		h.remote.SetEncrypted("secret", true)
		h.minutes(5)
		h.remote.Remove("secret")
	}},
	{name: "encrypted folder is decrypted again and then changed", setup: []string{"secret/doc", "keep"}, mutate: func(h *convHarness) {
		h.remote.SetEncrypted("secret", true)
		h.minutes(5)
		h.remote.SetEncrypted("secret", false)
		h.minutes(5)
		h.remote.Remove("secret/doc")
		h.remote.Put("secret/new", []byte("new"))
	}},
}

func TestMirrorConvergesAfterServerChanges(t *testing.T) {
	for _, scenario := range convScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			h := newConvHarness(t)
			convSeed(h.remote, scenario.setup...)
			if scenario.before != nil {
				scenario.before(h)
			}
			h.minutes(2)
			h.requireConverged("initial copy")
			scenario.mutate(h)
			h.settle()
			if scenario.encrypted {
				h.requireConvergedExceptExcluded(fmt.Sprintf("after %q", scenario.name))
				return
			}
			h.requireConverged(fmt.Sprintf("after %q", scenario.name))
		})
	}
}

// TestDeletionWaitsForUnresolvedCoverage is the safety counterpart of the
// convergence tests. A removal must not be applied while the coverage it rests
// on is incomplete: here a sibling directory cannot be listed, so its parent
// cannot be certified even though the removed file's own directory was listed
// completely and repeatedly. Once the server recovers the mirror converges.
func TestDeletionWaitsForUnresolvedCoverage(t *testing.T) {
	h := newConvHarness(t)
	convSeed(h.remote, "a/b/x", "a/c/y", "keep")
	h.minutes(3)
	h.requireConverged("initial copy")

	h.remote.Remove("a/b/x")
	h.remote.SetListError("a/c", &dav.StatusError{Method: "PROPFIND", Path: "a/c", Code: http.StatusInternalServerError, Status: "500 Internal Server Error"})
	h.settle()
	if !nestedRemovalLocalExists(t, h.fx.guard, "a/b/x") {
		t.Fatalf("a/b/x was removed while its ancestor could not be certified because a/c failed to list\n%s", h.dump())
	}

	h.remote.SetListError("a/c", nil)
	h.settle()
	h.requireConverged("after the sibling directory became listable again")
}
