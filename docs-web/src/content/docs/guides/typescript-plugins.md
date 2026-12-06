---
title: TypeScript and JSX Plugins
description: Build ordinary Lua plugins from TypeScript and JSX using the experimental template.
---

The experimental [ttt-plugin-ts-template](https://github.com/eugenioenko/ttt-plugin-ts-template)
lets you write plugins in TypeScript and JSX. TypeScriptToLua (TSTL) compiles them
into Lua 5.1; ttt loads the generated plugin through its existing sandbox. Users
installing the output do not need Node.js or TypeScript.

This is a prototype SDK with function components and native ttt widgets. React,
hooks, CSS, browser APIs, and hot module replacement are not included.

## Start a plugin

Create a repository with **Use this template**, or clone the template. With
Node.js 24 and a recent ttt build installed:

```sh
npm ci
npm run build
ttt --plugin dist/init.lua
```

Run **TSX Demo: Show** from the command palette. The demo provides a sidebar
counter, a **Personalize** dialog that saves a greeting, and a dashboard in a
custom editor tab. It demonstrates reusable components, conditional rendering,
lists, callbacks, persistent storage, editor reads, and a native command.

`--plugin` grants the adjacent manifest's declared permissions without prompting.
Use `TTT_CONFIG_DIR` with a temporary directory when testing in isolation.

## Declare the UI

```tsx
import * as ttt from "ttt";
import { h, view } from "../sdk/jsx";

function Greeting({ name }: { name: string }) {
  return <label text={`Hello, ${name}!`} style="bold" />;
}

ttt.register({
  sidebar: {
    title: "Hello",
    render: view(() => (
      <vstack gap={1}>
        <Greeting name="World" />
        <button label="Say hello" on_click={() => ttt.notify("Hello!")} />
      </vstack>
    )),
  },
});
```

Import `h` in TSX files, plus `Fragment` when using `<>...</>`. Widget props use the
same names as the [Lua API](/guides/plugin-authoring/#widget-api), including
`on_click`, `on_change`, and `padding_left`. Containers accept nested widgets;
leaf widgets use their own props: for example, `label` takes `text`, `button`
takes `label`, `progress` takes `value`, and `divider` takes none. Use a JavaScript expression
for escapes, such as `text={"First line\nSecond line"}`.

`view` produces the host's render callback. On each redraw, the adapter evaluates
the components and calls native panel methods. ttt handles layout, clipping,
focus, mouse interaction, and native widget state. There is no browser or DOM.

## Build and develop

```sh
npm run dev
```

Watch mode rebuilds the Lua bundle. Errors and compiler warnings leave the
previous working bundle intact. After a successful build, use **Plugins:
Reload All** in ttt. Reload closes the plugin's surfaces and resets its variables;
persistent storage remains. Rebuilding alone does not reload the running plugin.

The template pins compatible TypeScript and TSTL versions. Its `tsconfig.json`
sets strict typing, the JSX factory, Lua 5.1, and a single-file Lua bundle. Host
modules such as `ttt` remain external; the generated bundle includes the SDK and
required TSTL helpers. Vite is not part of this build.

The prototype keeps SDK source under `sdk/`. `host.d.ts` describes supported
host modules, `widgets.ts` defines widget properties, and `jsx.ts` implements the
adapter. These are a subset of the host API, not a guarantee that every Lua API
already has TypeScript bindings.

## State and interop

Use module variables or closures for state, update them in callbacks, and request
`panel.redraw()` after asynchronous work. Function components receive typed props;
they do not have React hook state. Keep stateful widget order stable. Native list
and tree node IDs preserve item state; JSX `key` reconciliation is not implemented.

The adapter supports fragments, conditional children, and dense arrays such as
`.map()` results. Use `false` for omitted array elements or filter them out; sparse
arrays and arrays containing `undefined` cannot preserve JavaScript length
semantics in Lua.

Native callback row indices and editor positions are **1-based**, while TypeScript
array indexing is **0-based**. Subtract one before indexing a TypeScript array with
a native row number. Use `ttt.text` for terminal display width. The bindings also
distinguish Lua methods from callbacks; preserve their explicit `this` signatures.

Lua treats zero and empty strings as truthy. Use explicit comparisons such as
`count > 0` and `text !== ""` rather than JavaScript truthiness.

The sandbox does not provide Node.js or browser APIs. Arbitrary npm packages are
not automatically compatible. Avoid JavaScript `Error` objects because their TSTL
stack formatting expects Lua's unavailable debug library; use Lua `error(message)`
and `pcall` at that boundary. See the template's
[architecture notes](https://github.com/eugenioenko/ttt-plugin-ts-template/blob/main/docs/architecture.md)
for the supported surface and limitations.

## Package and test

Change the manifest name, display name, author, and command IDs. Keep only the
[permissions](/guides/plugin-authoring/#permissions-reference) your plugin uses.
Build, then distribute the contents of `dist/`: `init.lua` and `plugin.ttt.json`.
Install those files under `~/.config/ttt/plugins/<manifest-name>/` or a workspace's
`plugins/<manifest-name>/`, and approve the plugin normally. A source checkout
must be built before installation.

```sh
npm run check
TTT_BIN=/absolute/path/to/ttt/bin/ttt npm test
```

The template tests compile TSX and execute the Lua in ttt's actual sandbox with
isolated configurations. They verify JSX composition, method receivers, callback
arguments, sidebar interaction, dialog save/cancel, and custom tabs. See
[Testing Plugins](/guides/plugin-testing/) for the host harness.

## A larger example

The separate [PR Review TS plugin](https://github.com/eugenioenko/ttt-plugins/tree/f79e527b94e30c6e3e4e7ce2e2d661330de3420c/pr-review-ts)
uses the same adapter for a GitHub sidebar, native diffs, review and merge dialogs,
comment threads, CI tabs, and a commit timeline. Its source separates asynchronous
GitHub operations from JSX components. Its fake-GitHub tests exercise reviews,
merges, stale commit checks, polling, replies, and thread resolution.

The original Lua `pr-review` remains available. The TypeScript edition has its own
plugin ID, command IDs, panels, tabs, and storage, so both can be installed together.
