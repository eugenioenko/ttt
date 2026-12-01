"""Exercise the Lua plugin in ttt against a deterministic Ollama API stub."""

import json
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


class OllamaStub(BaseHTTPRequestHandler):
    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert self.path == "/api/generate"
        assert request["model"] == "qwen2.5-coder:1.5b-base"
        assert request["raw"] and not request["stream"]
        prompt = request["prompt"]
        self.server.prompts.append(prompt)
        if "delay" in prompt:
            time.sleep(0.7)
        body = json.dumps({"response": "雪_AI_ONLY\nIGNORED"}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


def run_case(binary, port, initial, script, files=()):
    with tempfile.TemporaryDirectory(prefix="ttt-inline-test-") as directory:
        root = Path(directory)
        plugin = root / "plugin"
        shutil.copytree(Path(__file__).parent, plugin)
        for name in ("init.lua", "plugin.ttt.json"):
            path = plugin / name
            path.write_text(path.read_text().replace("127.0.0.1:11434", f"127.0.0.1:{port}"))
        for name in files:
            (root / name).touch()
        source = root / "notes.txt"
        source.write_text(initial)
        env = dict(os.environ, TTT_CONFIG_DIR=str(root / "config"))
        subprocess.run(
            [binary, "--size", "100x24", "--plugin", str(plugin / "init.lua"),
             str(source), "--exec", script + "; quit"],
            cwd=root, env=env, check=True, timeout=20, capture_output=True, text=True,
        )
        states = {path.stem: json.loads(path.read_text()) for path in root.glob("*.json")}
        for path in root.glob("*.screen"):
            states[path.stem]["rendered"] = path.read_text()
        return states


def text(state):
    return state["buffer"]["text"][0]


def main(binary):
    with ThreadingHTTPServer(("127.0.0.1", 0), OllamaStub) as server:
        server.prompts = []
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        port = server.server_port
        try:
            states = run_case(
                binary, port, "é tail",
                'key right; type X; wait-for AI_ONLY; debug preview.json; '
                'key tab; debug accepted.json; key ctrl+z; debug undone.json; key ctrl+s',
            )
            assert text(states["preview"]) == "éX tail", states["preview"]["buffer"]
            assert text(states["accepted"]) == "éX雪_AI_ONLY tail", states["accepted"]["buffer"]
            assert states["accepted"]["cursor"]["col"] - states["preview"]["cursor"]["col"] == len("雪_AI_ONLY")
            assert text(states["undone"]) == "éX tail", states["undone"]["buffer"]
            assert server.prompts[0] == "<|fim_prefix|>éX<|fim_suffix|> tail\n<|fim_middle|>", server.prompts

            states = run_case(
                binary, port, "",
                'type abc; wait-for AI_ONLY; key escape; debug dismissed.json; screenshot dismissed.screen; '
                'key tab; debug tab.json; key ctrl+s',
            )
            assert "AI_ONLY" not in states["dismissed"]["rendered"]
            assert text(states["dismissed"]) == "abc"
            assert text(states["tab"]).startswith("abc") and len(text(states["tab"])) > 3
            assert "AI_ONLY" not in text(states["tab"])

            states = run_case(
                binary, port, "",
                'type delay; wait 450; key left; key right; wait 800; debug stale.json; screenshot stale.screen; key ctrl+s',
            )
            assert "AI_ONLY" not in states["stale"]["rendered"]
            assert any("delay" in prompt for prompt in server.prompts)

            states = run_case(
                binary, port, "",
                'type "./alp"; wait-for alpha.txt; wait-for AI_ONLY; '
                'key tab; debug collision.json; key ctrl+s',
                files=("alpha.txt",),
            )
            assert text(states["collision"]) == "./alp雪_AI_ONLY", states["collision"]["buffer"]

            states = run_case(
                binary, port, "",
                'type "./alp"; wait-for alpha.txt; wait-for AI_ONLY; key escape; '
                'key tab; debug popup.json; key ctrl+s',
                files=("alpha.txt",),
            )
            assert text(states["popup"]) == "./alpha.txt", states["popup"]["buffer"]
        finally:
            server.shutdown()
            thread.join()
    print("Passed preview, Tab/undo, Escape, stale response, and autocomplete precedence tests.")


if __name__ == "__main__":
    try:
        main(str(Path(sys.argv[1]).resolve()))
    except subprocess.CalledProcessError as error:
        print(error.stdout, error.stderr, file=sys.stderr)
        raise
