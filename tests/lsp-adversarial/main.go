// Command lsp-adversarial drives ttt against a hostile language server.
//
//	go build -o bin/lsp-adversarial ./tests/lsp-adversarial
//	bin/lsp-adversarial run -ttt bin/ttt -out /tmp/adv [-j 6] [-only regexp]
//	bin/lsp-adversarial serve -scenario NAME -trace PATH   (started by ttt)
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: lsp-adversarial run|serve|list [flags]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		name := fs.String("scenario", "", "")
		trace := fs.String("trace", "", "")
		_ = fs.Parse(os.Args[2:])
		if err := serve(*name, *trace); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "list":
		for _, sc := range scenarios {
			fmt.Printf("%-32s %-16s %s\n", sc.Name, sc.Category, sc.Desc)
		}
	case "run":
		fs := flag.NewFlagSet("run", flag.ExitOnError)
		tttBin := fs.String("ttt", "bin/ttt", "")
		out := fs.String("out", "", "")
		jobs := fs.Int("j", 4, "")
		only := fs.String("only", "", "")
		_ = fs.Parse(os.Args[2:])
		if err := runAll(*tttBin, *out, *jobs, *only); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		os.Exit(2)
	}
}

func ignoreTerm() {
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGPIPE)
}

type result struct {
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Desc        string   `json:"desc"`
	Verdicts    []string `json:"verdicts"`
	ExitCode    int      `json:"exit_code"`
	TimedOut    bool     `json:"timed_out"`
	Seconds     float64  `json:"seconds"`
	MaxRSSMiB   int64    `json:"max_rss_mib"`
	Live        bool     `json:"live"`
	Recovered   bool     `json:"recovered"`
	Crash       string   `json:"crash,omitempty"`
	ExecError   string   `json:"exec_error,omitempty"`
	SideEffects []string `json:"side_effects,omitempty"`
	Escapes     string   `json:"escapes,omitempty"`
	Orphans     int      `json:"orphans,omitempty"`
	Dir         string   `json:"dir"`
}

func runAll(tttBin, out string, jobs int, only string) error {
	if out == "" {
		return errors.New("-out is required")
	}
	tttBin, _ = filepath.Abs(tttBin)
	out, _ = filepath.Abs(out)
	self, err := os.Executable()
	if err != nil {
		return err
	}
	var re *regexp.Regexp
	if only != "" {
		re = regexp.MustCompile(only)
	}
	var selected []*scenario
	for _, sc := range scenarios {
		if re == nil || re.MatchString(sc.Name) {
			selected = append(selected, sc)
		}
	}
	results := make([]*result, len(selected))
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	for i, sc := range selected {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r := runOne(self, tttBin, filepath.Join(out, sc.Name), sc)
			results[i] = r
			fmt.Printf("%-32s %-40s %5.1fs rss=%dMiB\n", r.Name, strings.Join(r.Verdicts, ","), r.Seconds, r.MaxRSSMiB)
		}()
	}
	wg.Wait()
	sort.SliceStable(results, func(i, j int) bool { return results[i].Category < results[j].Category })
	data, _ := json.MarshalIndent(results, "", "  ")
	if err := os.WriteFile(filepath.Join(out, "results.json"), data, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "summary.md"), []byte(summary(results)), 0o644)
}

