package dav

import (
	"testing"
)

func TestValidateDAVPath(t *testing.T) {
	for _, path := range []string{"folder/file.txt", "unicode/é", ""} {
		if err := validateDAVPath(path, true); err != nil {
			t.Errorf("valid path %q rejected: %v", path, err)
		}
	}
	for _, path := range []string{"../escape", "a/../b", "a//b", "./a", `a\b`, "a\x00b", "a\nb"} {
		if err := validateDAVPath(path, true); err == nil {
			t.Errorf("invalid path %q accepted", path)
		}
	}
	if err := validateDAVPath("", false); err == nil {
		t.Fatal("empty non-root path accepted")
	}
}

func TestPathFromHrefScopesAndDecodesDAVPaths(t *testing.T) {
	client, err := New(Options{BaseURL: "https://cloud.example.test/nc", User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		href string
		want string
	}{
		{href: "/nc/remote.php/dav/files/alice/", want: ""},
		{href: "/nc/remote.php/dav/files/alice/folder/a%20b.txt", want: "folder/a b.txt"},
		{href: "https://cloud.example.test/nc/remote.php/dav/files/alice/file", want: "file"},
	} {
		got, err := client.pathFromHref(tc.href)
		if err != nil {
			t.Errorf("pathFromHref(%q): %v", tc.href, err)
			continue
		}
		if got != tc.want {
			t.Errorf("pathFromHref(%q) = %q, want %q", tc.href, got, tc.want)
		}
	}
}

func TestPathFromHrefRejectsOutOfScopeAndAmbiguousPaths(t *testing.T) {
	client, err := New(Options{BaseURL: "https://cloud.example.test", User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for _, href := range []string{
		"/remote.php/dav/files/alice-other/file",
		"https://attacker.example.test/remote.php/dav/files/alice/file",
		"/remote.php/dav/files/alice/a%2Fb",
		"/remote.php/dav/files/alice/../other",
		"/remote.php/dav/files/alice/file?download=1",
	} {
		if _, err := client.pathFromHref(href); err == nil {
			t.Errorf("unsafe href %q accepted", href)
		}
	}
}
