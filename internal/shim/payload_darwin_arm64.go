//go:build gustshim

package shim

import _ "embed"

//go:embed generated/darwin_arm64
var payload []byte
