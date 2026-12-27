// Package cdp is the `cdp` check verb: it observes a browser through the Chrome DevTools Protocol,
// whether it answers, its open tabs, the text of a page or a picture of it. Core compares what it saw
// with what the check expects (D-ROLE-5).
//
// One server serves it in both places a plugin runs: core calls NewServer in its own process for
// the copy its binary carries, and cmd/serve starts the same server as a process of its own
// (D-CORE-4, D-PROTO-3).
package cdp

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"strings"

	"github.com/opencharly/plugin-cdp/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/callerror"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

//go:embed cue.mod schema
var schema embed.FS

// NewServer is the plugin's method-table server.
func NewServer() pb.CharlyServer {
	return sdk.NewVerbServer("github.com/opencharly/plugin-cdp", schema, "schema", "cdp", observe)
}

func observe(ctx context.Context, check *sdk.VerbCheck, in params.CdpCheck) (spec.CheckOutput, error) {
	for operation, input := range in {
		look, known := operations[operation]
		if !known {
			break
		}
		// Each operation takes an endpoint, and some a url: the schema refuses any other field.
		var page params.CdpCheckScreenshot
		raw, err := json.Marshal(input)
		if err == nil {
			err = json.Unmarshal(raw, &page)
		}
		if err != nil {
			return spec.CheckOutput{}, callerror.Errorf("invalid", "the input of cdp: %s", err)
		}
		address, err := reach(ctx, check, page.Endpoint)
		if err != nil {
			return spec.CheckOutput{}, err
		}
		b, err := dial(ctx, address, check.DialTimeout())
		if err != nil {
			return seen(ctx, spec.CheckOutput{}, err)
		}
		defer b.close()
		out, err := look(ctx, b, string(page.Url))
		return seen(ctx, out, err)
	}
	return spec.CheckOutput{}, callerror.Errorf("invalid", "cdp takes the operation status, tab, text or screenshot")
}

var operations = map[string]func(ctx context.Context, b *browser, url string) (spec.CheckOutput, error){
	"status":     status,
	"tab":        tabs,
	"text":       text,
	"screenshot": screenshot,
}

// reach is the address of the endpoint for this process (D-CAP-8, D-VENUE-5).
func reach(ctx context.Context, check *sdk.VerbCheck, name spec.Name) (string, error) {
	endpoint, err := check.Endpoint(name)
	if err != nil {
		return "", err
	}
	if endpoint.Transport != "tcp" {
		return "", callerror.Errorf("invalid", "the endpoint %q is not a tcp endpoint", name)
	}
	return check.Forward(ctx, endpoint.Host, endpoint.Port)
}

// seen makes a result of a browser that does not answer or does not load the page, so that `retry` waits
// for it. A check whose time is over saw nothing.
func seen(ctx context.Context, out spec.CheckOutput, err error) (spec.CheckOutput, error) {
	switch {
	case err == nil:
		return out, nil
	case ctx.Err() != nil:
		return spec.CheckOutput{}, ctx.Err()
	}
	return spec.CheckOutput{ExitStatus: 1, Stderr: err.Error() + "\n"}, nil
}

func status(_ context.Context, b *browser, _ string) (spec.CheckOutput, error) {
	return spec.CheckOutput{Stdout: b.version + "\n"}, nil
}

// tabs puts the open tabs in stdout, one per line: the address, a tab character and the title.
func tabs(ctx context.Context, b *browser, _ string) (spec.CheckOutput, error) {
	open, err := b.tabs(ctx)
	var lines strings.Builder
	for _, t := range open {
		fmt.Fprintf(&lines, "%s\t%s\n", t.URL, strings.Join(strings.Fields(t.Title), " "))
	}
	return spec.CheckOutput{Stdout: lines.String()}, err
}

func text(ctx context.Context, b *browser, url string) (spec.CheckOutput, error) {
	session, err := b.load(ctx, url)
	if err != nil {
		return spec.CheckOutput{}, err
	}
	shown, err := evaluate(ctx, b, session, "document.body ? document.body.innerText : document.documentElement.textContent")
	return spec.CheckOutput{Stdout: shown + "\n"}, err
}

// screenshot puts the size of the picture in stdout and the picture in observed.
func screenshot(ctx context.Context, b *browser, url string) (spec.CheckOutput, error) {
	find := b.shown
	if url != "" {
		find = func(ctx context.Context) (string, error) { return b.load(ctx, url) }
	}
	session, err := find(ctx)
	if err != nil {
		return spec.CheckOutput{}, err
	}
	var picture struct {
		Data []byte `json:"data"`
	}
	if err := b.call(ctx, session, "Page.captureScreenshot", object{"format": "png"}, &picture); err != nil {
		return spec.CheckOutput{}, err
	}
	size, err := png.DecodeConfig(bytes.NewReader(picture.Data))
	if err != nil {
		return spec.CheckOutput{}, fmt.Errorf("the browser sent no picture: %w", err)
	}
	return spec.CheckOutput{
		Stdout:   fmt.Sprintf("%dx%d\n", size.Width, size.Height),
		Observed: spec.Opaque{"media_type": "image/png", "data": picture.Data},
	}, nil
}

var errNoTab = errors.New("no tab of the browser is shown")
