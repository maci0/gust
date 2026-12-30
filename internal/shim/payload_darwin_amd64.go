//go:build gustshim

package shim

import _ "embed"

//go:embed generated/darwin_amd64
var payload []byte
