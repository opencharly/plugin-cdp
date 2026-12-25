# plugin-cdp — agent rules

> The org rulebook is the umbrella [`AGENTS.md`](https://github.com/opencharly/opencharly/blob/main/AGENTS.md)
> (opencharly/opencharly). It governs this repo. This file adds the rules only this repo has; read
> the org rulebook first. The D-numbers are rows of the umbrella's
> [`DESIGN.md`](https://github.com/opencharly/opencharly/blob/main/DESIGN.md).

## C0 for this repo

- `/charly-internals:plugin` — before any change to the verb or its manifest.
- `/charly-internals:go` — before any change to Go code or to `schema/cdp.cue`.
- `/charly-check:check` — before a check is written or run.

## A check leaves the browser as it was

*Enforces: C3 (D-VERB-1).* **When:** you add a call to the browser. **Do:** load a page only with the function `load` in
`browser.go`, which opens it in a browser context of the check's own, and only read from a tab that was open before.
**Done when:** `TestTheBrowserIsObservedAndNotChanged` passes: the site sees no cookie of the open tab, and
afterwards the same tab is open alone.

## A page is read when it is ready

*Enforces: C5 (D-LAW-5).* **When:** you change when a page is read. **Do:** wait for an event of the browser,
never for a time. The event is `networkAlmostIdle`: the event `load` comes before the text a page fetches, and
`networkIdle` never comes on a page that keeps a connection open. **Done when:**
`TestTheBrowserIsObservedAndNotChanged` passes; the pages of its site get their text in different ways.

## The gate

Before a push, run the commands of every class the change has, in this repository's root, on a host with
Chromium: without it the tests of a browser are skipped, which `go test -v ./...` shows.

| Change class | Command |
|---|---|
| `schema/cdp.cue` | `go test ./params -update` first: it generates `params/cue_types_gen.go` again |
| Go code or the schema | `go vet ./...`, `golangci-lint run ./...`, `go test -race ./...` |
| A `charly.yml` | `charly box validate` |

## Where things are documented

- `README.md` — what the verb does and how a check uses it.
- `schema/cdp.cue` — the input the verb takes.
