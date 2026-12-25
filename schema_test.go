package cdp

import (
	"testing"

	"github.com/opencharly/sdk/plugintest"
)

func TestTheSchemaTakesOneOperation(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{"#CdpCheck": {
		`{status: {endpoint: "browser"}}`:                               true,
		`{tab: {endpoint: "browser"}}`:                                  true,
		`{text: {endpoint: "browser", url: "http://127.0.0.1/"}}`:       true,
		`{screenshot: {endpoint: "browser"}}`:                           true,
		`{screenshot: {endpoint: "browser", url: "http://127.0.0.1/"}}`: true,
		`{status: {}}`:                  false,
		`{text: {endpoint: "browser"}}`: false,
		`{tab: {endpoint: "browser", url: "http://127.0.0.1/"}}`:      false,
		`{status: {endpoint: "browser"}, tab: {endpoint: "browser"}}`: false,
		`{status: {endpoint: "browser"}, phase: "ready"}`:             false,
		`{open: {endpoint: "browser", url: "http://127.0.0.1/"}}`:     false,
		`{method: "status"}`:                     false,
		`{cdp: {status: {endpoint: "browser"}}}`: false,
		`{}`:                                     false,
	}})
}

func TestTheVerbNeedsForwardAlone(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{"#CdpAccess": {
		`["forward"]`:         true,
		`["forward", "exec"]`: false,
		`["exec"]`:            false,
		`[]`:                  false,
	}})
}
