package lsp

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

// FileURI builds the file:// URI a language server is handed for a path.
//
// Concatenating the path onto the scheme is not enough. A relative path turns
// its first segment into the authority — "docs/a.md" becomes "file://docs/a.md",
// where "docs" is the hostname — and a path containing a space is not a valid
// URI at all. Servers that parse URIs strictly reject both; marksman crashes
// outright on the first, taking the server down for the rest of the session.
// On Windows a drive path has the same problem: "C:\x" must become
// "file:///C:/x", not "file://C:%5Cx", which phpantom rejects at initialize.
func FileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return fileURI(path, runtime.GOOS == "windows")
}

func fileURI(path string, windows bool) string {
	u := &url.URL{Scheme: "file"}
	if windows {
		path = strings.ReplaceAll(path, `\`, "/")
		if unc, ok := strings.CutPrefix(path, "//"); ok {
			u.Host, path, _ = strings.Cut(unc, "/")
		} else if hasDrive(path) {
			path = upperDrive(path)
		}
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.Path = path
	return u.String()
}

// URIToPath is the inverse, undoing the escaping FileURI applies.
func URIToPath(uri string) string {
	return uriToPath(uri, runtime.GOOS == "windows")
}

func uriToPath(uri string, windows bool) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return strings.TrimPrefix(uri, "file://")
	}
	if !windows {
		return u.Path
	}
	path := u.Path
	if drive := strings.TrimPrefix(path, "/"); hasDrive(drive) {
		path = upperDrive(drive)
	} else if u.Host != "" {
		path = "//" + u.Host + path
	}
	return strings.ReplaceAll(path, "/", `\`)
}

// FilePathFromURI strictly converts a server-supplied file URI to a local
// path. Unlike URIToPath it never guesses: a non-file scheme, an unexpected
// authority, query/fragment/userinfo, a relative or opaque form, raw spaces
// or controls, or a decoded control in the path all report false instead of
// being reinterpreted as some other target. On Windows a host is a UNC
// server and is preserved; elsewhere only an empty host or localhost is.
func FilePathFromURI(uri string) (string, bool) {
	return filePathFromURI(uri, runtime.GOOS == "windows")
}

func filePathFromURI(uri string, windows bool) (string, bool) {
	for i := 0; i < len(uri); i++ {
		if uri[i] <= ' ' || uri[i] == 0x7f {
			return "", false
		}
	}
	if strings.ContainsAny(uri, "?#") {
		return "", false
	}
	u, err := url.Parse(uri)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Opaque != "" || u.User != nil {
		return "", false
	}
	if strings.ContainsFunc(u.Path, func(r rune) bool { return unicode.IsControl(r) }) {
		return "", false
	}
	if !windows {
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return "", false
		}
		if !strings.HasPrefix(u.Path, "/") {
			return "", false
		}
		return u.Path, true
	}
	if drive := strings.TrimPrefix(u.Path, "/"); hasDrive(drive) {
		// A drive path is local: only an empty or localhost authority is
		// meaningful, and a port is never. A foreign authority must not be
		// silently discarded on conversion to a local drive path.
		if u.Port() != "" || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
			return "", false
		}
		if len(drive) < 3 || drive[2] != '/' {
			return "", false
		}
		return strings.ReplaceAll(upperDrive(drive), "/", `\`), true
	}
	if u.Port() != "" || !validUNCServer(u.Hostname()) || !strings.HasPrefix(u.Path, "/") || u.Path == "/" {
		return "", false
	}
	if share, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/"); !validUNCShare(share) {
		return "", false
	}
	return `\\` + u.Hostname() + strings.ReplaceAll(u.Path, "/", `\`), true
}

// validUNCServer reports whether host is an ordinary UNC server name. The
// Win32 device-namespace aliases "." and "?" (\\.\ and \\?\) are not ordinary
// servers, and neither are empty dot labels or labels that start or end with
// a hyphen.
func validUNCServer(host string) bool {
	if host == "" || host == "." || host == ".." || host == "?" {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
				return false
			}
		}
	}
	return true
}

func validUNCShare(share string) bool {
	if share == "" || share == "." || share == ".." {
		return false
	}
	return !strings.ContainsAny(share, `/\:?"<>|`)
}

func hasDrive(path string) bool {
	return len(path) >= 2 && path[1] == ':' &&
		(('a' <= path[0] && path[0] <= 'z') || ('A' <= path[0] && path[0] <= 'Z'))
}

// Servers may send the drive in lowercase ("file:///c%3A/x") while the app
// compares paths byte for byte, so both directions use the uppercase form.
func upperDrive(path string) string {
	return strings.ToUpper(path[:1]) + path[1:]
}
