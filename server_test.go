package cdp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/opencharly/sdk/plugintest"
	"github.com/opencharly/spec/spec"
)

// site is a web site whose pages get their text in different ways. Its page /open sets a cookie.
func site(t *testing.T) string {
	t.Helper()
	const late = `fetch("/slow").then(r => r.text()).then(t => p.textContent = t)`
	script := map[string]string{
		"/late":   late,
		"/stream": `new EventSource("/events");` + late,
		"/busy":   `for (let i = 0; i < 3; i++) new EventSource("/events?" + i)`,
		"/again":  `(async () => { for (;;) { p.textContent = await (await fetch("/slow")).text() } })()`,
	}
	ended := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			time.Sleep(300 * time.Millisecond) // the server is slow: this is what the page has to wait for
			_, _ = fmt.Fprint(w, "late text")
			return
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			select {
			case <-ended:
			case <-r.Context().Done():
			}
			return
		case "/open":
			http.SetCookie(w, &http.Cookie{Name: "who", Value: "user"})
		}
		_, _ = fmt.Fprintf(w, "<!doctype html><title>A &amp; B</title><body><h1>Hello</h1>cookie=%s<p id=p></p><script>%s</script>", r.Header.Get("Cookie"), script[r.URL.Path])
	}))
	t.Cleanup(func() { close(ended); server.Close() })
	return server.URL
}

// chromium starts a browser that shows the address, and returns the address of its DevTools.
func chromium(t *testing.T, address string) string {
	t.Helper()
	program := ""
	for _, name := range []string{"chromium", "google-chrome", "chromium-browser"} {
		if found, err := exec.LookPath(name); err == nil {
			program = found
			break
		}
	}
	if program == "" {
		t.Skip("this host has no Chromium")
	}
	profile := t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	run := exec.CommandContext(ctx, program, "--headless=new", "--no-first-run", "--user-data-dir="+profile, "--remote-debugging-port=0", "--window-size=800,600", address)
	run.Cancel = func() error { return run.Process.Signal(os.Interrupt) }
	run.WaitDelay = 10 * time.Second
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); _ = run.Wait() })
	var port string
	eventually(t, "the browser listens", func() bool {
		said, _ := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		first, _, whole := strings.Cut(string(said), "\n")
		port = first
		return whole
	})
	return "127.0.0.1:" + port
}

func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within 30 s: %s", what)
		}
	}
}

// at gives a check the endpoint `browser` at this address.
func at(t *testing.T, address string) object {
	t.Helper()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return object{"dial_timeout": "3s", "endpoint": object{"browser": object{"host": host, "port": number, "transport": "tcp"}}}
}

func page(operation, address string) object {
	return object{operation: object{"endpoint": "browser", "url": address}}
}

func TestTheBrowserIsObservedAndNotChanged(t *testing.T) {
	t.Parallel()
	web := site(t)
	browser := at(t, chromium(t, web+"/open"))
	plugin := plugintest.Start(t, "./cmd/serve", plugintest.NewVenue(""))
	check := func(input object) spec.CheckOutput {
		t.Helper()
		seen, failed := plugintest.Check(t.Context(), t, plugin, "cdp", input, browser)
		if failed != "" {
			t.Fatalf("%v: %s", input, failed)
		}
		return seen
	}
	tab := object{"tab": object{"endpoint": "browser"}}
	open := web + "/open\tA & B\n"
	eventually(t, "the open tab is listed", func() bool { return check(tab).Stdout == open })

	if seen := check(object{"status": object{"endpoint": "browser"}}); seen.ExitStatus != 0 || !strings.HasPrefix(seen.Stdout, "Chrome/") {
		t.Errorf("status: observed %+v, want the version", seen)
	}
	for path, want := range map[string]string{
		"/plain": "", "/late": "late text", "/stream": "late text", "/again": "late text",
	} {
		// The site knows the open tab by its cookie, and the page of the check has none.
		if seen := check(page("text", web+path)); seen.ExitStatus != 0 || !slices.Equal(strings.Fields(seen.Stdout), strings.Fields("Hello cookie= "+want)) {
			t.Errorf("text of %s: observed %+v, want Hello, no cookie and %q", path, seen, want)
		}
	}
	for name, input := range map[string]object{"the open tab": {"screenshot": object{"endpoint": "browser"}}, "a page": page("screenshot", web+"/plain")} {
		seen := check(input)
		picture, err := base64.StdEncoding.DecodeString(fmt.Sprint(seen.Observed["data"]))
		if err != nil || seen.ExitStatus != 0 || seen.Observed["media_type"] != "image/png" || !strings.HasPrefix(http.DetectContentType(picture), "image/png") || !strings.HasPrefix(seen.Stdout, "800x") {
			t.Errorf("screenshot of %s: exit status %d, %q, %q, %v; want a picture 800 wide", name, seen.ExitStatus, seen.Stdout, seen.Stderr, err)
		}
	}
	if seen := check(page("text", "http://127.0.0.1:1/")); seen.ExitStatus != 1 || !strings.Contains(seen.Stderr, "net::ERR_") {
		t.Errorf("a page that does not load: observed %+v, want exit status 1 and the browser's reason", seen)
	}
	eventually(t, "only the tab from before is open", func() bool { return check(tab).Stdout == open })
}

