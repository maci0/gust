//go:build !linux

package cppcompile

import (
	"errors"
	"os"
)

func terminalColumns(*os.File) int { return 0 }

func openTerminal(int) (*os.File, func() []byte, error) {
	return nil, nil, errors.New("terminal output is not supported")
}