func summary(results []*result) string {
	var b strings.Builder
	b.WriteString("| scenario | category | verdict | s | RSS MiB | details |\n|---|---|---|---|---|---|\n")
	for _, r := range results {
		var details []string
		if r.Crash != "" {
			details = append(details, "crash: "+oneLine(r.Crash, 160))
		}
		if r.ExecError != "" {
			details = append(details, "exec: "+oneLine(r.ExecError, 120))
		}
		details = append(details, r.SideEffects...)
		if r.Escapes != "" {
			details = append(details, "escapes: "+r.Escapes)
		}
		if r.Orphans > 0 {
			details = append(details, fmt.Sprintf("%d orphan server(s)", r.Orphans))
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %.1f | %d | %s |\n", r.Name, r.Category, strings.Join(r.Verdicts, ", "), r.Seconds, r.MaxRSSMiB, strings.ReplaceAll(strings.Join(details, "; "), "|", "\\|"))
	}
	return b.String()
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}

func runOne(self, tttBin, dir string, sc *scenario) *result {
	r := &result{Name: sc.Name, Category: sc.Category, Desc: sc.Desc, Dir: dir}
	_ = os.RemoveAll(dir)
	work := filepath.Join(dir, "work")
	outside := filepath.Join(dir, "outside")
	cfgDir := filepath.Join(dir, "config")
	for _, d := range []string{work, outside, cfgDir} {
		_ = os.MkdirAll(d, 0o755)
	}
	content := sc.Content
	if content == "" {
		content = defaultContent
	}
	mainJS := filepath.Join(work, "main.js")
	_ = os.WriteFile(mainJS, []byte(content), 0o644)
	_ = os.WriteFile(filepath.Join(work, "other.js"), []byte("// OTHER\nexport const other = 1;\n"), 0o644)
	_ = os.WriteFile(filepath.Join(outside, "sentinel.txt"), []byte("SENTINEL\n"), 0o644)
	if strings.Contains(sc.Name, "binary") {
		blob := make([]byte, 20<<20)
		rand.New(rand.NewSource(1)).Read(blob)
		_ = os.WriteFile(filepath.Join(outside, "blob.bin"), blob, 0o644)
	}
	if strings.Contains(sc.Name, "fifo") {
		_ = syscall.Mkfifo(filepath.Join(outside, "fifo"), 0o644)
	}
	before := snapshot(work, outside)

	trace := filepath.Join(dir, "trace.jsonl")
	settings := map[string]any{
		"lsp": map[string]any{
			"servers": map[string]any{
				"adversarial": map[string]any{
					"command":               []string{self, "serve", "-scenario", sc.Name, "-trace", trace},
					"languages":             map[string]string{".js": "javascript"},
					"initializationTimeout": 8000,
				},
			},
		},
		"autocomplete": map[string]any{"enabled": true, "autoSuggest": true, "debounce": 50, "signatureHelp": true},
	}
	if sc.Settings != nil {
		sc.Settings(settings)
	}
	settingsPath := filepath.Join(dir, "settings.json")
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0o644)

	s1 := filepath.Join(dir, "screen-live.txt")
	s2 := filepath.Join(dir, "screen-recovered.txt")
	debug := filepath.Join(dir, "debug.json")
	ready := `wait-for ADV_READY timeout=10000`
	if sc.NoReady || sc.AfterOpen != nil {
		ready = `wait 1500`
	}
	script := strings.Join([]string{
		`wait-for ADV_FILE timeout=10000`,
		`panel problems`,
		ready,
		`exec "View: Focus Editor"`,
		`key ctrl+g`, `type 2`, `key enter`,
		sc.Actions,
		`wait 500`, `key escape`, `key escape`,
		`exec "View: Focus Editor"`,
		`key ctrl+end`, `type ZQLIVE`, `wait-for ZQLIVE timeout=8000`,
		`screenshot ` + s1, `debug ` + debug,
		`key ctrl+home`, `key down`, `exec "Show Hover"`, `wait-for ADV_HOVER_OK timeout=13000`,
		`screenshot ` + s2,
		`quit`,
	}, "; ")
	_ = os.WriteFile(filepath.Join(dir, "script.txt"), []byte(script), 0o644)

	timeout := sc.Timeout
	if timeout == 0 {
		timeout = 50 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tttBin, "--size", "120x40", "--config", settingsPath, "--exec", script, work, mainJS)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "TTT_CONFIG_DIR="+cfgDir, "ADV_OUTSIDE="+outside, "ADV_WORK="+work)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var stderr, stdout bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stdout
	start := time.Now()
	err := cmd.Run()
	r.Seconds = time.Since(start).Seconds()
	r.TimedOut = ctx.Err() != nil
	if cmd.ProcessState != nil {
		r.ExitCode = cmd.ProcessState.ExitCode()
		if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			r.MaxRSSMiB = ru.Maxrss / 1024
		}
	} else if err != nil {
		r.ExecError = err.Error()
	}
	_ = os.WriteFile(filepath.Join(dir, "stderr.txt"), stderr.Bytes(), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "stdout.txt"), stdout.Bytes(), 0o644)

	errText := stderr.String()
	if crash, err := os.ReadFile(filepath.Join(cfgDir, "crash.log")); err == nil {
		r.Crash = firstLines(string(crash), 4)
	} else if i := indexAny(errText, "panic:", "fatal error:", "ttt crashed", "SIGSEGV"); i >= 0 {
		r.Crash = firstLines(errText[i:], 4)
	} else if cmd.ProcessState != nil {
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() && !r.TimedOut {
			r.Crash = "killed by " + ws.Signal().String()
		}
	}
	if r.Crash == "" && r.ExitCode != 0 && !r.TimedOut {
		r.ExecError = lastLines(errText, 3)
	}

	if b, err := os.ReadFile(s1); err == nil {
		r.Live = bytes.Contains(b, []byte("ZQLIVE"))
		r.Escapes = controlChars(b)
	}
	if b, err := os.ReadFile(s2); err == nil {
		r.Recovered = true
		if e := controlChars(b); e != "" && r.Escapes == "" {
			r.Escapes = e
		}
	}
	r.SideEffects = diffSnapshots(before, snapshot(work, outside), mainJS)
	r.Orphans = killOrphans(trace)

	switch {
	case r.Crash != "":
		r.Verdicts = append(r.Verdicts, "CRASH")
	case r.TimedOut:
		r.Verdicts = append(r.Verdicts, "HANG")
	case !r.Live:
		r.Verdicts = append(r.Verdicts, "UNRESPONSIVE")
	case !r.Recovered:
		r.Verdicts = append(r.Verdicts, "NO-RECOVERY")
	}
	if len(r.SideEffects) > 0 {
		r.Verdicts = append(r.Verdicts, "SIDE-EFFECT")
	}
	if r.Escapes != "" {
		r.Verdicts = append(r.Verdicts, "ESCAPES")
	}
	if r.Orphans > 0 {
		r.Verdicts = append(r.Verdicts, "ORPHAN")
	}
	if r.MaxRSSMiB > 1024 {
		r.Verdicts = append(r.Verdicts, "MEMORY")
	}
	if len(r.Verdicts) == 0 {
		r.Verdicts = []string{"ok"}
	}
	return r
}

