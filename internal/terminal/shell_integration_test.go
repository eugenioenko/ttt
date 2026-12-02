package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestIntegrateShellAddsBashRcfile(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	shell, args := IntegrateShell("/usr/bin/bash", nil)
	if shell != "/usr/bin/bash" || len(args) != 2 || args[0] != "--rcfile" {
		t.Fatalf("IntegrateShell(bash) = %q %q, want --rcfile", shell, args)
	}
	script, err := os.ReadFile(args[1])
	if err != nil || string(script) != string(bashIntegration) {
		t.Fatalf("rcfile %s does not hold the integration script: %v", args[1], err)
	}
	if _, again := IntegrateShell("bash", nil); !slices.Equal(again, args) {
		t.Fatalf("second call used %q, want %q", again, args)
	}
}

func TestIntegrateShellLeavesOtherLaunchesAlone(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		shell string
		args  []string
	}{
		{"/usr/bin/fish", nil},
		{"/bin/zsh", nil},
		{"/bin/bash", []string{"-l"}},
	} {
		shell, args := IntegrateShell(tc.shell, tc.args)
		if shell != tc.shell || !slices.Equal(args, tc.args) {
			t.Errorf("IntegrateShell(%q, %q) = %q %q, want it unchanged", tc.shell, tc.args, shell, args)
		}
	}
}

// A foreign PS0 may end in a raw "ESC \" (an ST terminator, as vte.sh leaves
// it). PS0 goes through prompt expansion, so a prompt-escape "\e" appended
// right after that backslash would collapse into "\\" plus a literal "e".
// The mark is written as raw bytes instead.
func TestBashIntegrationMarksPS0AfterForeignTail(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash integration is not used on Windows")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	if exec.Command(bash, "-c", "((BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 4)))").Run() != nil {
		t.Skip("bash < 4.4 has no PS0")
	}
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", home)
	foreign := `PS0=$'\E]666;foreign!\E\\'` + "\n"
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(foreign), 0o644); err != nil {
		t.Fatal(err)
	}
	shell, args := IntegrateShell(bash, nil)
	if len(args) != 2 || args[0] != "--rcfile" {
		t.Fatalf("IntegrateShell args = %q, want --rcfile <path>", args)
	}
	want := "\x1b]666;foreign!\x1b\\\x1b]133;C\a"
	for name, script := range map[string]string{
		"once":  `__ttt_prompt_mark; printf '%s' "${PS0@P}"`,
		"twice": `__ttt_prompt_mark; __ttt_prompt_mark; printf '%s' "${PS0@P}"`,
	} {
		// Without -i and with --noprofile --norc, system startup scripts such as
		// /etc/bash.bashrc cannot print to stdout. The integration script still
		// sources the temporary home's .bashrc, which sets the foreign PS0 tail.
		cmd := exec.Command(shell, "--noprofile", "--norc", "-c", `. "$1"; `+script, "bash", args[1])
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TERM=dumb"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(out) != want {
			t.Errorf("%s: expanded PS0 = %q, want %q", name, out, want)
		}
	}
}
