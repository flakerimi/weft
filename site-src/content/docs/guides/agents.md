---
title: Working with an agent
description: The lint rules of @weft/eslint-plugin and what each message means, weft check with its output and exit statuses, and weft mcp, which gives an agent the component catalogue and the checks over MCP.
side: weft
order: 37
---

On this page you learn how a coding agent, or you, is told when an app goes against one of Weft's rules: the lint rules and their messages, `weft check`, which runs them with the type check and `go vet`, and `weft mcp`, which serves the catalogue and the checks to an agent.

## The rules

An app made with `weft create` has `@weft/eslint-plugin` and this `eslint.config.js`:

```js
import weft from '@weft/eslint-plugin'

export default weft.configs.recommended
```

The rules read the `.vue` and `.ts` files under `web/`, and nothing in `.weft/`, `node_modules/`, `web/dist/` or `web/.weft-types/`. Each message says what to use instead:

| Rule | It reports | Its message |
| --- | --- | --- |
| `weft/no-raw-control` | `<button>`, `<select>`, `<textarea>`, `<dialog>` and `<input>` in a template; `<input type="hidden">` is let through | `<button> is a raw control; use Weft's Button (weft catalog Button).` |
| `weft/no-ui-library` | an import of another UI library, or of a path under one | `element-plus is another UI library; use Weft's components (weft catalog).` |
| `weft/no-device-check` | `navigator.userAgent`, `.platform` and `.maxTouchPoints`, and a name such as `isMobile` being declared | `Do not check the device; use useWeft() for input and surface, and useWidth() for width.` |
| `weft/vapor-only` | `<script setup>` without `vapor`, a component written with `export default`, and an import of `getCurrentInstance`, `h` or `defineComponent` from `vue` | `<script setup> without vapor is not Vapor; write <script setup vapor lang="ts">.` |
| `weft/no-api-fetch` | `fetch` of a path under `/api`, written out | `Call the server through api from web/.weft-types/api.ts, not fetch('/api/products').` |
| `weft/class-list` | more than eight classes written on one element of a page (a warning) | `9 classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own.` |

For `<input>` the component named follows its `type`: `Checkbox`, `RadioGroup`, `InputNumber`, `FileUpload`, `Slider`, `DatePicker`, `InputTime`, and `Input` for any other type or one that is bound.

An editor with ESLint shows the findings as you type, and `pnpm lint` prints them. To turn a rule off for the app, add an entry after Weft's in `eslint.config.js`:

```js
export default [...weft.configs.recommended, { files: ['web/**/*.vue'], rules: { 'weft/class-list': 'off' } }]
```

## weft check

```text
weft check [--json] [path...]
```

Run in an app, it runs Weft's lint rules over `web/`, then the type check (`vue-tsc -p web/tsconfig.json`) and `go vet -tags dev ./...`. It prints a finding a line, sorted by file and line, then a line that counts them:

```text
app/hello/hello.go:14:2: fmt.Printf format %d has arg name of wrong type string (go vet)
web/pages/index.vue:7:9: Type 'string' is not assignable to type 'number'. (TS2322) (typescript)
web/pages/index.vue:12:5: <button> is a raw control; use Weft's Button (weft catalog Button). (weft/no-raw-control)
web/pages/index.vue:20:8: warning: 9 classes on one element; use Weft's layout components (Stack, Grid, Section) or a class of your own. (weft/class-list)
weft check: 3 errors, 1 warning.
```

With nothing found it prints `weft check: no findings.` A file that cannot be parsed is a finding with the rule `syntax`.

With paths, files or folders inside the app, it runs the lint rules over those alone; the type check and `go vet` look at the whole app, so they run only when no path is given. A path outside the app, or a link that leads out of it, is refused.

`--json` prints one document in place of the lines:

```json
{"findings":[{"file":"web/pages/index.vue","line":12,"column":5,"rule":"weft/no-raw-control","severity":"error","message":"<button> is a raw control; use Weft's Button (weft catalog Button)."}],"skipped":[]}
```

| Exit status | Means |
| --- | --- |
| 0 | no error was found; warnings alone do not fail |
| 1 | at least one error was found |
| 2 | it could not check: not in an app, a path refused, or no lint rules |

It installs and unpacks nothing: where the app's packages are not installed it says to run `pnpm install` (after `weft unpack`, in a clone that has no `.weft/`) and exits 2.

A check whose tool is missing is skipped, with a sentence on standard error (and in `skipped`): the type check before `weft gen` has written `web/.weft-types/api.ts`, or `go vet` with no `go` on `PATH`.

An app made before Weft had the rules is told the line to add:

```text
weft check: this app has no @weft/eslint-plugin; add "@weft/eslint-plugin": "workspace:*" to devDependencies in package.json and run pnpm install.
```

That line is enough for `weft check`, which then uses Weft's recommended rules. For an editor and `pnpm lint`, add `"eslint"` beside it, the script `"lint": "eslint web"`, and the `eslint.config.js` above.

## weft mcp

`weft mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server on standard input and output. An agent's client starts it and asks it for the catalogue and the checks, so the agent need not read `.weft/catalog/components.json` or remember to run a command. Its catalogue tools only read the catalogue. `check` runs what `weft check` runs, the app's own ESLint configuration, `vue-tsc` and `go vet`, as you, so let a client use it only in a project whose code you trust; limiting its paths to the app is no sandbox.

An app made with `weft create` has `.mcp.json`, which a client such as Claude Code reads:

```json
{
  "mcpServers": {
    "weft": {
      "command": "weft",
      "args": ["mcp"]
    }
  }
}
```

It has three tools:

| Tool | Takes | Answers |
| --- | --- | --- |
| `catalog_list` | `find`, words a component's name or text must all have (optional) | what `weft catalog` prints, or `weft catalog --find` |
| `catalog_get` | `name`, and `examples` for every example | what `weft catalog <Name>` prints |
| `check` | `paths`, files or folders inside the app (optional) | what `weft check` prints, and the report as `structuredContent` |

What a tool cannot do is its result, marked as an error, with the sentence the command would print: an unknown component, a path outside the app, `check` started outside an app.

It serves the protocol's revision of 2026-07-28, in which every request names its version and none depends on another (`server/discover`, `tools/list`, `tools/call`, `ping`), and it answers the `initialize` handshake of the revisions 2025-11-25, 2025-06-18 and 2025-03-26, for a client that opens with it. A message is one line of JSON, at most 1 MiB; it exits when standard input ends.
