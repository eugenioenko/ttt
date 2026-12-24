"""CLI entry point: python -m ttt_sidecar <scan|apply|serve|ui-config>."""
from __future__ import annotations

import argparse
import json
from typing import Optional, Sequence

from . import receipts, relay, scanner, ui_config
from . import __version__


def main(argv: Optional[Sequence[str]] = None) -> int:
    parser = argparse.ArgumentParser(prog="ttt-sidecar",
                                     description="Loopback workbench sidecar for ttt.")
    parser.add_argument("--version", action="version", version=f"%(prog)s {__version__}")
    sub = parser.add_subparsers(dest="cmd", required=True)

    scan_p = sub.add_parser("scan", help="emit project marker JSONL records")
    scan_p.add_argument("root")
    scan_p.add_argument("--out")
    scan_p.add_argument("--max-depth", type=int, default=scanner.DEFAULT_MAX_DEPTH)
    scan_p.add_argument("--max-entries", type=int, default=scanner.DEFAULT_MAX_ENTRIES)

    apply_p = sub.add_parser("apply", help="stage, verify, and apply a unified diff")
    apply_p.add_argument("patch")
    apply_p.add_argument("--root", default=".")
    apply_p.add_argument("--ledger")

    serve_p = sub.add_parser("serve", help="run the loopback relay")
    serve_p.add_argument("--host", default=relay.DEFAULT_HOST)
    serve_p.add_argument("--port", type=int, default=relay.DEFAULT_PORT)
    serve_p.add_argument("--log")

    ui_p = sub.add_parser("ui-config", help="validate a ui_config_v1.json file")
    ui_p.add_argument("path")
    ui_p.add_argument("--out")

    args = parser.parse_args(argv)
    if args.cmd == "scan":
        records = scanner.scan_to_jsonl(args.root, args.out,
                                        max_depth=args.max_depth,
                                        max_entries=args.max_entries)
        print(json.dumps({"records": len(records), "out": args.out}, sort_keys=True))
        return 0
    if args.cmd == "apply":
        text = open(args.patch, encoding="utf-8").read()
        applied = receipts.apply_patch(text, args.root, ledger_path=args.ledger)
        print(json.dumps({"applied": [r["path"] for r in applied]}, sort_keys=True))
        return 0
    if args.cmd == "ui-config":
        config = ui_config.load_ui_config(args.path)
        if args.out:
            ui_config.write_ui_config(args.out, config)
        print(json.dumps(config, indent=2, sort_keys=True))
        return 0
    server = relay.create_server(args.host, args.port,
                                 relay.Relay(log_path=args.log))
    print(f"[ttt-sidecar] relay on http://{args.host}:{server.server_address[1]}")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
