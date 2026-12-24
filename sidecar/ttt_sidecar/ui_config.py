"""UX config contract for ui_config_v1.json.

Fields: theme, layout.preset, layout.pane_ratio, buttons.visible,
buttons.hidden. Partial files merge onto defaults. Validation fails closed
with ValueError, so a bad config never reaches the workbench UI.
"""
from __future__ import annotations

import json
from pathlib import Path
from typing import Any, Dict, List

from . import bus_compat

UI_CONFIG_VERSION = 1
LAYOUT_PRESETS = ("single", "split", "triple", "grid")
DEFAULT_PRESET = "split"
DEFAULT_PANE_RATIO = 0.5


def default_config() -> Dict[str, Any]:
    return {
        "version": UI_CONFIG_VERSION,
        "theme": "default-dark",
        "layout": {"preset": DEFAULT_PRESET, "pane_ratio": DEFAULT_PANE_RATIO},
        "buttons": {"visible": ["explorer", "editor", "terminal", "agent"], "hidden": []},
    }


def _is_number(value: Any) -> bool:
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def validate_config(raw: Any) -> Dict[str, Any]:
    if not isinstance(raw, dict):
        raise ValueError("ui config must be an object")
    if raw.get("version", UI_CONFIG_VERSION) != UI_CONFIG_VERSION:
        raise ValueError("unsupported ui_config version")
    config = default_config()
    theme = raw.get("theme", config["theme"])
    if not isinstance(theme, str) or not theme.strip():
        raise ValueError("theme must be a non-empty string")
    config["theme"] = theme.strip()
    layout = raw.get("layout", {})
    if not isinstance(layout, dict):
        raise ValueError("layout must be an object")
    preset = layout.get("preset", config["layout"]["preset"])
    if preset not in LAYOUT_PRESETS:
        raise ValueError(f"unknown layout preset: {preset!r}")
    ratio = layout.get("pane_ratio", config["layout"]["pane_ratio"])
    if not _is_number(ratio) or not 0 < float(ratio) < 1:
        raise ValueError("pane_ratio must be a number between 0 and 1")
    config["layout"] = {"preset": preset, "pane_ratio": float(ratio)}
    buttons = raw.get("buttons", {})
    if not isinstance(buttons, dict):
        raise ValueError("buttons must be an object")
    visible = buttons.get("visible", config["buttons"]["visible"])
    hidden = buttons.get("hidden", config["buttons"]["hidden"])
    for name, values in (("visible", visible), ("hidden", hidden)):
        if not isinstance(values, list) or any(
                not isinstance(item, str) or not item for item in values):
            raise ValueError(f"buttons.{name} must be a list of non-empty strings")
    config["buttons"] = {"visible": list(visible), "hidden": list(hidden)}
    return config


def load_ui_config(path: Path | str) -> Dict[str, Any]:
    try:
        raw = json.loads(Path(path).read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise ValueError(f"cannot read ui config: {exc}") from exc
    return validate_config(raw)


def write_ui_config(path: Path | str, config: Dict[str, Any]) -> Dict[str, Any]:
    validated = validate_config(config)
    bus_compat.atomic_write(path, json.dumps(validated, indent=2, sort_keys=True) + "\n")
    return validated


def visible_buttons(config: Dict[str, Any]) -> List[str]:
    buttons = config.get("buttons", {})
    hidden = set(buttons.get("hidden", []))
    return [name for name in buttons.get("visible", []) if name not in hidden]


__all__ = ["UI_CONFIG_VERSION", "LAYOUT_PRESETS", "default_config",
           "validate_config", "load_ui_config", "write_ui_config",
           "visible_buttons"]
