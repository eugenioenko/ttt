import {cpSync, mkdirSync, readFileSync, readdirSync, writeFileSync} from "node:fs";
import {basename, dirname, join} from "node:path";
import {fileURLToPath} from "node:url";
import * as tui from "../../functional/tui.js";

const root = fileURLToPath(new URL("../", import.meta.url));
const selected = JSON.parse(process.env.DAP_CASES || "null");
export const cases = readdirSync(join(root, "cases")).map(entry =>
  JSON.parse(readFileSync(join(root, "cases", entry), "utf8"))).filter(spec => !selected || selected.includes(spec.name));

export function copyTarget(dir, fixture) {
  cpSync(dirname(join(root, fixture.source)), dir, {recursive: true});
  if (fixture.binary) cpSync(join(root, fixture.binary), join(dir, basename(fixture.binary)), {recursive: true});
  return basename(fixture.source);
}

export function startEditor(dir, file, spec, target) {
  const expandTools = value => JSON.parse(JSON.stringify(value), (_, item) => {
    if (typeof item !== "string" || !item.includes("${tools}")) return item;
    if (!process.env.DAP_TOOLS) throw new Error("Set DAP_TOOLS to the installed debugger directory");
    return item.replaceAll("${tools}", process.env.DAP_TOOLS);
  });
  mkdirSync(join(dir, ".ttt"));
  writeFileSync(join(dir, ".ttt/launch.json"), JSON.stringify({configurations: [
    expandTools({type: spec.launch.type, ...target}),
  ]}));
  const config = join(dir, "config");
  mkdirSync(config);
  const settings = expandTools(spec.settings);
  // Setup suggestions can cover output the debugger tests wait for.
  settings.lsp = {...settings.lsp, notifyAvailability: false};
  writeFileSync(join(config, "settings.json"), JSON.stringify(settings));
  const workspace = spec.workspacePath || dir;
  if (spec.watches) writeFileSync(join(config, "state.json"), JSON.stringify({
    watchExpressions: {[JSON.stringify([workspace])]: spec.watches},
  }));
  tui.start(workspace, join(workspace, file));
  if (spec.workspacePath) tui.setCwd(dir);
  tui.setEnv({TTT_CONFIG_DIR: config});
}

export function executionMarker(dir, file) {
  const lines = readFileSync(join(dir, file), "utf8").split("\n").length;
  const width = Math.max(2, String(lines).length);
  return line => `▶${String(line).padStart(width)} `;
}
