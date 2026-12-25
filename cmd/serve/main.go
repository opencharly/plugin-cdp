// Command serve runs the plugin as a process of its own, on the descriptors core hands it (D-PROTO-2).
package main

import (
	cdp "github.com/opencharly/plugin-cdp"
	"github.com/opencharly/spec/transport"
)

func main() { transport.Serve(cdp.NewServer()) }
