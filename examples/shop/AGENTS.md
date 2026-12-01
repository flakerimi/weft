# AGENTS.md

shop is a Weft app: Go serves the API (a `warp.App`, from `github.com/flakerimi/weft/warp`, with a list of modules) and the pages the build writes, in one binary. Weft is unpacked in `.weft/`, which `weft` writes and you do not edit. It is the example app in the Weft repository; run it with `scripts/shop.sh` from the repository's root.

## Commands

```sh
weft dev        # run the app, rebuilding pages and Go as you save
weft build      # build the pages, then the binary
weft gen        # write web/.weft-types/api.ts from the Go types
weft routes     # every route, with its module, name and permission
weft catalog    # the components; weft catalog <Name> for one, --find <word> to search
weft check      # Weft's lint rules, the type check and go vet
weft unpack     # unpack .weft/ alone, as in a fresh clone before go test
go test -tags dev ./...   # the Go tests
pnpm test       # the web tests (test/*.test.ts, Node's test runner)
pnpm lint       # Weft's lint rules over web/; each finding names what to use instead
pnpm typecheck  # check the Vue files against the generated client
```

In a fresh clone `.weft/` is missing, and the Go module it holds with it: run `weft unpack` (or any of `weft dev`, `weft build`, `weft gen`) before `go test`. The web tests and the type check also need the generated client, so run `weft gen` before them. Go commands need `-tags dev` until the first `weft build`: without it `dist.go` embeds `web/dist`, which does not exist yet.

## Layout

| Path | What it is |
| --- | --- |
| `main.go`, `dist.go`, `dist_dev.go` | The server. `main.go` makes the `warp.App`, imports the SQLite driver and serves it; `dist.go` embeds `web/dist`; with `-tags dev` `dist_dev.go` embeds nothing |
| `app/modules.go` | The one list of the app's modules: `middleware`, `data`, `mail`, `events`, `storage`, `auth`, `live`, `products` |
| `app/products/` | The products: the model, its six routes through `data.Resource`, and the story test |
| `.env`, `.env.sample` | The settings; `.env` is not committed, `.env.sample` is and says what each one is |
| `eslint.config.js`, `.mcp.json` | Weft's lint rules for your editor and `weft check`, and the MCP server (`weft mcp`) a client such as Claude Code starts |
| `web/pages/` | One page per `.vue` file; its path is the route. `products/[id].vue` is built once and served for every id |
| `web/components/` | The islands (`LoginForm`, `SetupForm`, `RegisterForm`, `ForgotForm`, `PasswordForm`, `AccountPanel`, `UsersPanel`, `ProductsTable`, `ProductsActivity`, `ProductView`, `SessionBar`), `ActivityLine`, the live chart `ProductsActivity` draws, and `ShopHeader` |
| `web/answers.ts` | Plain rules with no Vue: `formProblem` and `productId`; a page's `catch` calls `sessionEnded()` from `@weft/ui` on a 401. Who is signed in is `useSession()` from `@weft/ui`, and `Guard` and `perm` show by permission |
| `web/session-check.ts` | Fails the type check when the generated `Me` stops fitting `@weft/ui`'s `SessionUser` |
| `test/` | `answers.test.ts` (Node's test runner, `pnpm test`), and `browser.mjs`, the browser test `cmd/weft/shop_test.go` runs |
| `web/.weft-types/api.ts` | The typed client `weft gen` writes; every call to the server goes through it |

## Rules

- Call the server only through `api` from `web/.weft-types/api.ts`; never write `fetch` or a URL under `/api`.
- Use a Weft component wherever one exists: never write a raw `<button>`, `<input>`, `<select>` or `<dialog>`.
- Before you write markup, run `weft catalog` for the list of components, then `weft catalog <Name>` for each one you use. Never read `.weft/catalog/components.json` whole: it is too large.
- Every component is `<script setup vapor lang="ts">`. Never use the Options API, `getCurrentInstance` or VNode render functions, nor another UI library.
- Styles use only `--weft-*` tokens, each with a fallback.
- Go: use the standard library and `github.com/flakerimi/weft/warp`; the one other dependency is the database driver.
- Do not edit `.weft/` or `web/.weft-types/`: `weft` writes them.

More for agents: https://weft.base.al/index.md and https://weft.base.al/llms.txt
