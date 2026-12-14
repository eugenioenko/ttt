---
title: Debugging
description: Launch a program, attach to a running process, and inspect it from the Debug sidebar.
---

Open **Show Debug** from the command palette. The Debug sidebar is available before you start a session. TTT communicates with external debuggers using the Debug Adapter Protocol (DAP).

## Set up an adapter

Install the debugger executable for your language and add its command to `debug.adapters` in your user settings. This registry starts empty. Adapter configuration plugins can supply these settings. For example, with GDB built with DAP support on your PATH, add:

```json
{
  "debug": {
    "adapters": {
      "gdb": {
        "command": ["gdb", "-q", "-nx", "-i", "dap"],
        "languages": ["c", "cpp"]
      }
    }
  }
}
```

The adapter name (here, `gdb`) is the `type` used in launch configurations. The compatibility suite also exercises Bash Debug with Bash, CodeLLDB with C, C++ and Rust, LLVM lldb-dap with C, Delve with Go, js-debug with JavaScript and source-mapped TypeScript, debugpy with Python, NetCoreDbg with C#, and PHP Debug with Xdebug. Adapter-specific hooks and transport options are described in the [settings reference](/reference/settings/#debug-adapters).

For adapters that accept hover evaluation but do not advertise it, such as NetCoreDbg, add `"overrides": {"evaluateForHovers": true}` to the adapter entry. Runtime value hovers use the debugger and do not require an LSP server. Omit the override to follow the adapter's advertised capability, or set it to `false` to disable runtime value hovers.

[Language Tools](/guides/lsp/#language-tools) can also add the common adapters (Delve, CodeLLDB, GDB, LLDB, debugpy, netcoredbg and the PHP debug adapter) and tell you whether each one is installed.

## Launch a program

Choose **Configure** in the sidebar to create and open `.ttt/launch.json`. A dialog asks for the adapter and the first configuration's fields. Adapters whose `languages` include the active file's language come first, then adapters whose `markers` match a file in the workspace folder; both are labelled *detected*, and the first is preselected.

The fields are prefilled from the adapter's first `configurations` entry for the chosen request, or for a launch from the active file's `fileLaunch` recipe; an attach defaults to picking a process. Changing the adapter or request refills only the fields you have not edited. Launch shows program, arguments (quoted like a shell command line), working directory, environment (`KEY=value` pairs), console and stop on entry; attach shows process ID, host and port, written as `connect` for debugpy and `address` for js-debug. Empty fields are left out, keys the form does not show are kept from the template, and the adapter's other `configurations` follow the new entry. For a C program built with debug symbols as `bin/example`, use:

```json
{
  "version": "0.2.0",
  "configurations": [
    {
      "name": "Debug example",
      "type": "gdb",
      "request": "launch",
      "program": "${workspaceFolder}/bin/example"
    }
  ]
}
```

Choose **Run & Debug** to run a workspace target. If several are configured, TTT opens a target picker. TTT reads `.vscode/launch.json` when the workspace has no `.ttt/launch.json`. Adapter-specific options in launch and attach configurations are forwarded after workspace path substitution. Build compiled targets first. TTT saves source changes before launching and does not run VS Code build tasks.

**Debug File** uses the adapter’s `fileLaunch` recipe for the active file. It works independently of the selected workspace target and is enabled when the adapter declares the file’s language and supplies a recipe.

## Breakpoints and session controls

Click the left half of the line-number gutter to toggle a breakpoint, or use **Toggle Breakpoint** from the command palette. Breakpoints apply to the adapter’s configured languages. TTT remembers breakpoint lines per workspace. A hollow marker indicates that a breakpoint needs confirmation or the adapter has yet to verify it. The Breakpoints section shows any location or explanation returned by the adapter. When the program stops, the execution marker shows the current line. Breakpoint and execution markers follow unsaved line edits. Saving updates the remembered breakpoint positions; discarding local edits restores their saved positions. Reloading externally changed content requires breakpoint confirmation and keeps markers within the file. Saving during a debug session preserves the execution marker and frame-navigation mapping to the running executable until the next run. Deleting a breakpoint line leaves it needing confirmation. When markers overlap, each toggle confirms one pending marker first, or removes one confirmed marker; the other markers keep their saved positions. Call Stack and stop notifications keep the adapter’s original line number.

Use **F5** to start debugging or continue a paused session and **Shift+F5** to stop. Select a frame in **Call Stack** to inspect its **Variables**. Expand a value to see its children, or right-click it to copy its name or value. Drag the dividers to resize the sidebar sections. Select the Watch, Call Stack, or Breakpoints heading to collapse or expand it. Use **F10** to step over, **F11** to step in, and **Shift+F11** to step out. The sidebar also provides pause, continue, and stop controls.

Use **+** beside **Watch** to add an expression, or right-click a variable and select **Add to Watch**. Watch expressions are saved per workspace and evaluated in the selected frame whenever execution pauses. Expand a result to inspect its children. Right-click a watch to edit or remove it.

For a one-time check, select an expression in the editor and choose **Evaluate Expression** from the context menu or command palette. Press **Enter** to evaluate it in the paused frame. Choose **Add to Watch** to keep it.

For large collections in Variables, Watch, or Evaluate Expression, select **Load more…** to inspect the next page when the adapter reports how many children the value has.

While debugging, the floating toolbar provides stepping, continue, and stop controls. Use its menu or the Debug sidebar menu to dock it in any corner or hide it. When multiple threads are paused, select a thread in Call Stack to inspect it.

Choose **Restart Debugging** from the toolbar menu, sidebar menu, or command palette to run the same target again. TTT uses native restart when the adapter supports it for the active target. For adapters without native restart, TTT launches the program again or detaches and reconnects to the same attach target. For a launched target, editing a source file with breakpoints triggers a fresh launch so TTT can bind the saved lines before execution.

Delve starts a fresh launch for prebuilt binaries (`mode: "exec"`) and programs using remote output. Delve PID attach restarts by detaching and reattaching to the same PID. Restart is unavailable for Delve address attach because a single-client headless server exits when disconnected.

The Output panel shows output sent by the adapter under `debug:<target name>`. A program launched in a terminal can use that terminal for input and output.

## Attach to a running program

Add a target with `"request": "attach"`. GDB accepts `"pid": "${command:pickProcess}"` to show the process picker or a numeric PID to select a known process. Other adapters use `processId`. Address attach uses adapter-specific fields, such as debugpy’s `connect` object. A PID attach requires the operating system to permit debugging that process. Choose **Detach** to leave an attached program running.

## Debug TTT itself

Install Delve and configure the `go` adapter with the `delve` provider. Open this repository and choose **Run & Debug → Launch ttt**. The checked-in target starts a separate interactive editor in an external terminal, using `.config/ttt-debug` in the workspace for its settings. To run that editor in ttt’s integrated terminal, set `"console": "integratedTerminal"` in the launch configuration.
