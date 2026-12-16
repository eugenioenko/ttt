package dap

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
)

func TestLaunchFormPrefillsFromSourceFile(t *testing.T) {
	root := t.TempDir()
	a := Adapter{Provider: "delve", FileLaunch: map[string]any{"program": "${fileDirname}"}, FileLaunchOverrides: []debugadapter.FileLaunchOverride{{Pattern: "*_test.go", Arguments: map[string]any{"mode": "test"}}}}
	f, err := NewLaunchForm(root, filepath.Join(root, "pkg", "x_test.go"), "go", a, "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "x_test.go" || f.Request != "launch" || f.Program != "${workspaceFolder}/pkg" || f.Args != "" || f.Cwd != "" || f.Env != "" {
		t.Fatalf("form = %+v", f)
	}
	configs, err := f.Configurations()
	want := []map[string]any{{"name": "x_test.go", "type": "go", "request": "launch", "program": "${workspaceFolder}/pkg", "mode": "test"}}
	if err != nil || !reflect.DeepEqual(configs, want) {
		t.Fatalf("configs = %v, %v", configs, err)
	}
}

func TestLaunchFormWithoutRecipeLeavesFieldsBlank(t *testing.T) {
	f, err := NewLaunchForm(t.TempDir(), "", "mydbg", Adapter{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "mydbg" || f.Request != "launch" || f.Program != "" || f.Console != ConsoleDefault || f.StopOnEntry {
		t.Fatalf("form = %+v", f)
	}
	a, err := NewLaunchForm(t.TempDir(), "", "mydbg", Adapter{}, "attach")
	if err != nil || a.ProcessID != PickProcess || a.Host != "" || a.Port != "" {
		t.Fatalf("attach form = %+v, %v", a, err)
	}
}

func TestLaunchFormPrefillsFromTemplate(t *testing.T) {
	a := Adapter{Configurations: []map[string]any{{
		"name": "Run", "request": "launch", "program": "bin/app", "cwd": "${workspaceFolder}",
		"args": []any{"--port", "80", "two words"}, "env": map[string]any{"B": "x y", "A": "1"},
		"console": "integratedTerminal", "stopOnEntry": true,
	}}}
	f, err := NewLaunchForm(t.TempDir(), "", "custom", a, "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Args != `--port 80 "two words"` || f.Env != `A=1 "B=x y"` || f.Console != ConsoleIntegrated || !f.StopOnEntry {
		t.Fatalf("form = %+v", f)
	}
	configs, err := f.Configurations()
	if err != nil || !reflect.DeepEqual(configs[0], map[string]any{
		"name": "Run", "type": "custom", "request": "launch", "program": "bin/app", "cwd": "${workspaceFolder}",
		"args": []any{"--port", "80", "two words"}, "env": map[string]any{"B": "x y", "A": "1"},
		"console": "integratedTerminal", "stopOnEntry": true,
	}) {
		t.Fatalf("unedited form changed the template: %v, %v", configs, err)
	}
}

func TestLaunchFormWritesEditedLaunchFields(t *testing.T) {
	a := Adapter{Configurations: []map[string]any{
		{"name": "Run", "request": "launch", "program": "bin/app", "extra": true, "stopOnEntry": true},
		{"name": "Attach", "request": "attach", "processId": PickProcess},
	}}
	f, err := NewLaunchForm(t.TempDir(), "", "custom", a, "launch")
	if err != nil {
		t.Fatal(err)
	}
	f.Name, f.Program = "  ", ""
	f.Args = `-v "a b" c\ d 'e "f"' ${file}`
	f.Env = `FOO=1 BAR="x y" EMPTY=`
	f.Cwd, f.Console, f.StopOnEntry = "/tmp", ConsoleExternal, false
	configs, err := f.Configurations()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "custom", "type": "custom", "request": "launch", "extra": true, "cwd": "/tmp", "console": "externalTerminal",
		"args": []any{"-v", "a b", "c d", `e "f"`, "${file}"}, "env": map[string]any{"FOO": "1", "BAR": "x y", "EMPTY": ""},
		"stopOnEntry": false,
	}
	if !reflect.DeepEqual(configs[0], want) {
		t.Errorf("config = %v\nwant     %v", configs[0], want)
	}
	if len(configs) != 2 || configs[1]["name"] != "Attach" || configs[1]["type"] != "custom" {
		t.Errorf("other templates = %v", configs[1:])
	}
}

func TestLaunchFormRejectsMalformedText(t *testing.T) {
	f, _ := NewLaunchForm(t.TempDir(), "", "custom", Adapter{}, "launch")
	for _, edit := range []func(*LaunchForm){
		func(f *LaunchForm) { f.Args = `"open` },
		func(f *LaunchForm) { f.Args = `trailing\` },
		func(f *LaunchForm) { f.Env = `NOVALUE` },
		func(f *LaunchForm) { f.Env = `=x` },
		func(f *LaunchForm) { f.Env = `A='x` },
	} {
		g := f
		edit(&g)
		if _, err := g.Configurations(); err == nil {
			t.Errorf("args %q env %q accepted", g.Args, g.Env)
		}
	}
}

func TestLaunchFormAttachUsesProviderFields(t *testing.T) {
	tests := []struct {
		provider string
		want     map[string]any
	}{
		{"delve", map[string]any{"host": "10.0.0.2", "port": 2345}},
		{"", map[string]any{"host": "10.0.0.2", "port": 2345}},
		{"debugpy", map[string]any{"connect": map[string]any{"host": "10.0.0.2", "port": 2345}}},
		{"jsdebug", map[string]any{"address": "10.0.0.2", "port": 2345}},
	}
	for _, tt := range tests {
		f, err := NewLaunchForm(t.TempDir(), "", "x", Adapter{Provider: tt.provider}, "attach")
		if err != nil {
			t.Fatal(err)
		}
		f.Host, f.Port = "10.0.0.2", "2345"
		configs, err := f.Configurations()
		if err != nil {
			t.Fatal(err)
		}
		tt.want["name"], tt.want["type"], tt.want["request"] = "x", "x", "attach"
		if !reflect.DeepEqual(configs[0], tt.want) {
			t.Errorf("%q: config = %v, want %v", tt.provider, configs[0], tt.want)
		}
		round, err := NewLaunchForm(t.TempDir(), "", "x", Adapter{Provider: tt.provider, Configurations: configs}, "attach")
		if err != nil || round.Host != "10.0.0.2" || round.Port != "2345" || round.ProcessID != "" {
			t.Errorf("%q: prefilled from written config = %+v, %v", tt.provider, round, err)
		}
	}
}

func TestLaunchFormAttachKeepsPidKeyAndProcessID(t *testing.T) {
	a := Adapter{Configurations: []map[string]any{{"name": "Attach", "request": "attach", "pid": PickProcess}}}
	f, err := NewLaunchForm(t.TempDir(), "", "gdb", a, "")
	if err != nil || f.Request != "attach" || f.ProcessID != PickProcess {
		t.Fatalf("form = %+v, %v", f, err)
	}
	f.ProcessID = "4242"
	configs, _ := f.Configurations()
	if configs[0]["pid"] != 4242 || configs[0]["processId"] != nil {
		t.Errorf("config = %v", configs[0])
	}
}

func TestLaunchFormSwitchingRequestDropsTemplateKeys(t *testing.T) {
	root := t.TempDir()
	a := Adapter{FileLaunch: map[string]any{"program": "${fileDirname}", "mode": "test"}}
	f, err := NewLaunchForm(root, filepath.Join(root, "x_test.go"), "go", a, "attach")
	if err != nil {
		t.Fatal(err)
	}
	configs, _ := f.Configurations()
	if want := (map[string]any{"name": "go", "type": "go", "request": "attach", "processId": PickProcess}); !reflect.DeepEqual(configs[0], want) {
		t.Errorf("config = %v, want %v", configs[0], want)
	}
}

func TestLaunchFormConsoleOptions(t *testing.T) {
	delve, _ := NewLaunchForm(t.TempDir(), "", "go", Adapter{Provider: "delve"}, "")
	if got := delve.ConsoleOptions(); !reflect.DeepEqual(got, []string{ConsoleDefault, ConsoleInternal, ConsoleIntegrated, ConsoleExternal}) {
		t.Errorf("delve options = %v", got)
	}
	custom, _ := NewLaunchForm(t.TempDir(), "", "x", Adapter{Configurations: []map[string]any{{"console": "nativeConsole"}}}, "")
	if got := custom.ConsoleOptions(); !reflect.DeepEqual(got, []string{ConsoleDefault, ConsoleInternal, ConsoleIntegrated, "nativeConsole"}) {
		t.Errorf("generic options = %v", got)
	}
}

func TestSplitArgsRoundTripsQuotedArgs(t *testing.T) {
	args := []string{"plain", "two words", `quote"d`, `back\slash`, "", "${workspaceFolder}/a b"}
	got, err := splitArgs(formatArgs(toAny(args)))
	if err != nil || !reflect.DeepEqual(got, args) {
		t.Fatalf("round trip = %q, %v", got, err)
	}
}

func TestLaunchFormKeepsUneditedTemplateEnvAndArgs(t *testing.T) {
	a := Adapter{Configurations: []map[string]any{
		{"name": "List", "request": "launch", "env": []any{"MODE=test", "X=a b"}, "args": []any{"--n", json.Number("3")}},
		{"name": "Unset", "request": "launch", "env": map[string]any{"DROP": nil, "KEEP": "1"}},
	}}
	f, err := NewLaunchForm(t.TempDir(), "", "lldb", a, "")
	if err != nil || f.Env != `MODE=test "X=a b"` {
		t.Fatalf("form = %+v, %v", f, err)
	}
	configs, _ := f.Configurations()
	if !reflect.DeepEqual(configs[0]["env"], []any{"MODE=test", "X=a b"}) || !reflect.DeepEqual(configs[0]["args"], []any{"--n", json.Number("3")}) {
		t.Errorf("unedited config = %v", configs[0])
	}
	f.Env = "MODE=prod"
	configs, _ = f.Configurations()
	if !reflect.DeepEqual(configs[0]["env"], []any{"MODE=prod"}) {
		t.Errorf("edited list env = %v", configs[0]["env"])
	}

	a.Configurations = a.Configurations[1:]
	g, _ := NewLaunchForm(t.TempDir(), "", "node", a, "")
	configs, _ = g.Configurations()
	if !reflect.DeepEqual(configs[0]["env"], map[string]any{"DROP": nil, "KEEP": "1"}) {
		t.Errorf("unedited null env = %v", configs[0]["env"])
	}
}

func TestSplitArgsKeepsBackslashesInDoubleQuotes(t *testing.T) {
	got, err := splitArgs(`"C:\tools\app.exe" "a\"b" "x\\y" "\$HOME" 'c:\d' e\ f`)
	want := []string{`C:\tools\app.exe`, `a"b`, `x\y`, `$HOME`, `c:\d`, "e f"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestLaunchFormEditedFieldOverridesMatchingTemplateText(t *testing.T) {
	a := Adapter{Configurations: []map[string]any{{"request": "launch", "env": map[string]any{"DROP": nil}, "args": []any{json.Number("3")}}}}
	f, _ := NewLaunchForm(t.TempDir(), "", "beta", a, "")
	if f.Env != "DROP=" || f.Args != "3" {
		t.Fatalf("form = %+v", f)
	}
	f.EnvEdited, f.ArgsEdited = true, true
	configs, _ := f.Configurations()
	if !reflect.DeepEqual(configs[0]["env"], map[string]any{"DROP": ""}) || !reflect.DeepEqual(configs[0]["args"], []any{"3"}) {
		t.Errorf("config = %v", configs[0])
	}
}

func TestLaunchFormKeepsUneditedPathWhitespace(t *testing.T) {
	a := Adapter{Configurations: []map[string]any{{"request": "launch", "program": "bin/app ", "cwd": "   "}}}
	f, _ := NewLaunchForm(t.TempDir(), "", "x", a, "")
	configs, _ := f.Configurations()
	if configs[0]["program"] != "bin/app " || configs[0]["cwd"] != nil {
		t.Errorf("config = %v", configs[0])
	}
}
