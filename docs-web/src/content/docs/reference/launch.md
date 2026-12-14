---
title: Debugging with launch.json
description: Write a workspace debug target, look up launch and attach fields, and check which VS Code options TTT supports.
sidebar:
  order: 4
---

A `launch.json` file tells TTT what to run when you press **F5**. Configure the debugger itself once in [Language Tools](/guides/debugging/#set-up-an-adapter) or [`debug.adapters`](/reference/settings/#debug-adapters). Then save the targets for each project in `.ttt/launch.json` at the root of its workspace folder.

## Create a working target

With **debugpy** enabled in Language Tools and [`main.py` from the walkthrough](/guides/debugging/#try-a-python-breakpoint) in your project root, save this complete file as `.ttt/launch.json`.

```json
{
  "version": "0.2.0",
  "configurations": [
    {
      "name": "Run main.py",
      "type": "debugpy",
      "request": "launch",
      "program": "${workspaceFolder}/main.py"
    }
  ]
}
```

Set a breakpoint on line 2 of `main.py` and press **F5**. This target always starts `main.py`, even if another tab is active. To run a different script, change `program` or add a second object to `configurations` with its own `name` and `program`.

TTT reads each workspace folder’s targets. With several targets, **F5** opens a picker showing their names and folders. You can also [generate the file with **Configure**](/guides/debugging/#launch-a-program).

## File structure

TTT accepts JSON with comments and trailing commas.

| Top-level field | Type | Meaning |
| --- | --- | --- |
| `configurations` | Array of objects, required | Each object defines one target. An empty array defines no targets. |
| `version` | String, optional | TTT writes `"0.2.0"` for compatibility and ignores the value when reading. |

Every target needs three nonempty strings.

| Field | What to enter |
| --- | --- |
| `name` | A label for the target picker and the `debug:<name>` channel in **Output**. |
| `type` | The exact key in `debug.adapters`. For example, Language Tools uses `go` for Delve, `debugpy` for Python, `lldb` for CodeLLDB, and `coreclr` for NetCoreDbg. |
| `request` | `"launch"` to start a program or `"attach"` to connect to one already running. |

## Launch fields

These fields describe the program being debugged. The adapter determines which ones it accepts. The [provider tables](#provider-specific-fields) below give TTT’s defaults and restrictions.

| Field | JSON type | What it does |
| --- | --- | --- |
| `program` | String | Selects the executable, script, or package to run. Use `${workspaceFolder}/bin/example` for a binary relative to the project root. |
| `args` | Array of strings | Passes arguments to the program. Each element is one argument, so `["--input", "two words.txt"]` passes two arguments. |
| `cwd` | String | Sets the program’s working directory, which affects how it opens relative paths. |
| `env` | Object or array of strings | Sets environment variables for the program. Most adapters take an object such as `{"LOG_LEVEL": "debug"}`. The form preserves a template’s array format, such as `["LOG_LEVEL=debug"]`. |
| `console` | String | Selects where the program runs. Use `"internalConsole"` for debugger output or `"integratedTerminal"` for an interactive terminal when supported. Delve also supports `"externalTerminal"`. |
| `stopOnEntry` | Boolean | Set to `true` to ask the adapter to pause at entry before reaching a breakpoint. |

## Attach fields

Choose a process ID or an endpoint that your adapter supports. For example, with the Language Tools GDB adapter enabled, add this object to the `configurations` array to select a process each time you start the target.

```json
{
  "name": "Pick a process",
  "type": "gdb",
  "request": "attach",
  "pid": "${command:pickProcess}"
}
```

| Field | JSON type | What it does |
| --- | --- | --- |
| `pid` or `processId` | Integer or string | Identifies a running process. Use `pid` for GDB, CodeLLDB, and lldb-dap. Use `processId` for Delve, debugpy, js-debug, and NetCoreDbg. TTT replaces the exact string `"${command:pickProcess}"` in either field with the selected PID. |
| `host`, `port` | String, integer | Connects to a headless Delve server. Delve defaults to `127.0.0.1` and requires a port. |
| `connect` | Object | Connects to a listening debugpy server. Use `"connect": {"host": "127.0.0.1", "port": 5678}`. Only `host` and `port` are accepted. The host defaults to `127.0.0.1` and the port is required. |
| `address`, `port` | String, integer | Selects the Node inspector endpoint for js-debug. |
| `target` | String | For GDB, use a gdbserver address such as `"127.0.0.1:2345"` with `program` pointing to the local binary with debug symbols. |

Check the generated key when using **Configure**. If the adapter has no attach template, the form writes `processId`. Rename it to `pid` for adapters that expect that key.

The Delve, debugpy, and js-debug providers accept positive integer PIDs and ports as numbers or decimal strings. Ports must be in the range 1–65535 for these providers. An adapter’s own [transport address](/reference/settings/#debug-adapters) belongs in user settings.

## Provider-specific fields

Check the `provider` in your adapter’s settings. It determines which defaults and validation rules TTT applies. The target’s `type` still names the adapter entry.

### Generic adapters

With `provider` omitted or set to `generic`, TTT passes the configuration to the adapter after [variable substitution](#vs-code-compatibility). GDB, CodeLLDB, lldb-dap, NetCoreDbg, and PHP Debug use this path in Language Tools. Their additional fields and defaults depend on the adapter. The following examples use adapter-specific options.

| Adapter | Fields | Purpose |
| --- | --- | --- |
| PHP Debug | `hostname` (string), `port` (integer) | Listen for Xdebug connections. The catalog’s workspace target uses `127.0.0.1` and port `9003`. |
| lldb-dap | `sourcePath` (string) | Point the debugger at the source directory. The catalog uses `${workspaceFolder}`. |
| lldb-dap | `gdb-remote-host` (string), `gdb-remote-port` (integer) | Connect to a remote debugging server on attach. |
| CodeLLDB | `targetCreateCommands`, `processCreateCommands` (arrays of strings) | Run LLDB commands to create the target and start or attach to the process. |

### Go with Delve

Use `"type": "go"` for the Language Tools entry (`provider` set to `delve`).

| Field | What TTT does |
| --- | --- |
| `program` | Required for launch. Use a Go package directory such as `"${workspaceFolder}/cmd/server"`, a Go file, or a prebuilt binary for `exec`. |
| `mode` (string) | For launch, defaults to `"debug"` to build and run. Use `"test"` for Go tests or `"exec"` for a prebuilt binary. For attach, TTT selects and requires `"local"` with `processId` or `"remote"` with `host` and `port`. Omit `mode` to use these defaults. |
| `cwd` | Defaults to the workspace folder for launch except in test mode, where Delve chooses. Relative `program` and `cwd` paths resolve against the workspace folder. |
| `output` (string) | Path for the binary Delve builds. TTT supplies a temporary path in `debug` and `test` modes if omitted. |
| `console`, `outputMode` (strings) | With `console` omitted or set to `"internalConsole"`, `outputMode` defaults to `"remote"` for output through the adapter. Selecting `"integratedTerminal"` or `"externalTerminal"` forces `"local"` for terminal I/O. |

For attach, choose either `processId` or a server endpoint. For example, set `"host": "127.0.0.1", "port": 2345` to connect to a headless Delve server.

### Python with debugpy

Use `"type": "debugpy"` for the Language Tools entry (`provider` set to `debugpy`).

| Field | What TTT does |
| --- | --- |
| `program` or `module` (string) | Launch requires exactly one. Use `program` for a script path or `module` for an importable name such as `"package.main"`, as in `python -m package.main`. |
| `python` (string) | Interpreter for launch or PID attach. TTT prefers the workspace’s `.venv` interpreter, then `python3` (`python` on Windows). Supply an executable name or path to override it. |
| `cwd` | Defaults to the workspace folder on launch. TTT resolves relative `program`, `cwd`, and interpreter paths against this folder. |
| `console` | Defaults to `"internalConsole"`. Use `"integratedTerminal"` for interactive input. |
| `redirectOutput` (boolean) | Sends program output to the debugger. Defaults to `true` with the internal console and `false` with the integrated terminal. |
| `subProcess` (boolean) | Enables debugging Python child processes. Defaults to `false` on launch. |

For attach, supply either `processId` or `connect`. When you use `connect`, TTT connects directly to the listening server.

### JavaScript and TypeScript with js-debug

Use the key of an adapter configured with `"provider": "jsdebug"`. TTT sends `pwa-node` as the debugger type. It resolves relative `program` and `cwd` paths against the workspace folder.

| Field | What TTT does |
| --- | --- |
| `program`, `args`, `env` | Launch only. The Node entry point in `program` is required. |
| `runtimeExecutable` (string), `runtimeArgs` (array of strings) | Launch only. Select the runtime executable and pass flags to it. Use `args` for the program’s own arguments. |
| `console`, `outputCapture` (strings) | Launch only. The console defaults to `"internalConsole"` and also accepts `"integratedTerminal"`. Output capture defaults to `"std"` for stdout and stderr. |
| `cwd`, `rootPath`, `__workspaceFolder` (strings) | Default to the workspace folder. They specify the working directory, project root, and workspace path supplied to js-debug. |
| `sourceMaps` (boolean), `outFiles` (array of strings) | Source maps default to `true`. Use `outFiles` to tell js-debug where to find generated JavaScript, for example `["${workspaceFolder}/dist/**/*.js"]`. |
| `autoAttachChildProcesses` (boolean) | Controls automatic debugging of child processes. Defaults to `false`. |
| `address`, `port`, `processId` | Attach only. For a PID, start Node with an active local inspector. TTT looks on `127.0.0.1:9229` by default, verifies the PID owns the listener, and supplies its `websocketAddress` to js-debug. Only loopback addresses or `localhost` are accepted with a PID. |
| `localRoot`, `remoteRoot` (strings) | Attach only. Map the local source directory to the corresponding directory on the remote machine. |
| `debugServer` (integer) | Connect to an already running **debug adapter** on this local port for launch or attach. Use `port` for the Node inspector. |

## VS Code compatibility

TTT reads `.vscode/launch.json` only if the same folder has no `.ttt/launch.json`. An empty target list or a syntax error in the TTT file prevents fallback. TTT reads individual configurations and supports a subset of VS Code’s features.

| Feature | Behavior in TTT |
| --- | --- |
| `${workspaceFolder}` | Expands inside string values, including values nested in arrays and objects, to the folder containing `.ttt` or `.vscode`. |
| `${command:pickProcess}` | Opens the process picker for `pid` or `processId` on attach. |
| `${file}`, `${fileDirname}` | TTT expands these in **Debug File** recipes only. Use a workspace-relative path with `${workspaceFolder}` in a saved target. |
| `${input:…}`, `preLaunchTask` | TTT rejects targets that use either. Build the program separately before pressing **F5**. |
| Other placeholders | TTT leaves them unchanged, including `${env:…}` and other `${command:…}` values. |
| `compounds`, `inputs` | TTT ignores these top-level fields. Start one target at a time. |
| `presentation`, `postDebugTask` | TTT does not apply VS Code’s picker layout or run tasks when debugging ends. |

TTT forwards additional adapter options after applying the provider rules above. Check your adapter’s documentation for the supported values of any extra fields.
