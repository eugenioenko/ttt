---
title: Debugging
description: Launch a program, attach to a running process, and inspect it from the Debug sidebar.
---

TTT uses the Debug Adapter Protocol (DAP) to talk to an external debugger for your language. Press **Ctrl+P** and choose **Show Debug** to open the Debug sidebar.

- **Debug File** runs the active file using the adapter’s `fileLaunch` recipe. This button is enabled when a configured adapter lists the file’s language and supplies a recipe. You can use it without a launch configuration.
- **Run & Debug** or **F5** starts a [workspace target](#launch-a-program). A target tells TTT which program to launch or which [running process to attach to](#attach-to-a-running-program).

## Set up an adapter

Open **View → [Language Tools](/guides/lsp/#language-tools)**, search for your language, and check the **Debugger** row for the adapter you want. TTT adds it to `debug.adapters` in your user settings. If the status reads **Not found**, follow the install link below the list and reopen Language Tools to check again.

The catalog includes Delve, debugpy, CodeLLDB, GDB, lldb-dap, NetCoreDbg, and the PHP debug adapter. The Delve, debugpy, and PHP entries support **Debug File**. Delve runs the package containing the active Go file and switches to test mode for `*_test.go`.

### Try a Python breakpoint

From your project folder, activate your Python environment and run the following commands. If the project has a `.venv` directory, activate that environment because TTT uses its interpreter by default.

```sh
python -m pip install debugpy
ttt .
```

1. Enable **debugpy** in **View → Language Tools**.
2. Save the following as `main.py` in your project.

   ```python
   price = 12
   total = price * 3
   print(total)
   ```

3. Place the cursor on line 2 and run **Toggle Breakpoint** from the command palette (**Ctrl+P**).
4. Run **Show Debug** and choose **Debug File**. Execution pauses before the multiplication. Under **Variables → Locals**, you should see `price = 12`.
5. Press **F10** to execute line 2. Check that `total = 36` appears, then press **F5** to finish.

### Configure an adapter manually

The `debug.adapters` registry starts empty. You can also populate it with a plugin or edit it directly with **Settings: Open settings.json**. For example, if a DAP-enabled build of GDB is on your `PATH`, add the following to your settings.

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

If an adapter supports hover evaluation without advertising it, set `"overrides": {"evaluateForHovers": true}` in its entry. The NetCoreDbg catalog entry already does this. Omit the override to follow the adapter’s advertised capability or set it to `false` to disable runtime value hovers.

## Launch a program

Open a project folder and choose **Configure** in the Debug sidebar to create `.ttt/launch.json`. If the sidebar already shows **Run & Debug**, use **Configure** from the command palette to edit the existing file. TTT reads `.vscode/launch.json` when there is no `.ttt/launch.json`. See the [`launch.json` reference](/reference/launch/) for field names, types, defaults, and [VS Code compatibility](/reference/launch/#vs-code-compatibility).

1. Choose an adapter. TTT lists matches for the active file’s language first, followed by adapters whose `markers` match files in the workspace folder. Both groups are labelled *detected*, and TTT preselects the first match.
2. Select **Launch** and enter the program path. You can also set arguments, the working directory, environment variables (`KEY=value`), the console, and whether to stop on entry. Quote arguments as you would on a shell command line.
3. Review the generated file and save any changes. Choose **Run & Debug** or press **F5**. If you have several targets, pick one from the list.

TTT fills the form from the adapter’s first matching `configurations` entry or its `fileLaunch` recipe. Changing the adapter or request preserves fields you edited. TTT omits empty fields, keeps extra template keys, and includes the adapter’s remaining configurations.

For example, compile a C program with debug symbols to `bin/example` and use this launch file with the GDB adapter above.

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

TTT saves source changes before launching and forwards adapter-specific options after substituting workspace paths. If your target is a compiled binary, rebuild it after editing the source. TTT does not run VS Code build tasks.

## Breakpoints and session controls

Click the left half of the line-number gutter or run **Toggle Breakpoint** at the cursor. TTT remembers breakpoints per workspace. Each adapter receives only the breakpoints for its configured languages. A hollow marker means the adapter has yet to verify the breakpoint or TTT needs you to confirm its location. Check **Breakpoints** for the adapter’s explanation or adjusted location.

| Key | Action |
| --- | --- |
| **F5** | Start a workspace target or continue until the next stop |
| **F10** | Step over the current line |
| **F11** | Step into a call |
| **Shift+F11** | Step out of the current function |
| **Shift+F5** | Stop debugging |

The sidebar also provides **Pause**. The floating toolbar has stepping, continue, and stop controls. Use its menu or the Debug sidebar menu to dock it in any corner or hide it.

The **Output** panel shows messages from the adapter under `debug:<target name>`. A program launched in a terminal can use that terminal for input and output.

### Editing with breakpoints

- Breakpoints and the current execution marker follow unsaved line edits. Saving records the new breakpoint positions. Discarding edits restores the saved positions.
- Deleting a breakpoint line or reloading externally changed content requires confirmation. Toggle a pending marker to confirm its new line. If markers overlap, each toggle confirms one pending marker first or removes one confirmed marker.
- Saving during a session preserves the mapping between edited lines and the running executable until the next run. **Call Stack** and stop notifications still show the adapter’s original line numbers.

## Inspect a paused program

Select a frame in **Call Stack** to inspect its **Variables**. If multiple threads are paused, select the thread you want to inspect first. Expand a value to see its children or right-click it to copy its name or value. If the adapter supports it, hover over a variable in the editor to see its runtime value, even without a language server.

Drag the dividers to resize sidebar sections. Select the **Watch**, **Call Stack**, or **Breakpoints** heading to collapse or expand it.

Use **+** beside **Watch** to add an expression, or right-click a variable and select **Add to Watch**. Watch expressions are saved per workspace and evaluated in the selected frame whenever execution pauses. Expand a result to inspect its children. Right-click a watch to edit or remove it.

For a one-time check, select an expression in the editor and choose **Evaluate Expression** from the context menu or command palette. Press **Enter** to evaluate it in the paused frame. Choose **Add to Watch** to keep it.

For large collections in Variables, Watch, or Evaluate Expression, select **Load more…** to inspect the next page when the adapter reports how many children the value has.

### Disassembly and registers

When the adapter supplies instructions for the paused frame, open **View** on the floating toolbar or **Debugger View** in the sidebar menu. Choose **Disassembly** to see the current instruction or **Source + Disassembly** to compare instructions with the corresponding source. Choose **Source** to return to code.

The **Registers** and **Flags** tabs appear beside **Variables** when the adapter provides the corresponding data.

## Restart a session

Choose **Restart Debugging** from the toolbar menu, sidebar menu, or command palette to run the same target again. TTT uses native restart when the adapter supports it for the active target. For adapters without native restart, TTT launches the program again or detaches and reconnects to the same attach target. For a launched target, editing a source file with breakpoints triggers a fresh launch so TTT can bind the saved lines before execution.

Delve starts a fresh launch for prebuilt binaries (`mode: "exec"`) and programs using remote output. Delve PID attach restarts by detaching and reattaching to the same PID. Restart is unavailable for Delve address attach because a single-client headless server exits when disconnected.

## Attach to a running program

Choose **Attach** when creating a configuration or add a target with `"request": "attach"` to the launch file. Check the [attach fields](/reference/launch/#attach-fields) before starting the session.

- **By process ID** — Use `"${command:pickProcess}"` to choose a process at startup or enter a numeric PID. Your operating system must allow debugging that process. GDB, CodeLLDB, and lldb-dap use `pid`. Delve, debugpy, js-debug, and NetCoreDbg use `processId`.
- **By address** — The form writes the host and port as `host` and `port` for Delve, inside `connect` for debugpy, or as `address` and `port` for js-debug. For gdbserver, replace the form’s `host` and `port` with `target` and set `program` to the local binary with debug symbols.

If you used **Configure** for a PID attach with the **CodeLLDB** or **lldb-dap** entry from Language Tools, rename the generated `processId` key to `pid` in `launch.json`. Keep its value unchanged.

Save the file and press **F5** to attach. Choose **Detach** to leave the program running.

## Debug TTT itself

Install Delve and configure the `go` adapter with the `delve` provider. Open this repository and choose **Run & Debug → Launch ttt**. The checked-in target starts a separate interactive editor in an external terminal, using `.config/ttt-debug` in the workspace for its settings. To run that editor in ttt’s integrated terminal, set `"console": "integratedTerminal"` in the launch configuration.
