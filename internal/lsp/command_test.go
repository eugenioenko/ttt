package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCommandPath(t *testing.T) {
	root := t.TempDir()
	absolute := filepath.Join(t.TempDir(), "server")
	for _, tc := range []struct{ command, want string }{
		{"gopls", "gopls"},
		{absolute, absolute},
		{".lathe/lathe-launcher.sh", filepath.Join(root, ".lathe", "lathe-launcher.sh")},
	} {
		if got := CommandPath(tc.command, root); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.command, got, tc.want)
		}
	}
}

func TestNewClientStartsProjectLauncherOutsideCWD(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix launcher")
	}
	root := t.TempDir()
	dir := filepath.Join(root, ".lathe")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(dir, "lathe-launcher.sh")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\ncat >/dev/null\n"), 0755); err != nil {
		t.Fatal(err)
	}
	client, err := NewClient([]string{".lathe/lathe-launcher.sh"}, root, ClientHooks{})
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
}

func TestMissingCommandChecksWindowsScript(t *testing.T) {
	root := t.TempDir()
	shell := filepath.Join(t.TempDir(), "cmd.exe")
	if err := os.WriteFile(shell, nil, 0755); err != nil {
		t.Fatal(err)
	}
	command := []string{shell, "/d", "/s", "/c", `.lathe\lathe-launcher.cmd`}
	script := filepath.Join(root, ".lathe", "lathe-launcher.cmd")
	if got := MissingCommand(command, root); got != script {
		t.Fatalf("missing = %q, want %q", got, script)
	}
	if err := os.MkdirAll(filepath.Dir(script), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if got := MissingCommand(command, root); got != "" {
		t.Fatalf("available command reported missing: %s", got)
	}
	if err := os.Remove(shell); err != nil {
		t.Fatal(err)
	}
	if got := MissingCommand(command, root); got != shell {
		t.Fatalf("missing shell = %q, want %q", got, shell)
	}
}
