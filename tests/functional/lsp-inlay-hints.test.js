import { afterEach, describe, expect, it } from "vitest";
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import * as tui from "./tui.js";
import { cleanupDir, createTempDir, createTempFile } from "./helpers.js";

const __dirname = dirname(fileURLToPath(import.meta.url));
const FAKE_SERVER = resolve(__dirname, "fixtures/fake-lsp.mjs");
const INITIAL_TEXT = "value := 1\n";

let dir;

afterEach(() => {
  tui.kill();
  if (dir) cleanupDir(dir);
  dir = null;
});

function startCase(inlayHints = true) {
  dir = createTempDir();
  const file = createTempFile(dir, "hints.js", INITIAL_TEXT);
  const trace = join(dir, "fake-lsp-trace.jsonl");
  const config = join(dir, "settings.json");
  writeFileSync(
    config,
    `${JSON.stringify(
      {
        lsp: {
          inlayHints,
          servers: {
            javascript: {
              command: [process.execPath, FAKE_SERVER, trace, "--inlay"],
              languages: { ".js": "javascript" },
            },
          },
        },
      },
      null,
      2,
    )}\n`,
    "utf8",
  );
  tui.start("--config", config, dir, file);
  return { file, trace };
}

function clientMessages(trace) {
  return readFileSync(trace, "utf8")
    .trim()
    .split("\n")
    .filter(Boolean)
    .map((line) => JSON.parse(line))
    .filter((entry) => entry.direction === "client->server")
    .map((entry) => entry.message);
}

describe("inlay hints", () => {
  it("draws the server's hints inline and clears them when toggled off", () => {
    startCase();
    tui.waitFor("value int := 1 (unused)");
    const shown = tui.snapshot();
    tui.exec("Toggle Inlay Hints");
    const hidden = tui.snapshot();
    const { snapshots } = tui.run();

    expect(snapshots[shown]).toContain("value int := 1 (unused)");
    expect(snapshots[hidden]).not.toContain("int :=");
  });

  it("never asks for hints when they are disabled", () => {
    const { trace } = startCase(false);
    tui.panel("problems");
    tui.waitFor("FAKE_LSP_READY");
    const shown = tui.snapshot();
    const { snapshots } = tui.run();

    expect(snapshots[shown]).not.toContain("value int :=");
    expect(clientMessages(trace).map((message) => message.method)).not.toContain(
      "textDocument/inlayHint",
    );
  });
});
