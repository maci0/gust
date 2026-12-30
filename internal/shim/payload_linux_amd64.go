//go:build gustshim

package shim

import _ "embed"

//go:embed generated/linux_amd64
var payload []byte
