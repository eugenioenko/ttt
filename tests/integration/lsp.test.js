import { afterEach, describe, expect, it } from "vitest";
import {
  cpSync,
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
} from "node:fs";
import { execFileSync, spawn } from "node:child_process";
import { createServer } from "node:net";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";
import { cleanupDir, createTempDir } from "./helpers.js";

const __dirname = dirname(fileURLToPath(import.meta.url));
const LSP_DIR = resolve(__dirname, "lsp");
const BINARY = resolve(__dirname, "../../bin/ttt");
const TIMEOUT_MS = Number(process.env.LSP_TIMEOUT_MS ?? 60000);
const only = process.env.LSP_LANGUAGE;

const languages = readdirSync(LSP_DIR)
  .filter((name) => existsSync(join(LSP_DIR, name, "cases.json")))
  .filter((name) => !only || only === "all" || name === only);

if (languages.length === 0) throw new Error(`no LSP cases for ${only}`);

function readJSON(...path) {
  return JSON.parse(readFileSync(join(...path), "utf8"));
}

function missingServers(language) {
  const { lsp } = readJSON(LSP_DIR, language, "settings.json");
  return Object.values(lsp.servers)
    .map((server) => server.command[0])
    .filter((command) => {
      try {
        execFileSync("which", [command], { stdio: "ignore" });
        return false;
      } catch {
        return true;
      }
    });
}

function allocatePort() {
  return new Promise((resolvePort, reject) => {
    const server = createServer();
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      server.close((err) => (err ? reject(err) : resolvePort(port)));
    });
  });
}

class Editor {
  static async open(language, file, at) {
    const editor = new Editor();
    editor.dir = createTempDir();
    editor.config = createTempDir();
    cpSync(join(LSP_DIR, language), editor.dir, { recursive: true });
    mkdirSync(editor.config, { recursive: true });
    cpSync(
      join(LSP_DIR, language, "settings.json"),
      join(editor.config, "settings.json"),
    );
    editor.port = await allocatePort();
    editor.process = spawn(
      BINARY,
      [
        ...["--debug", "--listen", "--size", "120x40"],
        ...["--exec", `wait ${TIMEOUT_MS * 2}; quit`],
        ...[editor.dir, `${join(editor.dir, file)}:${at}`],
      ],
      {
        env: {
          ...process.env,
          TTT_CONFIG_DIR: editor.config,
          TTT_LISTEN_PORT: String(editor.port),
        },
        stdio: "ignore",
      },
    );
    await editor.until(() => editor.run("wait 0"), "ttt did not start");
    return editor;
  }

  async run(script) {
    try {
      const response = await fetch(`http://127.0.0.1:${this.port}/exec`, {
        method: "POST",
        body: script,
        signal: AbortSignal.timeout(20000),
      });
      return response.ok;
    } catch {
      return false;
    }
  }

  async state() {
    const path = join(this.config, "state.json");
    expect(await this.run(`debug ${path}`)).toBe(true);
    return readJSON(path);
  }

  async screen() {
    const path = join(this.config, "screen.txt");
    expect(await this.run(`screenshot ${path}`)).toBe(true);
    return readFileSync(path, "utf8");
  }

  async shows(text) {
    const found = await this.run(
      `wait-for ${JSON.stringify(text)} timeout=2000`,
    );
    if (!found) this.lastScreen = await this.screen();
    return found;
  }

  async type(text) {
    for (const [i, line] of text.split("\n").entries()) {
      if (i > 0) expect(await this.run("key enter")).toBe(true);
      if (line) {
        expect(await this.run(`type "${line}"`)).toBe(true);
      }
    }
  }

  // Servers answer with nothing while they load the project, so a request is
  // repeated until its result appears.
  async until(attempt, failure) {
    const deadline = Date.now() + TIMEOUT_MS;
    while (Date.now() < deadline) {
      if (await attempt()) return;
      await sleep(250);
    }
    const log = join(this.config, "ttt.log");
    const tail = existsSync(log)
      ? readFileSync(log, "utf8").split("\n").slice(-30).join("\n")
      : "";
    throw new Error(`${failure}\n${this.lastScreen ?? ""}\n${tail}`);
  }

  async close() {
    if (this.process.exitCode === null) {
      const exited = new Promise((done) => this.process.once("exit", done));
      await this.run("quit");
      const forced = setTimeout(() => this.process.kill("SIGKILL"), 5000);
      await exited;
      clearTimeout(forced);
    }
    cleanupDir(this.dir);
    cleanupDir(this.config);
  }
}

async function showOnRequest(editor, command, expected) {
  await editor.until(async () => {
    await editor.run(`exec "${command}"`);
    if (await editor.shows(expected)) return true;
    await editor.run("key escape");
    return false;
  }, `${command} never showed: ${expected}`);
}

async function typeUntilShown(editor, character, expected) {
  await editor.until(async () => {
    await editor.type(character);
    if (await editor.shows(expected)) return true;
    await editor.run("key escape; key backspace");
    return false;
  }, `typing never showed: ${expected}`);
}

const checks = {
  diagnostic: (editor, { expect }) =>
    showOnRequest(editor, "Show Hover", expect),

  hover: (editor, { expect }) => showOnRequest(editor, "Show Hover", expect),

  async completion(editor, { type, expect: expected }) {
    await editor.type(type.slice(0, -1));
    await typeUntilShown(editor, type.at(-1), expected);
  },

  async import(editor, { file, type, accept, expect: expected }) {
    await editor.type(type.slice(0, -1));
    await typeUntilShown(editor, type.at(-1), accept);
    await editor.run("key tab");
    await editor.until(
      async () => (await editor.screen()).includes(expected),
      `accepting ${accept} never showed: ${expected}`,
    );
    await editor.until(async () => {
      await editor.run("key ctrl+s");
      const saved = readFileSync(join(editor.dir, file), "utf8");
      return (
        saved.includes(expected) &&
        saved.replace(expected, "").includes(accept)
      );
    }, `accepting ${accept} never added: ${expected}`);
  },

  async signature(editor, { type, expect: expected }) {
    await editor.type(type.slice(0, -1));
    await editor.run("key escape");
    await typeUntilShown(editor, type.at(-1), expected);
  },

  async definition(editor, { expect: expected }) {
    await editor.until(async () => {
      await editor.run('exec "Go to Definition"');
      await sleep(500);
      const { cursor } = await editor.state();
      return `${cursor.line + 1}:${cursor.col + 1}` === expected;
    }, `Go to Definition never reached ${expected}`);
  },
};

describe("real language servers", () => {
  let editor;

  afterEach(async () => {
    await editor?.close();
    editor = null;
  });

  for (const language of languages) {
    describe(language, () => {
      const missing = missingServers(language);
      if (missing.length > 0 && only) {
        it("has its language server installed", () => {
          throw new Error(`missing ${missing.join(", ")}`);
        });
        return;
      }

      for (const testCase of readJSON(LSP_DIR, language, "cases.json")) {
        it.skipIf(missing.length > 0)(
          `${testCase.check}: ${testCase.expect}`,
          { timeout: TIMEOUT_MS * 2 },
          async () => {
            editor = await Editor.open(language, testCase.file, testCase.at);
            if (testCase.check !== "definition") {
              expect(await editor.screen()).not.toContain(testCase.expect);
            }
            await checks[testCase.check](editor, testCase);
          },
        );
      }
    });
  }
});
