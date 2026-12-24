import json
import tempfile
import unittest
from pathlib import Path

from ttt_sidecar import ui_config


class UiConfigTests(unittest.TestCase):
    def test_defaults_apply_to_empty_object(self):
        config = ui_config.validate_config({})
        self.assertEqual(config["version"], 1)
        self.assertEqual(config["theme"], "default-dark")
        self.assertEqual(config["layout"], {"preset": "split", "pane_ratio": 0.5})
        self.assertEqual(config["buttons"]["hidden"], [])

    def test_partial_file_merges_on_defaults(self):
        config = ui_config.validate_config({
            "theme": "tokyo-neon",
            "layout": {"preset": "grid"},
            "buttons": {"hidden": ["terminal"]},
        })
        self.assertEqual(config["theme"], "tokyo-neon")
        self.assertEqual(config["layout"]["preset"], "grid")
        self.assertEqual(config["layout"]["pane_ratio"], 0.5)
        self.assertEqual(config["buttons"]["visible"],
                         ["explorer", "editor", "terminal", "agent"])
        self.assertEqual(ui_config.visible_buttons(config),
                         ["explorer", "editor", "agent"])

    def test_invalid_values_fail_closed(self):
        bad = [
            [],
            {"version": 2},
            {"theme": "  "},
            {"layout": {"preset": "mosaic"}},
            {"layout": {"pane_ratio": 0}},
            {"layout": {"pane_ratio": 1}},
            {"layout": {"pane_ratio": True}},
            {"buttons": {"visible": "editor"}},
        ]
        for raw in bad:
            with self.subTest(raw=raw):
                with self.assertRaises(ValueError):
                    ui_config.validate_config(raw)

    def test_file_round_trip(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "ui_config_v1.json"
            ui_config.write_ui_config(path, {"theme": "noir",
                                             "layout": {"pane_ratio": 0.3}})
            loaded = ui_config.load_ui_config(path)
            self.assertEqual(loaded["theme"], "noir")
            self.assertEqual(loaded["layout"]["pane_ratio"], 0.3)
            raw = json.loads(path.read_text())
            self.assertEqual(raw["version"], 1)

    def test_malformed_file_raises_value_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "bad.json"
            path.write_text("{not json")
            with self.assertRaises(ValueError):
                ui_config.load_ui_config(path)


if __name__ == "__main__":
    unittest.main()
