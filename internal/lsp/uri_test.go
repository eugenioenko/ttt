package lsp

import (
	"path/filepath"
	"strings"
	"testing"
)

// A relative path used to turn its first segment into the URI authority, which
// is what crashed marksman: "Invalid URI: The hostname could not be parsed",
// taking the language server down for the rest of the session.
func TestFileURIRejectsAnAuthority(t *testing.T) {
	for _, path := range []string{"docs/note.md", "note.md", "./a/b.md"} {
		uri := FileURI(path)
		if !strings.HasPrefix(uri, "file:///") {
			t.Errorf("FileURI(%q) = %q, want a file:/// URI with no authority", path, uri)
		}
	}
}

// Spaces are common in real directories and are not valid in a URI unescaped.
func TestFileURIEscapesSpaces(t *testing.T) {
	uri := FileURI("/home/u/Ingenieria en Sistemas/note.md")
	if strings.Contains(uri, " ") {
		t.Errorf("FileURI kept a raw space: %q", uri)
	}
	if !strings.Contains(uri, "%20") {
		t.Errorf("FileURI did not escape the spaces: %q", uri)
	}
}

func TestFileURIRoundTrip(t *testing.T) {
	for _, path := range []string{
		"/home/u/plain.md",
		"/home/u/with space/note.md",
		"/home/u/acentuado/ñoño.md",
		"/home/u/100% real/note.md",
	} {
		if got := URIToPath(FileURI(path)); got != path {
			t.Errorf("round trip of %q gave %q", path, got)
		}
	}
}

// Issue #933: a Windows path became "file://C:%5CUsers...", which phpantom
// rejects at initialize as an invalid hostname.
func TestFileURIWindows(t *testing.T) {
	for _, tc := range []struct{ path, uri string }{
		{`C:\Users\NHI\Downloads\php_demo`, "file:///C:/Users/NHI/Downloads/php_demo"},
		{`C:\Users\NHI\with space\a.php`, "file:///C:/Users/NHI/with%20space/a.php"},
		{`\\server\share\dir\a.php`, "file://server/share/dir/a.php"},
		{`\\localhost\share\a.php`, "file://localhost/share/a.php"},
	} {
		if got := fileURI(tc.path, true); got != tc.uri {
			t.Errorf("fileURI(%q) = %q, want %q", tc.path, got, tc.uri)
		}
		if got := uriToPath(tc.uri, true); got != tc.path {
			t.Errorf("uriToPath(%q) = %q, want %q", tc.uri, got, tc.path)
		}
	}
}

func TestURIToPathWindowsNormalizesDrive(t *testing.T) {
	for _, uri := range []string{"file:///c%3A/x/a.php", "file:///c:/x/a.php", "file:///C:/x/a.php", "file://localhost/C:/x/a.php"} {
		if got := uriToPath(uri, true); got != `C:\x\a.php` {
			t.Errorf("uriToPath(%q) = %q, want %q", uri, got, `C:\x\a.php`)
		}
	}
}

func TestFileURIWindowsNormalizesDrive(t *testing.T) {
	if got := fileURI(`c:\x\a.php`, true); got != "file:///C:/x/a.php" {
		t.Errorf("fileURI(%q) = %q, want %q", `c:\x\a.php`, got, "file:///C:/x/a.php")
	}
}

func TestFilePathFromURI(t *testing.T) {
	valid := map[string]string{
		"file:///home/u/a.go":                 "/home/u/a.go",
		"file:///home/u/with%20space/note.md": "/home/u/with space/note.md",
		"file://localhost/home/u/a.go":        "/home/u/a.go",
		"FILE:///home/u/a.go":                 "/home/u/a.go",
		"file:///home/u/100%25.go":            "/home/u/100%.go",
	}
	for uri, want := range valid {
		if got, ok := filePathFromURI(uri, false); !ok || got != want {
			t.Errorf("FilePathFromURI(%q) = %q, %v, want %q, true", uri, got, ok, want)
		}
	}
	invalid := []string{
		"",
		"https://example.com/a.go",
		"untitled:Untitled-1",
		"/plain/path.go",
		"file:relative.go",
		"file://",
		"file:///a.go?query=1",
		"file:///a.go#fragment",
		"file:///a.go#",
		"file://evil.example/a.go",
		"file://user@localhost/a.go",
		"file:///a%01b.go",
		"file:///a%09b.go",
		"file:///a b.go",
		"file:///a%zz.go",
		"file://localhost",
	}
	for _, uri := range invalid {
		if got, ok := filePathFromURI(uri, false); ok {
			t.Errorf("filePathFromURI(%q, posix) = %q, true, want rejection", uri, got)
		}
	}
}

