# Debug adapter compatibility

Run on Linux x86-64. Build ttt with `make build`. Each JSON file in `cases/` defines adapter settings, workspace launch arguments, source and binary fixtures, a breakpoint, and the lines and variables expected after stepping. The suite runs the compiled editor with `--exec` and isolated settings. CI installs and runs the same tests directly on its Linux runner.

To install the full suite locally, start with Node.js, Go, Python with venv support, PHP CLI with Xdebug 3.2 or newer, Bash 4 or 5, `cat`, `mkfifo`, `pkill`, and `lsof`. From the repository root:

```bash
export DAP_TOOLS="$HOME/.cache/ttt-dap"
mkdir -p "$DAP_TOOLS/bin"
for script in $(jq -r '.requires[]' tests/dap/cases/*.json | sort -u); do
  bash "tests/dap/$script"
done
export PATH="$DAP_TOOLS/bin:$PATH"
node --test tests/dap/matrix/*.test.mjs
```

To run a single adapter, install the scripts in its case's `requires` list in order and select it by name. For example, with CodeLLDB and GDB installed:

```bash
DAP_CASES='["rust-codelldb"]' node --test tests/dap/matrix/*.test.mjs
```

The shared launch scenario checks saved source, gutter breakpoints, local variables, step over/in/out, output, and normal exit. The external-terminal Delve case uses a stand-in terminal launcher and verifies Stop. Lifecycle cases check that Stop and editor quit terminate a launched service. Attach cases inspect and step the target, detach, and verify its heartbeat advances. An unsupported attach mode carries a displayed skip reason. Xdebug initiates connections to PHP Debug, and NetCoreDbg attaches to a CLR process by PID. The PHP and C++ cases also check successive Xdebug requests and expanded object members, respectively.

Bash uses Bash Debug 0.3.9 and its bundled bashdb. Its cases continue from the mandatory entry stop, inspect script variables through watches, and cover stepping, output, normal exit, Stop, and editor quit. The adapter's Local scope exposes only `$PWD` and `$?`; it does not support attach. `${tools}` in case settings and launch arguments expands to `DAP_TOOLS` in the test harness.

The C, C++, Rust and .NET debug fixtures in `bin/linux-amd64/` have sources and rebuild scripts under `fixtures/`. Rebuilding them is optional. The .NET portable PDB uses `/proc/self/cwd` for stable source paths, so its case starts the editor in the fixture directory. The TypeScript fixtures include JavaScript and source maps. Running the suite uses neither the Rust nor .NET SDK nor the TypeScript compiler.

Attach scenarios enable the existing debug mode. On failure, they print `ttt.log`, launch configuration, child commands and process status, and target/server output directly in the test log before removing temporary files. Successful scenarios stay quiet. This captures debugger output and script actions, but not a final screen snapshot or a raw DAP protocol trace.

CodeLLDB address-attach cases run `gdb-remote` with LLDB's async mode disabled so the connection finishes before CodeLLDB validates the process. CodeLLDB 1.12.3 restores async mode after `processCreateCommands`; leaving the connection asynchronous can report `Process is not valid` before the initial stopped event arrives. The installer includes `lang_support`, which CodeLLDB imports during session initialization.

Each individual adapter test gets at most three attempts: the initial attempt plus two retries. A retry reruns that test's entire body after its `finally` cleanup, creating a fresh temporary fixture and editor. Failed-attempt diagnostics and a successful retry's attempt number remain visible in the test log. Tests that still fail on the third attempt fail CI; passing and skipped tests are not retried. The retry-helper contract tests themselves run without retries.
