"""Loopback relay on 127.0.0.1:8765 with ordered provider fallback.

Reused blocks:
  * grimoire-safety-bus/grimoire_safety.py: stdlib urllib openai-compatible call,
    key read from env, errors report status only, key never echoed
  * grimoire-safety-bus/grimoire_tui.py: ask_engine never raises; a failed
    answer is a structured result that names the failure
  * a9-bmad-workbench-public/adapters/read_api/server.py: ThreadingHTTPServer,
    BaseHTTPRequestHandler, silenced request log

Every attempt logs requested vs served model, provider, latency, status, and
429/quota trips to an append-only JSONL file.
"""
from __future__ import annotations

import json
import os
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Tuple

from . import bus_compat

LOOPBACK_HOSTS = ("127.0.0.1", "localhost")
DEFAULT_HOST = "127.0.0.1"
DEFAULT_PORT = 8765
TRIP_COOLDOWN_S = 60.0
QUOTA_MARKERS = ("quota", "rate limit", "rate_limit", "too many requests",
                 "insufficient_quota")
MAX_BODY_BYTES = 1_000_000


def default_providers() -> List[Dict[str, Any]]:
    providers: List[Dict[str, Any]] = [
        {"name": "ollama-local",
         "base_url": os.environ.get("OLLAMA_BASE_URL", "http://127.0.0.1:11434/v1"),
         "model": os.environ.get("OLLAMA_MODEL", "llama3.2"),
         "api_key_env": None},
        {"name": "llamacpp-local",
         "base_url": os.environ.get("LLAMACPP_BASE_URL", "http://127.0.0.1:8080/v1"),
         "model": os.environ.get("LLAMACPP_MODEL", "local"),
         "api_key_env": None},
        {"name": "openrouter-free",
         "base_url": "https://openrouter.ai/api/v1",
         "model": os.environ.get("OPENROUTER_MODEL", "openrouter/free"),
         "api_key_env": "OPENROUTER_API_KEY"},
    ]
    secondary = os.environ.get("TTT_SECONDARY_BASE_URL")
    if secondary:
        providers.append({
            "name": "secondary-free",
            "base_url": secondary.rstrip("/"),
            "model": os.environ.get("TTT_SECONDARY_MODEL", "free"),
            "api_key_env": os.environ.get("TTT_SECONDARY_KEY_ENV", "TTT_SECONDARY_API_KEY"),
        })
    return providers


def _is_quota(status: int, body: Any) -> bool:
    if status == 429:
        return True
    if status < 400:
        return False
    text = body if isinstance(body, str) else json.dumps(body)
    lowered = text.lower()
    return any(marker in lowered for marker in QUOTA_MARKERS)


