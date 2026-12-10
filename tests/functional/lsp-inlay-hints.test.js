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

function startCase(inlayHints) {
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
  it("draws the server's hints inline, resolving the labels it leaves out", () => {
    const { trace } = startCase(true);
    tui.waitFor("value int := 1 (unused)");
    const shown = tui.snapshot();
    tui.exec("Toggle Inlay Hints");
    const hidden = tui.snapshot();
    const { snapshots } = tui.run();
    const resolved = clientMessages(trace).filter((message) => message.method === "inlayHint/resolve");

    expect(snapshots[shown]).toContain("value int := 1 (unused)");
    expect(snapshots[hidden]).not.toContain("int :=");
    expect(resolved).toHaveLength(1);
    expect(resolved[0].params).toMatchObject({
      position: { line: 0, character: 5 },
      label: "",
      data: "inlay-1",
    });
  });

  it("shows the label part tooltip a server fills in when the hint is resolved", () => {
    const { trace } = startCase(true);
    tui.waitFor("value int := 1 (unused)");
    	tui.hover(55, 4);
    tui.waitFor("FAKE_INLAY_PART_TOOLTIP");
    const shown = tui.snapshot();
    const { snapshots } = tui.run();
    const resolvedPart = clientMessages(trace).find(
      (message) => message.method === "inlayHint/resolve" && message.params.data === "inlay-2",
    );

    expect(snapshots[shown]).toContain("FAKE_INLAY_PART_TOOLTIP");
    expect(resolvedPart).toBeDefined();
    expect(resolvedPart.params.label).toEqual([{ value: "(unused)" }]);
  });

  it("opts in globally from the default through the command palette", () => {
    startCase();
    tui.panel("problems");
    tui.waitFor("FAKE_LSP_READY");
    const hidden = tui.snapshot();
    tui.exec("Toggle Inlay Hints");
    tui.waitFor("value int := 1 (unused)");
    const shown = tui.snapshot();
    const { snapshots } = tui.run();

    expect(snapshots[hidden]).not.toContain("value int :=");
    expect(snapshots[shown]).toContain("value int := 1 (unused)");
  });

  it.each([undefined, false])("never asks for hints with global setting %s", (setting) => {
    const { trace } = startCase(setting);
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
