package dap

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/internal/i18n"
)

const PickProcess = "${command:pickProcess}"

const (
	ConsoleDefault    = ""
	ConsoleInternal   = "internalConsole"
	ConsoleIntegrated = "integratedTerminal"
	ConsoleExternal   = "externalTerminal"
)

// LaunchForm holds the editable fields of one new launch configuration. The
// string fields hold what the user sees; Configurations converts them back to
// launch.json values. Keys the form does not show are kept from the template
// the defaults came from, as long as the request still matches it.
type LaunchForm struct {
	Name, Request             string
	Program, Args, Cwd, Env   string
	Console                   string
	StopOnEntry               bool
	ArgsEdited, EnvEdited     bool
	ProcessID, Host, Port     string
	adapter, provider, pidKey string
	base                      map[string]any
	others                    []map[string]any
	hadStopOnEntry            bool
	argsText, envText         string
}

// NewLaunchForm prefills the form for adapter. An empty request picks the
// request of the adapter's first configuration template, else launch.
func NewLaunchForm(folder, source, adapter string, settings Adapter, request string) (LaunchForm, error) {
	templates := make([]map[string]any, len(settings.Configurations))
	for i, template := range settings.Configurations {
		templates[i] = normalizeTemplate(template, adapter)
	}
	if request == "" {
		request = "launch"
		if len(templates) > 0 {
			request = templates[0]["request"].(string)
		}
	}
	f := LaunchForm{Request: request, adapter: adapter, provider: settings.Provider, pidKey: "processId"}
	if f.provider == "" {
		f.provider = "generic"
	}
	index := slices.IndexFunc(templates, func(t map[string]any) bool { return t["request"] == request })
	switch {
	case index >= 0:
		f.base = templates[index]
		f.others = slices.Delete(slices.Clone(templates), index, index+1)
	case request == "launch":
		base, err := sourceLaunch(folder, source, adapter, settings)
		if err != nil {
			return LaunchForm{}, err
		}
		f.base = base
		f.others = templates
	default:
		f.base = map[string]any{"processId": PickProcess}
		f.others = templates
	}
	f.Name, _ = f.base["name"].(string)
	if f.Name == "" {
		f.Name = adapter
	}
	if request == "launch" {
		f.Program = formatScalar(f.base["program"])
		f.Args = formatArgs(f.base["args"])
		f.argsText = f.Args
		f.Cwd = formatScalar(f.base["cwd"])
		f.Env = formatEnv(f.base["env"])
		f.envText = f.Env
		f.Console = formatScalar(f.base["console"])
		f.StopOnEntry, f.hadStopOnEntry = f.base["stopOnEntry"].(bool)
		return f, nil
	}
	if _, ok := f.base["processId"]; !ok {
		if _, ok := f.base["pid"]; ok {
			f.pidKey = "pid"
		}
	}
	f.ProcessID = formatScalar(f.base[f.pidKey])
	host, port := f.endpoint()
	f.Host, f.Port = formatScalar(host), formatScalar(port)
	return f, nil
}

func normalizeTemplate(template map[string]any, adapter string) map[string]any {
	config := make(map[string]any, len(template)+3)
	maps.Copy(config, template)
	config["type"] = adapter
	if name, _ := config["name"].(string); name == "" {
		config["name"] = adapter
	}
	if request, _ := config["request"].(string); request == "" {
		config["request"] = "launch"
	}
	return config
}

func sourceLaunch(folder, source, adapter string, settings Adapter) (map[string]any, error) {
	program, err := filepath.Rel(folder, source)
	if source == "" || adapter == "" || err != nil || !filepath.IsLocal(program) {
		return map[string]any{}, nil
	}
	config := map[string]any{"program": filepath.ToSlash(program)}
	if t, ok := settings.FileTarget("${workspaceFolder}", "${workspaceFolder}/"+filepath.ToSlash(program), adapter); ok {
		expanded, err := t.Expand(t.Arguments)
		if err != nil {
			return nil, err
		}
		config = expanded.(map[string]any)
	}
	config["name"] = filepath.Base(source)
	return config, nil
}

func (f LaunchForm) endpoint() (host, port any) {
	switch f.provider {
	case "debugpy":
		connect, _ := f.base["connect"].(map[string]any)
		return connect["host"], connect["port"]
	case "jsdebug":
		return f.base["address"], f.base["port"]
	}
	return f.base["host"], f.base["port"]
}

// ConsoleOptions lists the console values the adapter's provider accepts,
// starting with ConsoleDefault, which leaves the field out.
func (f LaunchForm) ConsoleOptions() []string {
	options := []string{ConsoleDefault, ConsoleInternal, ConsoleIntegrated}
	if f.provider == "delve" {
		options = append(options, ConsoleExternal)
	}
	if !slices.Contains(options, f.Console) {
		options = append(options, f.Console)
	}
	return options
}