func TestABrowserThatDoesNotAnswerIsAResult(t *testing.T) {
	t.Parallel()
	plugin := plugintest.Start(t, "./cmd/serve", plugintest.NewVenue(""))
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := closed.Addr().String()
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	other := strings.TrimPrefix(site(t), "http://")
	for _, address := range []string{nobody, other} {
		for _, operation := range []string{"status", "tab", "screenshot"} {
			seen, failed := plugintest.Check(t.Context(), t, plugin, "cdp", object{operation: object{"endpoint": "browser"}}, at(t, address))
			if failed != "" || seen.ExitStatus != 1 || seen.Stderr == "" {
				t.Errorf("%s at %s: observed %+v, error %q; want exit status 1 and the reason", operation, address, seen, failed)
			}
		}
	}
}

// TestACheckWhoseTimeIsOverSawNothing: a page that keeps three requests open is never ready. The time of the check
// ends while the plugin waits for it, and that is an error, not a page that did not load.
func TestACheckWhoseTimeIsOverSawNothing(t *testing.T) {
	t.Parallel()
	web := site(t)
	b, err := dial(t.Context(), chromium(t, web+"/open"), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	out, err := text(ctx, b, web+"/busy")
	if out, err = seen(ctx, out, err); !errors.Is(err, context.DeadlineExceeded) || out.ExitStatus != 0 || out.Stderr != "" {
		t.Errorf("observed %+v, error %v; want no result and the end of the time", out, err)
	}
}

func TestThePluginAnswersAnErrorWhenNothingWasObserved(t *testing.T) {
	t.Parallel()
	plugin := plugintest.Start(t, "./cmd/serve", plugintest.NewVenue("venue shell does not serve forward"))
	status := object{"status": object{"endpoint": "browser"}}
	udp := at(t, "127.0.0.1:9222")
	udp["endpoint"].(object)["browser"].(object)["transport"] = "udp"
	for name, c := range map[string]struct {
		verb  string
		input object
		with  object
		want  string
	}{
		"no forward":        {"cdp", status, at(t, "127.0.0.1:9222"), "invalid: "},
		"no such endpoint":  {"cdp", status, nil, "invalid: "},
		"a udp endpoint":    {"cdp", status, udp, "invalid: "},
		"another verb":      {"other", status, at(t, "127.0.0.1:9222"), "invalid: "},
		"another operation": {"cdp", object{"open": object{}}, at(t, "127.0.0.1:9222"), "invalid: check input: #CdpCheck: "},
		"another field":     {"cdp", object{"status": object{"endpoint": "browser", "url": "http://a/"}}, at(t, "127.0.0.1:9222"), "invalid: check input: #CdpCheck: "},
	} {
		if seen, failed := plugintest.Check(t.Context(), t, plugin, c.verb, c.input, c.with); !strings.HasPrefix(failed, c.want) {
			t.Errorf("%s: observed %+v, error %q, want %q", name, seen, failed, c.want)
		}
	}
}

// TestTheTabThatIsShown: a browser with several tabs shows one, and the others are hidden.
func TestTheTabThatIsShown(t *testing.T) {
	t.Parallel()
	address := chromium(t, site(t)+"/open")
	b, err := dial(t.Context(), address, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	var tabs []target
	eventually(t, "the browser has its first tab", func() bool {
		tabs, err = b.tabs(t.Context())
		return err == nil && len(tabs) == 1
	})
	first := tabs[0].ID
	var second target
	if err := b.call(t.Context(), "", "Target.createTarget", object{"url": "data:text/html,<title>second</title>"}, &second); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first, second.ID, first} {
		if err := b.call(t.Context(), "", "Target.activateTarget", object{"targetId": id}, nil); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the tab that was activated is the one shown", func() bool {
			session, err := b.shown(t.Context())
			if err != nil {
				return false
			}
			var is struct {
				Target target `json:"targetInfo"`
			}
			return b.call(t.Context(), session, "Target.getTargetInfo", nil, &is) == nil && is.Target.ID == id
		})
	}
	for _, id := range []string{first, second.ID} {
		if err := b.call(t.Context(), "", "Target.closeTarget", object{"targetId": id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if session, err := b.shown(t.Context()); err == nil {
		t.Errorf("a browser without a tab shows %q", session)
	}
}

// TestATabThatCloses: the browser does not answer a call whose tab closes in the same moment. It says only that the
// session ended. A call to that tab and a wait for its events end then, and a call to another tab does not.
func TestATabThatCloses(t *testing.T) {
	t.Parallel()
	b, err := dial(t.Context(), chromium(t, site(t)+"/open"), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	open := func() (id, session string) {
		var tab target
		if err := b.call(t.Context(), "", "Target.createTarget", object{"url": "about:blank"}, &tab); err != nil {
			t.Fatal(err)
		}
		session, err := b.attach(t.Context(), tab.ID)
		if err != nil {
			t.Fatal(err)
		}
		return tab.ID, session
	}
	const state = "document.visibilityState"
	_, other := open()
	for what, ask := range map[string]func(context.Context, string) error{
		"a call": func(ctx context.Context, session string) error {
			_, err := evaluate(ctx, b, session, state)
			return err
		},
		"a wait": func(ctx context.Context, session string) error {
			return b.wait(ctx, session, func(message) bool { return false })
		},
	} {
		for round := range 40 {
			id, session := open()
			if err := b.call(t.Context(), "", "Target.closeTarget", object{"targetId": id}, nil); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			err := ask(ctx, session)
			cancel()
			if err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("round %d: %s of a closed tab ended with %v, want an error at once", round, what, err)
			}
			if _, err := evaluate(t.Context(), b, other, state); err != nil {
				t.Fatalf("round %d: the call to the tab that is still open ended with %v", round, err)
			}
		}
	}
}
