import assert from "node:assert/strict";
import {spawnSync} from "node:child_process";
import {mkdtempSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {test} from "node:test";

const helper = new URL("./retry.js", import.meta.url).href;

function run(body) {
  const dir = mkdtempSync(join(tmpdir(), "ttt-dap-retry-"));
  try {
    const file = join(dir, "retry.test.mjs");
    writeFileSync(file, `import {test} from ${JSON.stringify(helper)};\n${body}`);
    const env = {...process.env};
    delete env.NODE_TEST_CONTEXT;
    const result = spawnSync(process.execPath, ["--test", "--test-reporter=tap", file], {
      encoding: "utf8", timeout: 10000, env,
    });
    assert.ifError(result.error);
    return {status: result.status, output: result.stdout + result.stderr};
  } finally {
    rmSync(dir, {recursive: true, force: true});
  }
}

for (const asyncBody of [false, true]) {
  test(`retries ${asyncBody ? "async" : "sync"} failures after cleanup and stops on success`, () => {
    const {status, output} = run(`
      let attempts = 0;
      test("flaky", ${asyncBody ? "async" : ""} () => {
        const attempt = ++attempts;
        console.log("START " + attempt);
        try {
          ${asyncBody ? "await Promise.resolve();" : ""}
          if (attempt < 3) throw new Error("transient " + attempt);
        } finally { console.log("CLEANUP " + attempt); }
      });
    `);
    assert.equal(status, 0, output);
    assert.deepEqual([...output.matchAll(/# (START|CLEANUP) (\d+)/g)].map(match => match[0]), [
      "# START 1", "# CLEANUP 1", "# START 2", "# CLEANUP 2", "# START 3", "# CLEANUP 3",
    ]);
    assert.match(output, /transient 1/);
    assert.match(output, /transient 2/);
    assert.match(output, /Passed on attempt 3\/3/);
  });
}

test("fails after three attempts and reports the last error", () => {
  const {status, output} = run(`
    let attempts = 0;
    test("unrelated", () => { console.log("OTHER TEST"); });
    test("broken", () => { console.log("START " + ++attempts); throw new Error("failure " + attempts); });
  `);
  assert.equal(status, 1, output);
  assert.equal([...output.matchAll(/# START /g)].length, 3);
  assert.equal([...output.matchAll(/# OTHER TEST/g)].length, 1);
  assert.match(output, /error: 'failure 3'/);
  assert.doesNotMatch(output, /attempt 4/);
});

test("does not rerun a passing test", () => {
  const {status, output} = run('test("passing", () => { console.log("START"); });');
  assert.equal(status, 0, output);
  assert.equal([...output.matchAll(/# START/g)].length, 1);
  assert.doesNotMatch(output, /Retrying/);
});

test("preserves skipped tests without invoking their body", () => {
  const {status, output} = run('test("unsupported", {skip: "adapter does not support attach"}, () => { throw new Error("body ran"); });');
  assert.equal(status, 0, output);
  assert.match(output, /SKIP adapter does not support attach/);
  assert.doesNotMatch(output, /body ran|Retrying/);
});
