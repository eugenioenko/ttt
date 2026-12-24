import json
import os
import tempfile
import threading
import unittest
import urllib.request
from pathlib import Path
from unittest.mock import patch

from ttt_sidecar import bus_compat, relay


class RelayTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.log = Path(self.tmp.name) / "relay.jsonl"
        self.providers = [
            {"name": "p1-local", "base_url": "http://a/v1", "model": "m1",
             "api_key_env": None},
            {"name": "p2-free", "base_url": "http://b/v1", "model": "m2",
             "api_key_env": "TEST_KEY"},
        ]

    def tearDown(self):
        self.tmp.cleanup()

    def test_fallback_logs_requested_vs_served_and_trip(self):
        calls = []

        def opener(url, headers, payload, timeout):
            calls.append(url)
            if url.startswith("http://a"):
                return 429, {"error": {"message": "rate limit exceeded"}}
            return 200, {"model": "m2-served",
                         "choices": [{"message": {"content": "ok"}}]}

        ticks = [100.0]

        def clock():
            ticks[0] += 1.0
            return ticks[0]

        client = relay.Relay(self.providers, log_path=self.log,
                             opener=opener, clock=clock)
        with patch.dict(os.environ, {"TEST_KEY": "secret"}):
            result = client.chat({"model": "req-1",
                                  "messages": [{"role": "user", "content": "hi"}]})
        self.assertTrue(result["ok"])
        self.assertEqual(result["provider"], "p2-free")
        self.assertEqual(result["requested_model"], "req-1")
        self.assertEqual(result["served_model"], "m2-served")
        self.assertGreaterEqual(result["latency_ms"], 0)
        self.assertEqual(calls, ["http://a/v1/chat/completions",
                                 "http://b/v1/chat/completions"])
        events = list(bus_compat.read_jsonl(self.log))
        attempts = [e for e in events if e["event"] == "relay_attempt"]
        self.assertEqual(len(attempts), 2)
        self.assertTrue(attempts[0]["tripped"])
        self.assertEqual(attempts[0]["requested_model"], "req-1")
        tripped = [e for e in events if e["event"] == "provider_tripped"]
        self.assertEqual([e["provider"] for e in tripped], ["p1-local"])
        success = [e for e in events if e["event"] == "relay_success"]
        self.assertEqual(success[0]["requested_model"], "req-1")
        self.assertEqual(success[0]["served_model"], "m2-served")
        self.assertTrue(client.is_tripped("p1-local"))

    def test_tripped_provider_is_skipped_until_cooldown(self):
        calls = []

        def opener(url, headers, payload, timeout):
            calls.append(url)
            if url.startswith("http://a"):
                return 429, {"error": "quota"}
            return 200, {"model": "m2", "choices": []}

        now = [1000.0]
        client = relay.Relay(self.providers, log_path=self.log,
                             opener=opener, clock=lambda: now[0])
        with patch.dict(os.environ, {"TEST_KEY": "secret"}):
            first = client.chat({"model": "req", "messages": []})
            second = client.chat({"model": "req", "messages": []})
            now[0] += relay.TRIP_COOLDOWN_S + 1
            third = client.chat({"model": "req", "messages": []})
        self.assertTrue(first["ok"] and second["ok"] and third["ok"])
        self.assertEqual(calls.count("http://a/v1/chat/completions"), 2)
        self.assertEqual(calls.count("http://b/v1/chat/completions"), 3)

    def test_missing_key_skips_provider(self):
        calls = []

        def opener(url, headers, payload, timeout):
            calls.append(url)
            return 200, {"model": "m1", "choices": []}

        client = relay.Relay(self.providers, log_path=self.log, opener=opener)
        env = {k: v for k, v in os.environ.items() if k != "TEST_KEY"}
        with patch.dict(os.environ, env, clear=True):
            result = client.chat({"model": "req", "messages": []})
        self.assertTrue(result["ok"])
        self.assertEqual(result["provider"], "p1-local")
        self.assertEqual(calls, ["http://a/v1/chat/completions"])

    def test_all_fail_returns_structured_error(self):
        client = relay.Relay(
            [{"name": "p", "base_url": "http://x/v1", "model": "m", "api_key_env": None}],
            log_path=self.log, opener=lambda *args: (500, {"error": "boom"}))
        result = client.chat({"messages": []})
        self.assertFalse(result["ok"])
        self.assertIsNone(result["provider"])
        self.assertEqual(result["error"], "no provider answered")
        self.assertEqual(result["attempts"][0]["status"], 500)

    def test_refuses_non_loopback_host(self):
        with self.assertRaises(ValueError):
            relay.create_server("0.0.0.0", 0)

    def test_http_round_trip_on_loopback(self):
        def opener(url, headers, payload, timeout):
            return 200, {"model": "local-served",
                         "choices": [{"message": {"content": "hi"}}]}

        client = relay.Relay(
            [{"name": "p-local", "base_url": "http://local/v1",
              "model": "m-local", "api_key_env": None}],
            log_path=self.log, opener=opener)
        server = relay.create_server("127.0.0.1", 0, relay=client)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            base = f"http://127.0.0.1:{server.server_address[1]}"
            with urllib.request.urlopen(base + "/health", timeout=5) as resp:
                health = json.loads(resp.read().decode())
            self.assertEqual(health, {"status": "ok", "providers": ["p-local"]})
            body = json.dumps({"model": "req-x",
                               "messages": [{"role": "user", "content": "hi"}]}).encode()
            request = urllib.request.Request(
                base + "/v1/chat/completions", data=body, method="POST",
                headers={"Content-Type": "application/json"})
            with urllib.request.urlopen(request, timeout=5) as resp:
                payload = json.loads(resp.read().decode())
            self.assertTrue(payload["ok"])
            self.assertEqual(payload["requested_model"], "req-x")
            self.assertEqual(payload["served_model"], "local-served")
        finally:
            server.shutdown()
            server.server_close()
            thread.join(timeout=5)


if __name__ == "__main__":
    unittest.main()
