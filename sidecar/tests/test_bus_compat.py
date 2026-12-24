import json
import tempfile
import unittest
from pathlib import Path

from ttt_sidecar import bus_compat


class BusCompatTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def test_now_is_utc_zulu(self):
        self.assertTrue(bus_compat.now().endswith("Z"))

    def test_atomic_write_leaves_no_temp_files(self):
        target = self.root / "nested" / "state.json"
        bus_compat.atomic_write(target, '{"a": 1}\n')
        self.assertEqual(json.loads(target.read_text()), {"a": 1})
        leftovers = list(target.parent.glob(".state.json.*.tmp"))
        self.assertEqual(leftovers, [])

    def test_read_jsonl_skips_malformed_lines(self):
        path = self.root / "events.jsonl"
        bus_compat.append_jsonl(path, {"event": "one"})
        with path.open("a", encoding="utf-8") as handle:
            handle.write("not-json\n")
            handle.write("[1, 2]\n")
        bus_compat.append_jsonl(path, {"event": "two"})
        self.assertEqual(list(bus_compat.read_jsonl(path)),
                         [{"event": "one"}, {"event": "two"}])
        self.assertEqual(list(bus_compat.read_jsonl(self.root / "missing.jsonl")), [])


if __name__ == "__main__":
    unittest.main()
