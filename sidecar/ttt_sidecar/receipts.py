"""RECOVERY_ZONE: staged unified-diff patch gate with SHA-256 snapshots.

Reused blocks:
  * code-sorter/sorter/ledger.py: append-only JSONL mirror + fsync, dataclass record
  * valet-harvester/vault/scan.py: _write_text_atomic (fsync + os.replace)
  * Whorl whorl/bus/__init__.py: atomic temp file naming and os.replace

Fail closed: if a pre-hash or post-hash does not match, raise PatchError and
write nothing to the target files. A rejected receipt is still appended so
the ledger never hides a refusal.
"""
from __future__ import annotations

import hashlib
import os
import re
import uuid
from pathlib import Path
from typing import Any, Dict, List, Optional

from . import bus_compat

HUNK_RE = re.compile(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@")
NO_NEWLINE = "\\ No newline at end of file"
_DRIVE_RE = re.compile(r"^[A-Za-z]:")


class PatchError(RuntimeError):
    """Raised when a patch cannot be staged or verified. Targets stay untouched."""


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_text(text: str) -> str:
    return sha256_bytes(text.encode("utf-8"))


def sha256_file(path: Path | str) -> Optional[str]:
    try:
        return sha256_bytes(Path(path).read_bytes())
    except FileNotFoundError:
        return None


def _clean_path(raw: str) -> Optional[str]:
    token = raw.strip().split("\t")[0].strip()
    if token == "/dev/null":
        return None
    if token.startswith(("a/", "b/")):
        token = token[2:]
    pure = Path(token)
    if (not token or pure.is_absolute() or _DRIVE_RE.match(token)
            or ".." in pure.parts):
        raise PatchError(f"unsafe patch path: {raw!r}")
    return pure.as_posix()


def parse_unified_diff(patch_text: str) -> List[Dict[str, Any]]:
    lines = patch_text.splitlines(keepends=True)
    files: List[Dict[str, Any]] = []
    i = 0
    while i < len(lines):
        line = lines[i]
        if not line.startswith("--- "):
            i += 1
            continue
        if i + 1 >= len(lines) or not lines[i + 1].startswith("+++ "):
            raise PatchError("malformed patch: missing +++ header")
        old_path = _clean_path(line[4:].rstrip("\r\n"))
        new_path = _clean_path(lines[i + 1][4:].rstrip("\r\n"))
        if old_path is None and new_path is None:
            raise PatchError("patch touches /dev/null on both sides")
        i += 2
        hunks: List[Any] = []
        while i < len(lines):
            if lines[i].startswith("--- "):
                break
            match = HUNK_RE.match(lines[i])
            if not match:
                raise PatchError(f"unexpected patch line: {lines[i].rstrip()!r}")
            old_start = int(match.group(1))
            old_chunk: List[str] = []
            new_chunk: List[str] = []
            last_kind = ""
            i += 1
            while i < len(lines) and not HUNK_RE.match(lines[i]) and not lines[i].startswith("--- "):
                raw = lines[i]
                if raw.startswith(NO_NEWLINE):
                    if last_kind in (" ", "-") and old_chunk:
                        old_chunk[-1] = old_chunk[-1].rstrip("\r\n")
                    if last_kind in (" ", "+") and new_chunk:
                        new_chunk[-1] = new_chunk[-1].rstrip("\r\n")
                    i += 1
                    continue
                kind, body = raw[0], raw[1:]
                if kind == " ":
                    old_chunk.append(body)
                    new_chunk.append(body)
                elif kind == "-":
                    old_chunk.append(body)
                elif kind == "+":
                    new_chunk.append(body)
                else:
                    raise PatchError(f"unexpected hunk line: {raw.rstrip()!r}")
                last_kind = kind
                i += 1
            hunks.append((old_start, old_chunk, new_chunk))
        files.append({"old_path": old_path, "new_path": new_path, "hunks": hunks})
    if not files:
        raise PatchError("patch has no file sections")
    return files


def apply_hunks(original: str, hunks) -> str:
    lines = original.splitlines(keepends=True)
    cursor = 0
    for old_start, old_chunk, new_chunk in hunks:
        if not old_chunk:
            index = 0 if old_start <= 1 else min(old_start - 1 + cursor, len(lines))
            lines[index:index] = new_chunk
            cursor = index + len(new_chunk)
            continue
        start = old_start - 1
        if start < 0 or start > len(lines) or lines[start:start + len(old_chunk)] != old_chunk:
            found = None
            for pos in range(cursor, len(lines) - len(old_chunk) + 1):
                if lines[pos:pos + len(old_chunk)] == old_chunk:
                    found = pos
                    break
            if found is None:
                raise PatchError("hunk does not match file content")
            start = found
        lines[start:start + len(old_chunk)] = new_chunk
        cursor = start + len(new_chunk)
    return "".join(lines)


def stage_patch(patch_text: str, root: Path | str) -> List[Dict[str, Any]]:
    """Compute new content and pre/post hashes without touching the tree."""
    root = Path(root)
    resolved_root = root.resolve()
    staged: List[Dict[str, Any]] = []
    for section in parse_unified_diff(patch_text):
        old, new = section["old_path"], section["new_path"]
        rel = new if new is not None else old
        target = root / rel
        resolved = target.resolve()
        if resolved != resolved_root and resolved_root not in resolved.parents:
            raise PatchError(f"path escapes root: {rel}")
        exists = target.exists()
        if old is None and exists:
            raise PatchError(f"new file already exists: {rel}")
        if old is not None and not exists:
            raise PatchError(f"target missing: {rel}")
        original = target.read_text(encoding="utf-8") if exists else ""
        pre = sha256_text(original) if exists else None
        if new is None:
            new_text, post = None, None
        else:
            new_text = apply_hunks(original, section["hunks"])
            post = sha256_text(new_text)
        staged.append({
            "path": rel, "target": str(target), "pre_sha256": pre,
            "post_sha256": post, "new_text": new_text,
        })
    return staged


def _receipt(ledger_path, path: str, pre: Optional[str], post: Optional[str],
             status: str, **extra: Any) -> Dict[str, Any]:
    record = {
        "receipt_id": f"rcpt_{uuid.uuid4().hex[:12]}",
        "ts": bus_compat.now(),
        "path": path,
        "pre_sha256": pre,
        "post_sha256": post,
        "status": status,
        **extra,
    }
    if ledger_path is not None:
        bus_compat.append_jsonl(ledger_path, record)
    return record


def commit_staged(staged: List[Dict[str, Any]], root: Path | str,
                  ledger_path: Path | str | None = None) -> List[Dict[str, Any]]:
    """Verify every pre-hash first, then replace atomically, then receipt."""
    root = Path(root)
    for item in staged:
        if sha256_file(item["target"]) != item["pre_sha256"]:
            _receipt(ledger_path, item["path"], item["pre_sha256"],
                     item["post_sha256"], "rejected", reason="pre_hash_mismatch")
            raise PatchError(f"pre-hash mismatch: {item['path']}")
    receipts: List[Dict[str, Any]] = []
    for item in staged:
        target = Path(item["target"])
        if item["new_text"] is None:
            if sha256_file(target) != item["pre_sha256"]:
                _receipt(ledger_path, item["path"], item["pre_sha256"], None,
                         "rejected", reason="pre_hash_mismatch")
                raise PatchError(f"pre-hash mismatch: {item['path']}")
            target.unlink()
        else:
            target.parent.mkdir(parents=True, exist_ok=True)
            tmp = target.with_name(f".{target.name}.{os.getpid()}.{uuid.uuid4().hex}.tmp")
            tmp.write_text(item["new_text"], encoding="utf-8")
            if sha256_file(tmp) != item["post_sha256"]:
                tmp.unlink(missing_ok=True)
                _receipt(ledger_path, item["path"], item["pre_sha256"],
                         item["post_sha256"], "rejected", reason="post_hash_mismatch")
                raise PatchError(f"post-hash mismatch: {item['path']}")
            os.replace(tmp, target)
        receipts.append(_receipt(ledger_path, item["path"], item["pre_sha256"],
                                 item["post_sha256"], "committed"))
    return receipts


def apply_patch(patch_text: str, root: Path | str,
                ledger_path: Path | str | None = None) -> List[Dict[str, Any]]:
    return commit_staged(stage_patch(patch_text, root), root, ledger_path=ledger_path)


def read_receipts(ledger_path: Path | str) -> List[Dict[str, Any]]:
    return list(bus_compat.read_jsonl(ledger_path))


__all__ = ["PatchError", "sha256_bytes", "sha256_text", "sha256_file",
           "parse_unified_diff", "apply_hunks", "stage_patch",
           "commit_staged", "apply_patch", "read_receipts"]
