"""Project and marker scanner with a bounded, symlink-free walk.

Reused blocks:
  * core_framework/bin/sprawl_scan.py: PRUNE_DIRS + depth-bounded os.walk
  * a9-bmad-workbench-public/scripts/a9_report.py: PRUNE_NAMES, sorted/capped lists
  * valet-harvester/vault/scan.py: never follow links (os.walk followlinks=False)
  * Whorl whorl/signal_loom_adapters.py: JSONL output, malformed input skipped
"""
from __future__ import annotations

import json
import os
from pathlib import Path
from typing import Any, Dict, List, Tuple

from . import bus_compat

# Same exclusions as the request; "go", "cargo", "rustup" are toolchain homes.
SKIP_DIRS = frozenset({
    ".git", "__pycache__", "venv", ".venv", "node_modules", ".cache",
    "storage", "go", "cargo", "rustup",
})
MARKERS = (".git", "pyproject.toml", "Cargo.toml", "package.json", "go.mod")
DEFAULT_MAX_DEPTH = 16
DEFAULT_MAX_ENTRIES = 20000


def _prune_dir(name: str, skip_dirs) -> bool:
    return name in skip_dirs or name.startswith(".git")


def _rel(directory: Path, root: Path) -> str:
    try:
        rel = directory.relative_to(root)
    except ValueError:
        return str(directory)
    return "." if str(rel) == "." else rel.as_posix()


def scan_records(root: Path | str, *, max_depth: int = DEFAULT_MAX_DEPTH,
                 max_entries: int = DEFAULT_MAX_ENTRIES,
                 skip_dirs=SKIP_DIRS) -> List[Dict[str, Any]]:
    """Walk root once and emit one record per directory that holds a marker.

    branch_count is the number of distinct markers at that root.
    file_count is the number of non-symlink regular files under it, bounded
    by the same depth and entry limits.
    """
    root = Path(root)
    if not root.is_dir():
        raise NotADirectoryError(str(root))
    records: List[Dict[str, Any]] = []
    seen = {"entries": 0}

    def walk(directory: Path, depth: int, active: Tuple[int, ...]) -> None:
        if seen["entries"] >= max_entries:
            return
        try:
            with os.scandir(directory) as it:
                entries = sorted(it, key=lambda e: e.name)
        except OSError:
            return
        markers: List[str] = []
        subdirs: List[Path] = []
        file_total = 0
        for entry in entries:
            if seen["entries"] >= max_entries:
                break
            seen["entries"] += 1
            try:
                if entry.is_symlink():
                    continue
                is_dir = entry.is_dir(follow_symlinks=False)
            except OSError:
                continue
            if is_dir:
                if entry.name == ".git":
                    markers.append(".git")
                elif not _prune_dir(entry.name, skip_dirs):
                    subdirs.append(Path(entry.path))
            else:
                file_total += 1
                if entry.name in MARKERS:
                    markers.append(entry.name)
        if markers:
            idx = len(records)
            records.append({
                "path": _rel(directory, root),
                "markers": sorted(set(markers)),
                "branch_count": len(set(markers)),
                "file_count": 0,
            })
            active = (*active, idx)
        for idx in active:
            records[idx]["file_count"] += file_total
        if depth < max_depth:
            for sub in subdirs:
                walk(sub, depth + 1, active)

    walk(root, 0, ())
    records.sort(key=lambda item: item["path"])
    return records


def scan_to_jsonl(root: Path | str, out_path: Path | str | None = None,
                  **kwargs) -> List[Dict[str, Any]]:
    records = scan_records(root, **kwargs)
    if out_path is not None:
        text = "".join(json.dumps(record, sort_keys=True) + "\n" for record in records)
        bus_compat.atomic_write(out_path, text)
    return records


__all__ = ["SKIP_DIRS", "MARKERS", "DEFAULT_MAX_DEPTH", "DEFAULT_MAX_ENTRIES",
           "scan_records", "scan_to_jsonl"]
