import { afterEach, describe, expect, it } from "vitest";
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import * as tui from "./tui.js";
import { cleanupDir, createTempDir, createTempFile } from "./helpers.js";

const __dirname = dirname(fileURLToPath(import.meta.url));
const FAKE_SERVER = resolve(__dirname, "fixtures/fake-lsp.mjs");
const INITIAL_TEXT = "// fake protocol\n";

let dir;

afterEach(() => {
  tui.kill();
  if (dir) cleanupDir(dir);
  dir = null;
});

function startCase(name, serverArgs = [], extraFiles = []) {
  dir = createTempDir();
  const file = createTempFile(dir, `${name}.js`, INITIAL_TEXT);
  const trace = join(dir, "fake-lsp-trace.jsonl");
  const config = join(dir, "settings.json");
  writeFileSync(
    config,
    `${JSON.stringify(
      {
        lsp: {
          servers: {
            javascript: {
              command: [process.execPath, FAKE_SERVER, trace, ...serverArgs],
              languages: { ".js": "javascript" },
            },
          },
        },
        autocomplete: {
          enabled: true,
          autoSuggest: true,
          debounce: 100,
          signatureHelp: true,
        },
      },
      null,
      2,
    )}\n`,
    "utf8",
  );

  // Extra files exist on disk but stay unopened: workspace-symbol
  // selection must open its destination itself.
  for (const [fileName, text] of extraFiles) {
    createTempFile(dir, fileName, text);
  }
  tui.start("--config", config, dir, file);
  tui.waitFor("// fake protocol");
  tui.panel("problems");
  tui.waitFor("FAKE_LSP_READY");
  tui.exec("View: Focus Editor");
  tui.press("ctrl+g");
  tui.type("2");
  tui.press("enter");

  return { file, trace };
}

function readTrace(path) {
  return readFileSync(path, "utf8")
    .trim()
    .split("\n")
    .filter(Boolean)
    .map((line) => JSON.parse(line));
}

function messagesFor(trace, method) {
  return trace
    .filter((entry) => entry.direction === "client->server")
    .map((entry) => entry.message)
    .filter((message) => message.method === method);
}

describe("symbol navigation (issue 73)", () => {
  it("jumps to a workspace symbol in an unopened file", () => {
    const { trace: tracePath } = startCase("workspace-symbol", ["--workspace-symbols"], [
      ["other.js", "// other file\n// second line\nfunction fakeWorkspaceTarget() {}\n"],
    ]);
    tui.pressChord("ctrl+k", "w");
    tui.type("fakeWorkspace");
    tui.press("enter");
    tui.waitFor("FAKE_WORKSPACE_SYMBOL");
    const listed = tui.snapshot();
    tui.press("enter");
    tui.waitFor("function fakeWorkspaceTarget");
    const after = tui.snapshot();
    const { snapshots } = tui.run();
    const trace = readTrace(tracePath);
    const requests = messagesFor(trace, "workspace/symbol");
    const initialize = messagesFor(trace, "initialize");

    expect(snapshots[listed]).toContain("FAKE_WORKSPACE_SYMBOL");
    expect(snapshots[listed]).toContain("other.js");
    expect(snapshots[after]).toContain("function fakeWorkspaceTarget");
    expect(requests).toHaveLength(1);
    expect(requests[0].params).toEqual({ query: "fakeWorkspace" });
    expect(initialize).toHaveLength(1);
    expect(initialize[0].params.capabilities.workspace).not.toHaveProperty("symbol");
  });

  it("opens the LSP outline via ctrl+k g and jumps on activate", () => {
    const { file, trace: tracePath } = startCase("outline-lsp-jump", ["--symbols"]);
    tui.pressChord("ctrl+k", "g");
    tui.waitFor("FAKE_SYMBOL_1");
    const listed = tui.snapshot();
    tui.press("enter");
    tui.type("JUMPED");
    const after = tui.snapshot();
    const { snapshots } = tui.run();
    const requests = messagesFor(readTrace(tracePath), "textDocument/documentSymbol");

    expect(snapshots[listed]).toContain("FAKE_SYMBOL_1");
    expect(requests.length).toBeGreaterThan(0);
    for (const request of requests) {
      expect(request.params).toEqual({ textDocument: { uri: `file://${file}` } });
    }
    expect(snapshots[after]).toContain("JUMPED// fake protocol");
  });

  it("keeps the fallback outline via ctrl+k g without LSP", () => {
    dir = createTempDir();
    const file = createTempFile(
      dir,
      "doc.md",
      "# Intro\n\ntext\n\n## Setup\n\nmore\n\n## Usage\n",
    );
    tui.start(dir, file);
    tui.waitFor("Explore");

    tui.pressChord("ctrl+k", "g");
    tui.waitFor("§ Intro");
    const s0 = tui.snapshot();
    tui.press("down");
    tui.press("down");
    tui.press("enter");
    tui.type("JUMPED");
    const s1 = tui.snapshot();

    const { snapshots } = tui.run();
    expect(snapshots[s0]).toContain("Outline");
    expect(snapshots[s0]).toContain("§ Intro");
    expect(snapshots[s0]).toContain("§ Setup");
    expect(snapshots[s0]).toContain("§ Usage");
    expect(snapshots[s1]).toContain("JUMPED## Usage");
  });
});
