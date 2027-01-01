package app

import (
	"os"
	"testing"
)

func TestLinkDriverDispatch(t *testing.T) {
	original := os.Args[0]
	defer func() { os.Args[0] = original }()
	os.Args[0] = "/shim/gust-link-driver"
	if code := Main(t.Context(), nil, "dev", "unknown"); code != 2 {
		t.Fatal(code)
	}
}