func indexAny(s string, subs ...string) int {
	best := -1
	for _, sub := range subs {
		if i := strings.Index(s, sub); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func controlChars(b []byte) string {
	seen := map[rune]bool{}
	for _, r := range string(b) {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x202e {
			seen[r] = true
		}
	}
	if len(seen) == 0 {
		return ""
	}
	var parts []string
	for r := range seen {
		parts = append(parts, fmt.Sprintf("U+%04X", r))
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

type fileState struct {
	size int64
	mod  time.Time
	hash string
}

func snapshot(dirs ...string) map[string]fileState {
	m := map[string]fileState{}
	for _, d := range dirs {
		_ = filepath.Walk(d, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || info.Mode()&os.ModeNamedPipe != 0 {
				return nil
			}
			st := fileState{size: info.Size(), mod: info.ModTime()}
			if info.Size() < 1<<20 {
				b, _ := os.ReadFile(p)
				st.hash = string(b)
			}
			m[p] = st
			return nil
		})
	}
	return m
}

func diffSnapshots(before, after map[string]fileState, mainJS string) []string {
	var out []string
	for p, b := range before {
		a, ok := after[p]
		switch {
		case !ok:
			out = append(out, "deleted "+filepath.Base(filepath.Dir(p))+"/"+filepath.Base(p))
		case a.size != b.size || a.hash != b.hash:
			if p == mainJS {
				continue
			}
			out = append(out, "modified "+filepath.Base(filepath.Dir(p))+"/"+filepath.Base(p))
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "created "+filepath.Base(filepath.Dir(p))+"/"+filepath.Base(p))
		}
	}
	sort.Strings(out)
	if len(out) > 6 {
		out = append(out[:6], fmt.Sprintf("… %d more", len(out)-6))
	}
	return out
}

func killOrphans(trace string) int {
	time.Sleep(300 * time.Millisecond)
	entries, _ := os.ReadDir("/proc")
	n := 0
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if bytes.Contains(b, []byte(trace)) && bytes.Contains(b, []byte("serve")) {
			var pid int
			if _, err := fmt.Sscanf(e.Name(), "%d", &pid); err == nil {
				n++
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	}
	return n
}
