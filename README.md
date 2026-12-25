# plugin-cdp

The `cdp` check verb: observes a browser through the Chrome DevTools Protocol. It reports whether the
browser answers, its open tabs, the text of a page or a picture of it. Core compares what it saw with what
the check expects.

## What it provides

- `verb:cdp` — takes one of four operations:

| Operation | What the check sees |
|---|---|
| `status` | exit status 0 and the version of the browser in `stdout`, or 1 when no browser answers |
| `tab` | the open tabs in `stdout`, one per line: the address, a tab character and the title |
| `text` | the text that the page at `url` shows, in `stdout` |
| `screenshot` | the size of the picture in `stdout`, such as `1280x720`: of the page at `url`, or without a `url` of the tab that is shown |

Each takes `endpoint`, the name of the endpoint that the stack provides for the browser's DevTools. A `url` is loaded
by the browser, so `127.0.0.1` is the place the browser runs in. A check that names no `exit_status` expects 0.

## Use it

The verb is built into charly, so a check in a candy or a deployment names only the operation:

```yaml
- check: the browser answers
  cdp: {status: {endpoint: browser}}
  retry: {until: 30s}

- check: the browser shows the dashboard
  cdp: {tab: {endpoint: browser}}
  stdout: {contains: "http://127.0.0.1:8080/"}

- check: the dashboard greets its user
  cdp: {text: {endpoint: browser, url: "http://127.0.0.1:8080/"}}
  stdout: {contains: Welcome}

- check: the page on the screen has the size of the screen
  cdp: {screenshot: {endpoint: browser}}
  stdout: {equals: "1920x1080\n"}
```

- A check changes no open tab. Of an open tab it sees the address, the title and the picture, not the text.
- It loads a `url` in a page of its own, which has none of the cookies of the open tabs and is gone when the
  check ends. So it sees a site as a visitor who is not logged in.
- It reads the page when at most two of its requests are still open, so text that arrives after the page has
  loaded is there. A page that keeps more than two requests open is not read, and the check ends with its time.
- A browser that does not answer and a page that does not load are results too: `stderr` says why, and `retry`
  waits for them.
- To click, to type or to open a tab is not a check: write it as the command of a `run:` step.

Full reference: https://opencharly.ai/reference/plugin/github-com-opencharly-plugin-cdp/plugin-cdp/

## OpenCharly

**The hive coding tool for you and your agents.**

- Documentation: https://opencharly.ai
- Development happens in the [opencharly/opencharly](https://github.com/opencharly/opencharly) umbrella: its README is the development setup, its `AGENTS.md` is the rulebook.
- Issues: file them in this repository, through the org issue form.
