import {execFileSync} from "node:child_process";
import {existsSync, mkdtempSync, readFileSync, rmSync} from "node:fs";
import {tmpdir} from "node:os";
import {join, resolve} from "node:path";
import {test, expect} from "vitest";

for (const fail of [true, false]) {
  test(`exec failure diagnostics run only on failure: ${fail}`, () => {
    const dir = mkdtempSync(join(tmpdir(), "ttt-exec-failure-"));
    const state = join(dir, "state.json");
    try {
      let error;
      try {
        execFileSync(resolve(import.meta.dirname, "../../bin/ttt"), [
          "--size", "80x24", "--exec-split-on", "\x1f",
          "--exec", fail ? "type diagnostic-marker\x1fwait-for never-present timeout=40" : "quit",
          "--exec-on-error", `debug "${state}"`, join(dir, "sample.txt"),
        ], {env: {...process.env, TTT_CONFIG_DIR: join(dir, "config")}, stdio: "pipe", timeout: 15000});
      } catch (err) { error = err; }
      expect(error?.status).toBe(fail ? 1 : undefined);
      expect(existsSync(state)).toBe(fail);
      if (fail) {
        expect(String(error.stderr)).toContain("not visible after");
        expect(readFileSync(state, "utf8")).toContain("diagnostic-marker");
      }
    } finally {
      rmSync(dir, {recursive: true, force: true});
    }
  });
}
