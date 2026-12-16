package delve

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/dap"
)

type Provider struct{ dap.Adapter }

func (Provider) Arguments(t dap.Target) (map[string]any, error) {
	if t.Request == "attach" {
		if raw, ok := t.Arguments["processId"]; ok {
			if t.Arguments["host"] != nil || t.Arguments["port"] != nil {
				return nil, fmt.Errorf("%s: specify either processId or a remote address", t.Name)
			}
			pid, err := dap.ProcessID(raw)
			if err != nil {
				return nil, err
			}
			args, err := t.Fields(map[string]any{"mode": "local"})
			if err != nil {
				return nil, err
			}
			if args["mode"] != "local" {
				return nil, fmt.Errorf("%s: PID attach requires local mode", t.Name)
			}
			args["processId"] = pid
			return args, nil
		}
		if _, err := dap.Endpoint(t, t.Arguments); err != nil {
			return nil, err
		}
		args, err := t.Fields(map[string]any{"mode": "remote"})
		if err != nil {
			return nil, err
		}
		if args["mode"] != "remote" {
			return nil, fmt.Errorf("%s: address attach requires remote mode", t.Name)
		}
		delete(args, "host")
		delete(args, "port")
		return args, nil
	}
	if t.Request != "launch" {
		return nil, fmt.Errorf("%s: unsupported %s %s configuration", t.Name, t.Type, t.Request)
	}
	out, err := t.Fields(map[string]any{"mode": "debug", "outputMode": "remote"})
	if err != nil {
		return nil, err
	}
	switch out["console"] {
	case nil, "internalConsole":
	case "integratedTerminal", "externalTerminal":
		out["outputMode"] = "local"
	default:
		return nil, fmt.Errorf("%s: unsupported Go console %v", t.Name, out["console"])
	}
	delete(out, "console")
	program, _ := out["program"].(string)
	if program == "" {
		return nil, fmt.Errorf("%s: missing program", t.Name)
	}
	if _, explicit := out["cwd"]; !explicit && out["mode"] != "test" {
		out["cwd"] = t.Folder
	}
	for _, key := range []string{"program", "cwd"} {
		if _, set := out[key]; !set {
			continue
		}
		path, ok := out[key].(string)
		if !ok {
			return nil, fmt.Errorf("%s: invalid %s", t.Name, key)
		}
		if !filepath.IsAbs(path) {
			out[key] = filepath.Join(t.Folder, path)
		}
	}
	return out, nil
}

func (p Provider) Open(ctx context.Context, t dap.Target, args map[string]any, onEvent func(dap.Event), options dap.SessionOptions) (*dap.Session, error) {
	// Delve acknowledges restart before reporting that attached processes, prebuilt binaries, or remote output cannot restart in place.
	if t.Request == "attach" || args["mode"] == "exec" || args["outputMode"] == "remote" {
		options.RestartPolicy = dap.RestartReconnect
	}
	if t.Request == "attach" && args["processId"] == nil {
		addr, err := dap.Endpoint(t, t.Arguments)
		if err != nil {
			return nil, err
		}
		// DAP does not identify whether this headless server accepts another client after disconnect.
		options.RestartPolicy = dap.RestartUnavailable
		options.ResumeBeforeDetach = true
		return dap.Connect(ctx, addr, onEvent, options)
	}
	dir, err := os.MkdirTemp("", "ttt-delve-")
	if err != nil {
		return nil, err
	}
	if t.Request == "launch" && args["output"] == nil && (args["mode"] == "debug" || args["mode"] == "test") {
		args["output"] = filepath.Join(dir, "debuggee")
	}
	var session *dap.Session
	socket := filepath.Join(dir, "adapter.sock")
	switch {
	case t.Request == "launch" && t.Arguments["console"] == "integratedTerminal":
		session, err = p.openIntegrated(ctx, t, socket, onEvent, options)
	case t.Request == "launch" && t.Arguments["console"] == "externalTerminal":
		session, err = dap.ReverseProcess(ctx, socket, t.Folder, func(address string) (*exec.Cmd, bool, error) {
			cmd, err := p.reverseCommand(t.Folder, address)
			if err != nil {
				return nil, false, err
			}
			return externalCommand(cmd, dir, p.Env)
		}, onEvent, options)
	default:
		session, err = p.Adapter.Open(ctx, t, args, onEvent, options)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	session.OnCleanup(func() { _ = os.RemoveAll(dir) })
	return session, nil
}

func (p Provider) reverseCommand(folder, address string) (*exec.Cmd, error) {
	cmd, err := p.Process(folder)
	if err != nil {
		return nil, err
	}
	args := cmd.Args[:1]
	for i := 1; i < len(cmd.Args); i++ {
		arg := cmd.Args[i]
		switch {
		case strings.HasPrefix(arg, "--listen="):
			continue
		case arg == "--listen":
			i++
			continue
		}
		args = append(args, arg)
	}
	cmd.Args = append(args, "--client-addr", address)
	return cmd, cmd.Err
}

func (p Provider) openIntegrated(ctx context.Context, t dap.Target, socket string, onEvent func(dap.Event), options dap.SessionOptions) (*dap.Session, error) {
	if options.RunInTerminal == nil {
		return nil, fmt.Errorf("integrated terminal unavailable")
	}
	cmd, err := p.reverseCommand(t.Folder, "unix:"+socket)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	defer func() { _ = listener.Close() }()
	env := make(map[string]*string, len(p.Env))
	for _, entry := range cmd.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if _, configured := p.Env[key]; configured {
			env[key] = &value
		}
	}
	req := dap.TerminalRequest{Kind: "integrated", Title: t.Name, Cwd: cmd.Dir, Args: append([]string{cmd.Path}, cmd.Args[1:]...), Env: env}
	if _, err := options.RunInTerminal(ctx, req); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	conn, err := listener.Accept()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return dap.SocketSession(conn, func() {}, onEvent, options), nil
}
