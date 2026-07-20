// Package scripts embeds the Lua rate-limiting scripts into the compiled binary.
// This avoids the need to distribute .lua files alongside the binary and ensures
// the scripts are always in sync with the code that calls them.
//
// The embed paths are relative to this file — scripts/lua/ sits two directories
// up from internal/scripts, so we embed from the root via the go:embed directive.
package scripts

import _ "embed"

//go:embed lua/token_bucket.lua
var TokenBucket string

//go:embed lua/sliding_window.lua
var SlidingWindow string