// Configurations returns the configuration built from the form followed by
// the adapter's other templates.
func (f LaunchForm) Configurations() ([]map[string]any, error) {
	config := map[string]any{}
	if f.base["request"] == nil || f.base["request"] == f.Request {
		maps.Copy(config, f.base)
	}
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = f.adapter
	}
	config["name"], config["type"], config["request"] = name, f.adapter, f.Request
	var err error
	if f.Request == "launch" {
		err = f.applyLaunch(config)
	} else {
		err = f.applyAttach(config)
	}
	if err != nil {
		return nil, err
	}
	return append([]map[string]any{config}, f.others...), nil
}

func (f LaunchForm) applyLaunch(config map[string]any) error {
	setString(config, "program", f.Program)
	setString(config, "cwd", f.Cwd)
	setString(config, "console", f.Console)
	if f.ArgsEdited || f.Args != f.argsText {
		args, err := splitArgs(f.Args)
		if err != nil {
			return errors.New(i18n.Text("debug.invalidArguments"))
		}
		if len(args) == 0 {
			delete(config, "args")
		} else {
			config["args"] = toAny(args)
		}
	}
	// An unedited environment keeps the template's value, which the text
	// form cannot always represent: js-debug reads null as "unset".
	if f.EnvEdited || f.Env != f.envText {
		entries, err := parseEnv(f.Env)
		if err != nil {
			return err
		}
		_, asList := f.base["env"].([]any)
		switch {
		case len(entries) == 0:
			delete(config, "env")
		case asList:
			config["env"] = toAny(entries)
		default:
			env := make(map[string]any, len(entries))
			for _, entry := range entries {
				key, value, _ := strings.Cut(entry, "=")
				env[key] = value
			}
			config["env"] = env
		}
	}
	if f.StopOnEntry || f.hadStopOnEntry {
		config["stopOnEntry"] = f.StopOnEntry
	} else {
		delete(config, "stopOnEntry")
	}
	return nil
}

func (f LaunchForm) applyAttach(config map[string]any) error {
	host, port := strings.TrimSpace(f.Host), strings.TrimSpace(f.Port)
	pid := strings.TrimSpace(f.ProcessID)
	if pid == PickProcess && (host != "" || port != "") {
		pid = ""
	}
	delete(config, "processId")
	delete(config, "pid")
	if pid != "" {
		config[f.pidKey] = scalar(pid)
	}
	switch f.provider {
	case "debugpy":
		delete(config, "connect")
		if host != "" || port != "" {
			connect := map[string]any{}
			setString(connect, "host", host)
			if port != "" {
				connect["port"] = scalar(port)
			}
			config["connect"] = connect
		}
	case "jsdebug":
		setString(config, "address", host)
		setScalar(config, "port", port)
	default:
		setString(config, "host", host)
		setScalar(config, "port", port)
	}
	return nil
}

func setString(config map[string]any, key, value string) {
	if value = strings.TrimSpace(value); value == "" {
		delete(config, key)
	} else {
		config[key] = value
	}
}

func setScalar(config map[string]any, key, value string) {
	if value == "" {
		delete(config, key)
	} else {
		config[key] = scalar(value)
	}
}

func scalar(value string) any {
	if n, err := strconv.Atoi(value); err == nil {
		return n
	}
	return value
}

func formatScalar(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func formatArgs(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		parts := make([]string, len(v))
		for i, arg := range v {
			parts[i] = quoteArg(formatScalar(arg))
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func formatEnv(value any) string {
	if list, ok := value.([]any); ok {
		return formatArgs(list)
	}
	env, _ := value.(map[string]any)
	parts := make([]string, 0, len(env))
	for _, key := range slices.Sorted(maps.Keys(env)) {
		parts = append(parts, quoteArg(key+"="+formatScalar(env[key])))
	}
	return strings.Join(parts, " ")
}

func parseEnv(text string) ([]string, error) {
	entries, err := splitArgs(text)
	if err != nil {
		return nil, errors.New(i18n.Text("debug.invalidEnvironment"))
	}
	for _, entry := range entries {
		if key, _, ok := strings.Cut(entry, "="); !ok || key == "" {
			return nil, errors.New(i18n.Format("debug.invalidEnvironmentEntry", i18n.Args{"entry": entry}))
		}
	}
	return entries, nil
}

func toAny(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func quoteArg(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\n\"'\\") {
		return arg
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(arg) + `"`
}

// splitArgs splits text into words the way a POSIX shell would for quoting
// and backslash escapes, without expanding variables, so ${file} and other
// launch.json placeholders pass through untouched.
func splitArgs(text string) ([]string, error) {
	var args []string
	var word strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for _, r := range text {
		switch {
		case escaped:
			if quote == '"' && !strings.ContainsRune("$`\"\\\n", r) {
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, inWord = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				args = append(args, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unterminated quote")
	}
	if inWord {
		args = append(args, word.String())
	}
	return args, nil
}
