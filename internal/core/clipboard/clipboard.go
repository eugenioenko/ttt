package clipboard

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const clipboardTimeout = time.Second

var (
	content   string
	version   uint64
	useSystem = true
	oscWriter io.Writer
)

func DisableSystem() {
	useSystem = false
}

// SetOSCWriter sets the destination for OSC 52 clipboard escape sequences.
// Without this, OSC 52 writes to raw stderr which leaks escape sequences in
// headless, piped, and unsupported terminal contexts. Set to the tcell tty.
func SetOSCWriter(w io.Writer) {
	oscWriter = w
}

func Set(s string) {
	version++
	content = s
	if useSystem {
		writeSystemClipboard(s)
	}
}

func Version() uint64 { return version }

func Get() string {
	if useSystem {
		if sys, ok := readSystemClipboard(); ok {
			return sys
		}
	}
	return content
}

// Set has already retained a process-local copy; external backends are best-effort.
func writeSystemClipboard(s string) {
	// Only emit OSC 52 when a writer is configured — avoids leaking escape sequences
	if oscWriter != nil {
		encoded := base64.StdEncoding.EncodeToString([]byte(s))
		_, _ = fmt.Fprintf(oscWriter, "\033]52;c;%s\a", encoded)
	}

	if name, args := findCopyCmd(); name != "" {
		ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
		defer cancel()
		c := exec.CommandContext(ctx, name, args...)
		c.WaitDelay = 100 * time.Millisecond
		c.Stdin = strings.NewReader(s)
		_ = c.Run()
	}
}

func readSystemClipboard() (string, bool) {
	name, args := findPasteCmd()
	if name == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()

	if filepath.Base(name) == "wl-paste" {
		types, err := pasteOutput(ctx, name, "--list-types")
		if err != nil {
			return "", false
		}
		offered := strings.TrimSpace(string(types))
		// wl-paste --type text can select image/svg+xml.
		mimeType := waylandTextType(offered)
		if mimeType == "" {
			return "", offered != ""
		}
		args = append(args, "--type", mimeType)
	}

	out, err := pasteOutput(ctx, name, args...)
	if err != nil || len(out) == 0 {
		return "", false
	}
	return string(out), true
}

func pasteOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.WaitDelay = 100 * time.Millisecond
	return c.Output()
}

func waylandTextType(offered string) string {
	var plain, other string
	for line := range strings.SplitSeq(offered, "\n") {
		mimeType := strings.TrimSpace(line)
		mediaType, _, _ := strings.Cut(strings.ToLower(mimeType), ";")
		switch {
		case strings.EqualFold(mimeType, "text/plain;charset=utf-8"):
			return mimeType
		case mediaType == "text/plain":
			plain = cmp.Or(plain, mimeType)
		case strings.HasPrefix(mediaType, "text/"), mimeType == "UTF8_STRING", mimeType == "TEXT", mimeType == "STRING":
			other = cmp.Or(other, mimeType)
		}
	}
	return cmp.Or(plain, other)
}

func findCopyCmd() (string, []string) {
	if runtime.GOOS == "darwin" {
		return "pbcopy", nil
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if p, err := exec.LookPath("wl-copy"); err == nil {
			return p, nil
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if p, err := exec.LookPath("xclip"); err == nil {
			return p, []string{"-selection", "clipboard"}
		}
		if p, err := exec.LookPath("xsel"); err == nil {
			return p, []string{"--clipboard", "--input"}
		}
	}
	return "", nil
}

func findPasteCmd() (string, []string) {
	if runtime.GOOS == "darwin" {
		return "pbpaste", nil
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if p, err := exec.LookPath("wl-paste"); err == nil {
			return p, []string{"--no-newline"}
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if p, err := exec.LookPath("xclip"); err == nil {
			return p, []string{"-selection", "clipboard", "-o"}
		}
		if p, err := exec.LookPath("xsel"); err == nil {
			return p, []string{"--clipboard", "--output"}
		}
	}
	return "", nil
}
