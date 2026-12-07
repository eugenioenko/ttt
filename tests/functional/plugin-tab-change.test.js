import { describe, it, expect, afterEach } from "vitest";
import * as tui from "./tui.js";
import { createTempDir, createTempFile, cleanupDir } from "./helpers.js";
import { writeFileSync } from "node:fs";
import { join } from "node:path";

let dir;

afterEach(() => {
  tui.kill();
  if (dir) cleanupDir(dir);
});

describe("tab.change plugin event", () => {
  it("identifies plugin and terminal tabs by their keys", () => {
    dir = createTempDir();
    const file = createTempFile(dir, "test.txt", "hello\n");
    const plugin = join(dir, "probe.lua");
    writeFileSync(plugin, `
      local ttt = require("ttt")
      local term = require("ttt.terminal")
      local terminal
      require("ttt.events").on("tab.change", function(value)
        local shown = value
        if terminal and value == "terminal:" .. terminal then shown = "spawned terminal" end
        ttt.set_status_item("left", "tab", "<" .. shown:sub(-24) .. ">", { priority = 10 })
      end)
      local function open(config)
        config.render = function(panel) panel:label("rows") end
        ttt.open_tab(config)
      end
      ttt.register({ commands = {
        { id = "probe.id", title = "Probe ID Tab", handler = function() open({ id = "users", title = "Users" }) end },
        { id = "probe.title", title = "Probe Title Tab", handler = function() open({ title = "Orders" }) end },
        { id = "probe.terminal", title = "Probe Terminal Tab", handler = function()
            terminal = term.spawn({ location = "editor" })
          end },
      } })
    `);

    tui.start("--plugin", plugin, file);
    tui.waitFor("test.txt>");
    tui.exec("Probe ID Tab");
    tui.waitFor("<plugin:probe:users>");
    tui.exec("Probe Title Tab");
    tui.waitFor("<Orders>");
    tui.exec("Probe Terminal Tab");
    tui.waitFor("<spawned terminal>");
    tui.exec("Probe ID Tab");
    tui.waitFor("<plugin:probe:users>");
    const s = tui.snapshot();
    const { snapshots } = tui.run();

    expect(snapshots[s]).toContain("<plugin:probe:users>");
  });

  it("identifies read-only tabs in tab and cursor events", () => {
    dir = createTempDir();
    const plugin = join(dir, "probe.lua");
    writeFileSync(plugin, `
      local ttt = require("ttt")
      local events = require("ttt.events")
      events.on("tab.change", function(value)
        ttt.set_status_item("left", "tab", "tab[" .. value .. "]", { priority = 10 })
      end)
      events.on("cursor.change", function(value)
        ttt.set_status_item("left", "cursor", "cursor[" .. value .. "]", { priority = 11 })
      end)
      ttt.register({ commands = {
        { id = "probe.readonly", title = "Probe Readonly", handler = function()
          ttt.open_readonly("MyRO", {"alpha", "beta"})
        end },
        { id = "probe.other", title = "Probe Other", handler = function()
          ttt.open_readonly("OtherRO", {"gamma"}, "shared.go")
        end },
        { id = "probe.shared", title = "Probe Shared Path", handler = function()
          ttt.open_readonly("SharedRO", {"delta"}, "shared.go")
        end },
      } })
    `);

    tui.start("--plugin", plugin, createTempFile(dir, "test.txt", "hello\n"));
    tui.exec("Probe Readonly");
    tui.waitFor("tab[MyRO]");
    tui.waitFor("cursor[MyRO]");
    tui.press("down");
    const first = tui.snapshot();
    tui.exec("Probe Other");
    tui.waitFor("tab[OtherRO]");
    tui.waitFor("cursor[OtherRO]");
    tui.exec("Probe Shared Path");
    tui.waitFor("tab[SharedRO]");
    tui.waitFor("cursor[SharedRO]");
    tui.exec("Probe Readonly");
    tui.waitFor("tab[MyRO]");
    tui.waitFor("cursor[MyRO]");
    const again = tui.snapshot();
    const { snapshots } = tui.run();
    for (const index of [first, again]) {
      expect(snapshots[index]).toContain("tab[MyRO]");
      expect(snapshots[index]).toContain("cursor[MyRO]");
    }
  });

  it("distinguishes a read-only title from an identical file event value", () => {
    dir = createTempDir();
    const file = createTempFile(dir, "same.txt", "hello\n");
    const plugin = join(dir, "probe.lua");
    writeFileSync(plugin, `
      local ttt = require("ttt")
      local events = require("ttt.events")
      local path = ${JSON.stringify(file)}
      local tabs, cursors = 0, 0
      local function show()
        ttt.set_status_item("left", "counts", "events[" .. tabs .. ":" .. cursors .. "]", { priority = 10 })
      end
      events.on("tab.change", function(value)
        assert(value == path, "unexpected tab event payload: " .. value)
        tabs = tabs + 1
        show()
      end)
      events.on("cursor.change", function(value)
        assert(value == path, "unexpected cursor event payload: " .. value)
        cursors = cursors + 1
        show()
      end)
      ttt.register({ commands = {
        { id = "probe.reset", title = "Reset Counts", handler = function() tabs, cursors = 0, 0; show() end },
        { id = "probe.readonly", title = "Matching Readonly", handler = function()
          ttt.open_readonly(path, {"hello", ""}, "syntax.txt")
        end },
        { id = "probe.file", title = "Original File", handler = function() ttt.open_file(path) end },
      } })
    `);
    tui.start("--plugin", plugin, file);
    tui.exec("Reset Counts");
    tui.exec("Matching Readonly");
    const readonly = tui.snapshot();
    tui.exec("Original File");
    const original = tui.snapshot();
    const { snapshots } = tui.run();
    expect(snapshots[readonly]).toContain("events[1:1]");
    expect(snapshots[original]).toContain("events[2:2]");
  });

  it("reports terminals in both places with terminal.change", () => {
    dir = createTempDir();
    const plugin = join(dir, "probe.lua");
    writeFileSync(plugin, `
      local ttt = require("ttt")
      local term = require("ttt.terminal")
      local places = {}
      require("ttt.events").on("terminal.change", function(id)
        local shown = id == "" and "none" or places[id] or "unknown"
        ttt.set_status_item("left", "terminal", "<" .. shown .. ">", { priority = 10 })
      end)
      local function open(location)
        return function() places[term.spawn({ location = location })] = location end
      end
      ttt.register({ commands = {
        { id = "probe.editor", title = "Probe Editor", handler = open("editor") },
        { id = "probe.panel", title = "Probe Panel", handler = open("panel") },
      } })
    `);

    tui.start("--plugin", plugin, createTempFile(dir, "test.txt", "hello\n"));
    tui.exec("Probe Panel");
    tui.waitFor("<panel>");
    tui.exec("Probe Editor");
    tui.waitFor("<editor>");
    tui.exec("View: Close All Tabs");
    tui.waitFor("<none>");
    const s = tui.snapshot();
    const { snapshots } = tui.run();

    expect(snapshots[s]).toContain("<none>");
  });
});
