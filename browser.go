package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type object = map[string]any

// browser is one connection to a browser. What the check opens in it belongs to a browser context of the
// check's own, which the browser drops with the connection, however that ends (D-VERB-1).
type browser struct {
	conn    *websocket.Conn
	version string
	last    int
	events  []message // the ones that came while a call waited for its reply
}

type message struct {
	ID        int             `json:"id,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ends says whether the message is the event that ends the session.
func (m message) ends(session string) bool {
	var of struct {
		Session string `json:"sessionId"`
	}
	_ = json.Unmarshal(m.Params, &of) // a message of another shape names no session
	return m.Method == "Target.detachedFromTarget" && of.Session == session
}

type target struct {
	ID    string `json:"targetId"`
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// dial connects to the browser at the address, an IP address and a port: the browser refuses any other
// name but localhost. The requests carry no Origin, which it refuses as well.
func dial(ctx context.Context, address string, timeout time.Duration) (*browser, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/json/version", nil)
	if err != nil {
		return nil, err
	}
	reply, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reply.Body.Close() }()
	var about struct {
		Browser string `json:"Browser"`
		Socket  string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(reply.Body).Decode(&about); err != nil || about.Socket == "" {
		return nil, fmt.Errorf("no browser answers at %s: %s", address, reply.Status)
	}
	socket, err := url.Parse(about.Socket)
	if err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, "ws://"+address+socket.Path, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(-1) // a picture has no size known before
	return &browser{conn: conn, version: about.Browser}, nil
}

func (b *browser) close() { _ = b.conn.CloseNow() }

// call asks the browser for one method, in the session of a page or, without one, of the browser. When the
// page closes before the reply, there is none: the browser says only that the session ended.
func (b *browser) call(ctx context.Context, session, method string, params object, result any) error {
	b.last++
	if err := wsjson.Write(ctx, b.conn, object{"id": b.last, "sessionId": session, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		var m message
		if err := wsjson.Read(ctx, b.conn, &m); err != nil {
			return err
		}
		switch {
		case m.ends(session):
			return fmt.Errorf("%s: the page closed", method)
		case m.ID != b.last:
			b.events = append(b.events, m)
		case m.Error != nil:
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		case result == nil:
			return nil
		default:
			return json.Unmarshal(m.Result, result)
		}
	}
}

// wait returns when an event of the session satisfies is, or with an error when the page closes before.
func (b *browser) wait(ctx context.Context, session string, is func(message) bool) error {
	for {
		for _, m := range b.events {
			switch {
			case m.SessionID == session && is(m):
				return nil
			case m.ends(session):
				return errors.New("the page closed")
			}
		}
		b.events = make([]message, 1)
		if err := wsjson.Read(ctx, b.conn, &b.events[0]); err != nil {
			return err
		}
	}
}

// tabs are the open tabs, without the windows of the browser itself.
func (b *browser) tabs(ctx context.Context) ([]target, error) {
	var all struct {
		Targets []target `json:"targetInfos"`
	}
	err := b.call(ctx, "", "Target.getTargets", object{"filter": []object{{"type": "page"}}}, &all)
	return all.Targets, err
}

func (b *browser) attach(ctx context.Context, id string) (session string, err error) {
	var attached struct {
		Session string `json:"sessionId"`
	}
	err = b.call(ctx, "", "Target.attachToTarget", object{"targetId": id, "flatten": true}, &attached)
	return attached.Session, err
}

// shown is a session of the open tab that is on the screen.
func (b *browser) shown(ctx context.Context) (string, error) {
	open, err := b.tabs(ctx)
	if err != nil {
		return "", err
	}
	for _, t := range open {
		session, err := b.attach(ctx, t.ID)
		if err != nil {
			return "", err
		}
		state, err := evaluate(ctx, b, session, "document.visibilityState")
		if err != nil {
			return "", err
		}
		if state == "visible" {
			return session, nil
		}
	}
	return "", errNoTab
}

// load opens the address in a page of the check's own, without the cookies of the open tabs, and returns
// when at most two requests of the page are still open. A page gets much of its text after its `load`
// event, and one that keeps a connection to its server is never without any request.
func (b *browser) load(ctx context.Context, address string) (string, error) {
	var own struct {
		Context string `json:"browserContextId"`
	}
	if err := b.call(ctx, "", "Target.createBrowserContext", object{"disposeOnDetach": true}, &own); err != nil {
		return "", err
	}
	var page target
	if err := b.call(ctx, "", "Target.createTarget", object{"url": "about:blank", "browserContextId": own.Context}, &page); err != nil {
		return "", err
	}
	session, err := b.attach(ctx, page.ID)
	if err != nil {
		return "", err
	}
	if err := b.call(ctx, session, "Page.enable", nil, nil); err != nil {
		return "", err
	}
	if err := b.call(ctx, session, "Page.setLifecycleEventsEnabled", object{"enabled": true}, nil); err != nil {
		return "", err
	}
	var navigated struct {
		Loader string `json:"loaderId"`
		Error  string `json:"errorText"`
	}
	if err := b.call(ctx, session, "Page.navigate", object{"url": address}, &navigated); err != nil {
		return "", err
	}
	if navigated.Error != "" {
		return "", fmt.Errorf("%s: %s", address, navigated.Error)
	}
	return session, b.wait(ctx, session, func(m message) bool {
		var event struct {
			Name   string `json:"name"`
			Loader string `json:"loaderId"`
		}
		return m.Method == "Page.lifecycleEvent" && json.Unmarshal(m.Params, &event) == nil &&
			event.Name == "networkAlmostIdle" && event.Loader == navigated.Loader
	})
}

// evaluate is the text a read-only expression has in the page.
func evaluate(ctx context.Context, b *browser, session, expression string) (string, error) {
	var got struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	err := b.call(ctx, session, "Runtime.evaluate", object{"expression": expression, "returnByValue": true}, &got)
	if err == nil && got.Exception != nil {
		err = errors.New(got.Exception.Text)
	}
	return got.Result.Value, err
}
