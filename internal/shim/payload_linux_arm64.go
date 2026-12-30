//go:build gustshim

package shim

import _ "embed"

//go:embed generated/linux_arm64
var payload []byte
