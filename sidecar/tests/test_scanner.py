import json
import os
import tempfile
import unittest
from pathlib import Path

from ttt_sidecar import scanner


class ScannerTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        (self.root / "pyproject.toml").write_text("[project]\nname = 'demo'\n")
        (self.root / "README.md").write_text("hi\n")
        (self.root / "pkg").mkdir()
        (self.root / "pkg" / "__init__.py").write_text("")
        (self.root / "web" / "src").mkdir(parents=True)
        (self.root / "web" / "package.json").write_text("{}\n")
        (self.root / "web" / "src" / "a.js").write_text("1\n")
        for skipped in ("node_modules", ".venv", "go"):
            (self.root / skipped / "inner").mkdir(parents=True)
            (self.root / skipped / "inner" / "pyproject.toml").write_text("skip\n")
            (self.root / skipped / "inner" / "x.py").write_text("skip\n")
        (self.root / "rust").mkdir()
        (self.root / "rust" / "Cargo.toml").write_text("[package]\n")

    def tearDown(self):
        self.tmp.cleanup()

    def test_markers_counts_and_skips(self):
        records = scanner.scan_records(self.root)
        paths = {record["path"]: record for record in records}
        self.assertEqual(paths["."]["markers"], ["pyproject.toml"])
        self.assertEqual(paths["."]["branch_count"], 1)
        self.assertEqual(paths["."]["file_count"], 6)
        self.assertEqual(paths["web"]["markers"], ["package.json"])
        self.assertEqual(paths["web"]["file_count"], 2)
        self.assertEqual(paths["rust"]["file_count"], 1)
        for skipped in ("node_modules", ".venv", "go"):
            self.assertFalse(any(path.startswith(skipped) for path in paths))

    def test_git_marker_detected_without_descending(self):
        repo = self.root / "repo"
        (repo / ".git").mkdir(parents=True)
        (repo / ".git" / "config").write_text("[core]\n")
        (repo / "main.py").write_text("x = 1\n")
        (repo / "README.md").write_text("hi\n")
        records = {r["path"]: r for r in scanner.scan_records(repo)}
        self.assertEqual(records["."]["markers"], [".git"])
        self.assertEqual(records["."]["branch_count"], 1)
        self.assertEqual(records["."]["file_count"], 2)

    def test_symlink_is_not_followed(self):
        outside = self.root / "outside"
        outside.mkdir()
        (outside / "pyproject.toml").write_text("x\n")
        (outside / "a.txt").write_text("a\n")
        link_root = self.root / "linkroot"
        link_root.mkdir()
        try:
            os.symlink(outside, link_root / "linked", target_is_directory=True)
            os.symlink(outside / "a.txt", link_root / "linked_file.txt")
        except OSError as exc:
            self.skipTest(f"symlink not available: {exc}")
        self.assertEqual(scanner.scan_records(link_root), [])

    def test_depth_bound(self):
        records = scanner.scan_records(self.root, max_depth=0)
        self.assertEqual([r["path"] for r in records], ["."])
        self.assertEqual(records[0]["file_count"], 2)

    def test_entry_bound(self):
        self.assertEqual(scanner.scan_records(self.root, max_entries=1), [])

    def test_scan_to_jsonl_writes_parseable_records(self):
        out = self.root / "projects.jsonl"
        records = scanner.scan_to_jsonl(self.root, out)
        lines = [json.loads(line) for line in out.read_text().splitlines()]
        self.assertEqual(lines, records)
        self.assertEqual(len(lines), 3)
        for record in lines:
            self.assertEqual(set(record), {"path", "markers", "branch_count", "file_count"})


if __name__ == "__main__":
    unittest.main()
