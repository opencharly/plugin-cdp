// The `cdp` verb: observe a browser through the DevTools endpoint its stack provides. The fields beside it,
// such as stdout, are spec's, not the verb's (D-VERB-3).
//
// params/cue_types_gen.go is generated from this file; params/params_test.go holds the two together.

package schema

import "github.com/opencharly/spec/schema"

// #CdpCheck — what a check writes under `cdp`: the operation `status`, `tab`, `text` or `screenshot`.
#CdpCheck: schema.#CdpCheck
