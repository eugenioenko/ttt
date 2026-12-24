import tempfile
import unittest
from pathlib import Path

from ttt_sidecar import receipts
from ttt_sidecar.receipts import PatchError

EDIT_PATCH = (
    "--- a/hello.txt\n"
    "+++ b/hello.txt\n"
    "@@ -1,2 +1,2 @@\n"
    " hello\n"
    "-world\n"
    "+there\n"
)


class ReceiptTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.ledger = self.root / "receipts.jsonl"
        (self.root / "hello.txt").write_text("hello\nworld\n")

    def tearDown(self):
        self.tmp.cleanup()

    def test_apply_patch_updates_file_and_records_hashes(self):
        applied = receipts.apply_patch(EDIT_PATCH, self.root, self.ledger)
        self.assertEqual((self.root / "hello.txt").read_text(), "hello\nthere\n")
        self.assertEqual(len(applied), 1)
        record = applied[0]
        self.assertEqual(record["status"], "committed")
        self.assertNotEqual(record["pre_sha256"], record["post_sha256"])
        self.assertEqual(record["post_sha256"],
                         receipts.sha256_text((self.root / "hello.txt").read_text()))
        rows = receipts.read_receipts(self.ledger)
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["path"], "hello.txt")

    def test_new_file_patch(self):
        patch = "--- /dev/null\n+++ b/sub/new.txt\n@@ -0,0 +1,2 @@\n+a\n+b\n"
        receipts.apply_patch(patch, self.root, self.ledger)
        self.assertEqual((self.root / "sub" / "new.txt").read_text(), "a\nb\n")
        self.assertEqual(receipts.read_receipts(self.ledger)[0]["pre_sha256"], None)

    def test_delete_file_patch(self):
        patch = "--- a/hello.txt\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-hello\n-world\n"
        receipts.apply_patch(patch, self.root, self.ledger)
        self.assertFalse((self.root / "hello.txt").exists())
        self.assertEqual(receipts.read_receipts(self.ledger)[0]["post_sha256"], None)

    def test_pre_hash_mismatch_fails_closed(self):
        staged = receipts.stage_patch(EDIT_PATCH, self.root)
        (self.root / "hello.txt").write_text("changed by someone else\n")
        with self.assertRaisesRegex(PatchError, "pre-hash mismatch"):
            receipts.commit_staged(staged, self.root, self.ledger)
        self.assertEqual((self.root / "hello.txt").read_text(),
                         "changed by someone else\n")
        rows = receipts.read_receipts(self.ledger)
        self.assertEqual(rows[-1]["status"], "rejected")
        self.assertEqual(rows[-1]["reason"], "pre_hash_mismatch")

    def test_unsafe_path_rejected_before_any_write(self):
        patch = "--- /dev/null\n+++ b/../evil.txt\n@@ -0,0 +1 @@\n+x\n"
        with self.assertRaises(PatchError):
            receipts.apply_patch(patch, self.root, self.ledger)
        self.assertFalse((self.root.parent / "evil.txt").exists())
        self.assertEqual(receipts.read_receipts(self.ledger), [])

    def test_mismatched_hunk_fails_closed(self):
        patch = ("--- a/hello.txt\n+++ b/hello.txt\n@@ -1,2 +1,2 @@\n"
                 " nope\n-world\n+there\n")
        with self.assertRaises(PatchError):
            receipts.apply_patch(patch, self.root, self.ledger)
        self.assertEqual((self.root / "hello.txt").read_text(), "hello\nworld\n")

    def test_ledger_is_append_only(self):
        receipts.apply_patch(EDIT_PATCH, self.root, self.ledger)
        second = ("--- a/hello.txt\n+++ b/hello.txt\n@@ -1,2 +1,2 @@\n"
                  " hello\n-there\n+again\n")
        receipts.apply_patch(second, self.root, self.ledger)
        rows = receipts.read_receipts(self.ledger)
        self.assertEqual(len(rows), 2)
        self.assertEqual([row["status"] for row in rows], ["committed", "committed"])


if __name__ == "__main__":
    unittest.main()