func TestFilePathFromURIWindows(t *testing.T) {
	valid := map[string]string{
		"file:///C:/x/a.php":          `C:\x\a.php`,
		"file:///c:/x/a.php":          `C:\x\a.php`,
		"file://localhost/C:/x/a.php": `C:\x\a.php`,
		"file://server/share/a.php":   `\\server\share\a.php`,
	}
	for uri, want := range valid {
		if got, ok := filePathFromURI(uri, true); !ok || got != want {
			t.Errorf("filePathFromURI(%q, windows) = %q, %v, want %q, true", uri, got, ok, want)
		}
	}
	for _, uri := range []string{
		"https://example.com/a.php",
		"file:relative.php",
		"file:///C:a.php",
		"file:///a.php",
		"file://server",
		"file://server/",
		"file:///C:/a.php?x=1",
		"file:///C:/a%01.php",
	} {
		if got, ok := filePathFromURI(uri, true); ok {
			t.Errorf("filePathFromURI(%q, windows) = %q, true, want rejection", uri, got)
		}
	}
}

// Windows authority validation (corrective cycle WS-SYM-TARGET): a drive URI
// may carry only an empty or localhost authority — a foreign authority must
// never be silently discarded on conversion to a local drive path — and a UNC
// URI must name an ordinary server and share. The device-namespace aliases
// (".", "?") are not ordinary servers. Valid drive, localhost, and UNC forms
// stay accepted.
func TestFilePathFromURIWindowsAuthorityValidation(t *testing.T) {
	valid := map[string]string{
		"file:///C:/x/a.php":             `C:\x\a.php`,
		"file://localhost/C:/x/a.php":    `C:\x\a.php`,
		"file://LOCALHOST/C:/x/a.php":    `C:\x\a.php`,
		"file://server/share/a.php":      `\\server\share\a.php`,
		"file://server/share/dir/a.php":  `\\server\share\dir\a.php`,
		"file://my-server_1/share/a.php": `\\my-server_1\share\a.php`,
		"file://docs.example.com/s/a.md": `\\docs.example.com\s\a.md`,
		"file://localhost/share/a.php":   `\\localhost\share\a.php`,
	}
	for uri, want := range valid {
		if got, ok := filePathFromURI(uri, true); !ok || got != want {
			t.Errorf("filePathFromURI(%q, windows) = %q, %v, want %q, true", uri, got, ok, want)
		}
	}
	invalid := []string{
		"file://evil.example/C:/x/a.php", // non-local authority on a drive path
		"file://example.com/C:/x/a.php",
		"file://user@evil.example/C:/x/a.php", // userinfo
		"file://server:8080/C:/x/a.php",       // authority with port on drive path
		"file://./share/a.php",                // device namespace alias "."
		"file://?/share/a.php",                // device namespace alias "?"
		"file://../share/a.php",               // not an ordinary server name
		"file://server:8080/share/a.php",      // UNC authority with port
		"file://server//a.php",                // empty share
		"file://server/./a.php",               // "." share
		"file://server/../a.php",              // ".." share
		"file://ser ver/share/a.php",          // raw space (already rejected raw)
		"file://server/sh%3Aare/a.php",        // decoded ":" in share
	}
	for _, uri := range invalid {
		if got, ok := filePathFromURI(uri, true); ok {
			t.Errorf("filePathFromURI(%q, windows) = %q, true, want rejection", uri, got)
		}
	}
}

// Absolute paths are what the rest of the app works in; a relative one reaching
// the server would make every position it reports refer to another file.
func TestFileURIIsAbsolute(t *testing.T) {
	got := URIToPath(FileURI("relative/note.md"))
	if !filepath.IsAbs(got) {
		t.Errorf("FileURI(%q) resolved to %q, which is not absolute", "relative/note.md", got)
	}
}
