# Inline suggestions for ttt

A Lua plugin for [ttt issue #760](https://github.com/eugenioenko/ttt/issues/760#issuecomment-7270839315). It shows a single-line suggestion after a short pause in typing. Press **Tab** to insert it as one undoable edit or **Esc** to dismiss it.

## Try it

1. Run Ollama locally on its default address, `127.0.0.1:11434`.
2. Download the model with `ollama pull qwen2.5-coder:1.5b-base`.
3. From this directory, run `ttt --plugin ./init.lua path/to/file` with a recent ttt build and type in the file. To install for regular use, copy the `inline-suggestions` directory into the `plugins` folder in your ttt configuration directory, restart ttt, and approve its permissions.

The plugin sends up to 2 KiB of text before the cursor and 1 KiB after it to the local Ollama endpoint. It uses one request at a time, leaves the buffer alone until acceptance, and discards replies made stale by edits, cursor movement, dismissal, or tab changes.

When ttt's autocomplete popup and ghost text appear together, **Tab** accepts the ghost text first. Press **Esc**, then **Tab**, to use the popup. The current plugin API dispatches plugin key handlers before autocomplete and does not expose popup visibility.

## Test

Run `python3 test_plugin.py /path/to/ttt`. The tests start a temporary loopback server that returns canned completions. They exercise ghost rendering, Unicode insertion, undo, dismissal, late replies and Tab precedence in a real ttt process.