class Relay:
    """Ordered provider fallback. `opener(url, headers, payload, timeout)`."""

    def __init__(self, providers=None, *, log_path: Path | str | None = None,
                 timeout: float = 30.0, cooldown_s: float = TRIP_COOLDOWN_S,
                 opener: Optional[Callable] = None,
                 clock: Optional[Callable[[], float]] = None) -> None:
        self.providers = list(default_providers() if providers is None else providers)
        self.log_path = Path(log_path) if log_path else None
        self.timeout = timeout
        self.cooldown_s = cooldown_s
        self._opener = opener or self._post
        self._clock = clock or time.monotonic
        self._tripped_until: Dict[str, float] = {}

    def _log(self, record: Dict[str, Any]) -> None:
        if self.log_path is not None:
            bus_compat.append_jsonl(self.log_path, record)

    def is_tripped(self, name: str) -> bool:
        return self._tripped_until.get(name, 0.0) > self._clock()

    def _post(self, url: str, headers: Dict[str, str],
              payload: Dict[str, Any], timeout: float) -> Tuple[int, Any]:
        data = json.dumps(payload).encode("utf-8")
        request = urllib.request.Request(url, data=data, method="POST", headers=headers)
        try:
            with urllib.request.urlopen(request, timeout=timeout) as response:
                status = response.status
                raw = response.read()
        except urllib.error.HTTPError as exc:
            status = exc.code
            raw = exc.read() or b"{}"
        except (urllib.error.URLError, OSError, ValueError) as exc:
            return 0, {"error": type(exc).__name__}
        try:
            return status, json.loads(raw.decode("utf-8", errors="replace"))
        except json.JSONDecodeError:
            return status, raw.decode("utf-8", errors="replace")

    def chat(self, payload: Dict[str, Any]) -> Dict[str, Any]:
        if not isinstance(payload, dict) or not isinstance(payload.get("messages"), list):
            raise ValueError("messages must be a list")
        requested = payload.get("model") or "auto"
        attempts: List[Dict[str, Any]] = []
        for provider in self.providers:
            name = provider["name"]
            if self.is_tripped(name):
                self._log({"ts": bus_compat.now(), "event": "provider_skipped",
                           "provider": name, "reason": "tripped",
                           "requested_model": requested})
                attempts.append({"provider": name, "status": "skipped_tripped"})
                continue
            headers = {"Content-Type": "application/json",
                       "User-Agent": "ttt-sidecar/0.1"}
            env_name = provider.get("api_key_env")
            if env_name:
                key = os.environ.get(env_name, "")
                if not key:
                    self._log({"ts": bus_compat.now(), "event": "provider_skipped",
                               "provider": name, "reason": f"missing {env_name}",
                               "requested_model": requested})
                    attempts.append({"provider": name, "status": "skipped_no_key"})
                    continue
                headers["Authorization"] = f"Bearer {key}"
            model = provider.get("model") or requested
            body = dict(payload)
            body["model"] = model
            url = provider["base_url"].rstrip("/") + "/chat/completions"
            started = self._clock()
            status, response = self._opener(url, headers, body, self.timeout)
            latency_ms = round((self._clock() - started) * 1000.0, 3)
            tripped = _is_quota(status, response)
            record = {"ts": bus_compat.now(), "event": "relay_attempt",
                      "provider": name, "requested_model": requested,
                      "served_model": None, "status": status,
                      "latency_ms": latency_ms, "tripped": tripped, "ok": False}
            if status == 200 and isinstance(response, dict):
                served = response.get("model") or model
                record.update({"served_model": served, "ok": True})
                self._log(record)
                self._log({"ts": bus_compat.now(), "event": "relay_success",
                           "provider": name, "requested_model": requested,
                           "served_model": served, "latency_ms": latency_ms})
                self._tripped_until.pop(name, None)
                attempts.append({"provider": name, "status": "ok", "latency_ms": latency_ms})
                return {"ok": True, "provider": name, "requested_model": requested,
                        "served_model": served, "latency_ms": latency_ms,
                        "response": response, "attempts": attempts}
            self._log(record)
            if tripped:
                self._tripped_until[name] = self._clock() + self.cooldown_s
                self._log({"ts": bus_compat.now(), "event": "provider_tripped",
                           "provider": name, "status": status,
                           "cooldown_s": self.cooldown_s,
                           "requested_model": requested})
            attempts.append({"provider": name,
                             "status": status if status else "unreachable",
                             "latency_ms": latency_ms})
        return {"ok": False, "provider": None, "requested_model": requested,
                "served_model": None, "latency_ms": None, "response": None,
                "attempts": attempts, "error": "no provider answered"}


class RelayHandler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    relay: Relay = None  # type: ignore[assignment]

    def log_message(self, fmt, *args):
        return

    def _send(self, data: Any, status: int = 200) -> None:
        body = json.dumps(data).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.rstrip("/") == "/health":
            self._send({"status": "ok",
                        "providers": [p["name"] for p in self.relay.providers]})
        else:
            self._send({"error": "not found"}, 404)

    def do_POST(self):
        if self.path.rstrip("/") != "/v1/chat/completions":
            self._send({"error": "not found"}, 404)
            return
        length = int(self.headers.get("Content-Length", "0") or 0)
        if length < 0 or length > MAX_BODY_BYTES:
            self._send({"error": "body too large"}, 413)
            return
        raw = self.rfile.read(length) if length else b"{}"
        try:
            payload = json.loads(raw.decode("utf-8"))
            result = self.relay.chat(payload)
        except (ValueError, UnicodeDecodeError) as exc:
            self._send({"error": str(exc)}, 400)
            return
        self._send(result, 200 if result["ok"] else 502)


def create_server(host: str = DEFAULT_HOST, port: int = DEFAULT_PORT,
                  relay: Optional[Relay] = None) -> ThreadingHTTPServer:
    if host not in LOOPBACK_HOSTS:
        raise ValueError(f"refusing non-loopback host: {host!r}")
    bound = relay or Relay()
    handler = type("BoundRelayHandler", (RelayHandler,), {"relay": bound})
    return ThreadingHTTPServer((host, port), handler)


__all__ = ["LOOPBACK_HOSTS", "DEFAULT_HOST", "DEFAULT_PORT", "TRIP_COOLDOWN_S",
           "default_providers", "Relay", "RelayHandler", "create_server"]
