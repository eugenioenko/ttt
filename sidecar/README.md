# ttt-sidecar

Loopback workbench sidecar for `eugenioenko/ttt`. Stdlib only. Written in the
conventions of `BleakNarratives/Whorl` (not a compiler, not a new language).

## Modules

| Module | Job |
|---|---|
| `ttt_sidecar/scanner.py` | Bounded, symlink-free walk. Emits JSONL records with `markers`, `branch_count`, `file_count`. |
| `ttt_sidecar/receipts.py` | RECOVERY_ZONE gate. Stage unified diff, SHA-256 pre/post snapshots, fail closed, atomic replace, append-only receipt JSONL. |
| `ttt_sidecar/relay.py` | Loopback relay on `127.0.0.1:8765`. Ordered fallback: Ollama, llama.cpp, OpenRouter `:free`, optional secondary free API. Logs requested vs served model, latency, 429/quota trips. |
| `ttt_sidecar/ui_config.py` | `ui_config_v1.json` contract: `theme`, `layout.preset`, `layout.pane_ratio`, `buttons.visible`, `buttons.hidden`. |
| `ttt_sidecar/bus_compat.py` | Whorl-style atomic replace and JSONL helpers. No Whorl install needed. |

## Run

```bash
python3 -m unittest discover -s tests -p 'test_*.py' -v
python3 -m ttt_sidecar scan .
python3 -m ttt_sidecar apply change.patch --root . --ledger receipts.jsonl
python3 -m ttt_sidecar serve --port 8765 --log relay.jsonl
python3 -m ttt_sidecar ui-config config/ui_config_v1.example.json
```

## Whorl files read before coding

- `README.md`
- `docs/TESTING.md`
- `docs/AGENT_BUS_PROTOCOL.md`
- `pyproject.toml`
- `whorl/bus/__init__.py`
- `whorl/bus_adapter.py`
- `whorl/signal_loom.py`
- `whorl/signal_loom_adapters.py`
- `whorl/bridge/__init__.py`
- `whorl/guard/__init__.py`
- `whorl/scouts/__init__.py`
- `whorl/loom/scanners/structure.py`
- `tests/test_bus.py`
- `tests/test_signal_loom_adapters.py`

There is no FLAPS framing in the Whorl repository, so none was invented. The
sidecar reuses Whorl's atomic-replace and sorted-key JSONL conventions from
`whorl/bus/__init__.py`.

## ttt hook

The `feat/ttt-sidecar-hook` branch adds the smallest Go wiring in `ttt`:

- `internal/config/uiconfig.go` reads `ui_config_v1.json` from the same config
  path as `settings.json` (`TTT_CONFIG_DIR` works). It validates `version`,
  `layout.preset` (`single`, `split`, `triple`, `grid`), `layout.pane_ratio`
  (`0 < ratio < 1`), button names, and an optional loopback `relay` URL.
- `config.Load` applies a valid `theme` from the file; `buttons.hidden`
  (`explorer`, `terminal`) hides those widgets at startup, and `pane_ratio`
  sets the startup sidebar width.
- The `Ask Relay` command (`relay.ask`) prompts for text, POSTs it to
  `<relay>/v1/chat/completions`, and opens the answer in a new scratch tab.
  Only `http` URLs on `127.0.0.1`, `localhost`, or `::1` are accepted.

## Reused code blocks from other repos

- `core_framework/bin/sprawl_scan.py`: `PRUNE_DIRS`, depth-bounded walk
- `ConstraintOps/sprawl_report.py`: `SKIP_DIRS`, streaming SHA-256
- `valet-harvester/vault/scan.py`: no-symlink walk, `_write_text_atomic`
- `a9-bmad-workbench-public/scripts/a9_report.py`: prune names, sorted/capped lists
- `code-sorter/sorter/ledger.py`: SQLite + append-only JSONL ledger with fsync
- `grimoire-safety-bus/grimoire_safety.py`: stdlib urllib provider call, key never echoed
- `grimoire-safety-bus/grimoire_tui.py`: `ask_engine` offline floor, `compute_layout`
- `a9-bmad-workbench-public/adapters/read_api/server.py`: `ThreadingHTTPServer` shape
