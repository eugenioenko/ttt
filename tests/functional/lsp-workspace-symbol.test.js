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

function startCase(name, serverArgs, extraFiles, folderOnly) {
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
  if (folderOnly) {
    tui.start("--config", config, dir);
    return trace;
  }
  tui.start("--config", config, dir, file);
  tui.waitFor("// fake protocol");
  tui.panel("problems");
  tui.waitFor("FAKE_LSP_READY");
  tui.exec("View: Focus Editor");
  tui.press("ctrl+g");
  tui.type("2");
  tui.press("enter");

  return trace;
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
  it.each(["an open file", "only a folder"])("jumps to a workspace symbol with %s", (scope) => {
    const folderOnly = scope === "only a folder";
    const tracePath = startCase(
      "workspace-symbol",
      ["--workspace-symbols"],
      [["other.js", "// other file\n// second line\nfunction fakeWorkspaceTarget() {}\n"]],
      folderOnly,
    );
    tui.press("ctrl+p");
    tui.type("Go to Workspace Symbol");
    tui.press("enter");
    tui.type("fakeWorkspace");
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
    if (folderOnly) {
      const clientMethods = trace.filter((entry) => entry.direction === "client->server").map((entry) => entry.message.method);
      expect(clientMethods.slice(0, clientMethods.indexOf("workspace/symbol"))).not.toContain("textDocument/didOpen");
    }
  });
});
