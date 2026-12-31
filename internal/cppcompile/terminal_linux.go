package cppcompile

import (
	"bytes"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

func ioctl(f *os.File, request uintptr, value unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(value)); errno != 0 {
		return errno
	}
	return nil
}

// terminalColumns returns 0 unless the file is a terminal.
func terminalColumns(f *os.File) int {
	var size [4]uint16
	if ioctl(f, syscall.TIOCGWINSZ, unsafe.Pointer(&size)) != nil {
		return 0
	}
	return max(1, int(size[1]))
}

// openTerminal returns a terminal that passes bytes through unchanged. The
// returned function ends the capture and yields what was written.
func openTerminal(columns int) (*os.File, func() []byte, error) {
	main, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var unlock, number int32
	err = ioctl(main, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	if err == nil {
		err = ioctl(main, syscall.TIOCGPTN, unsafe.Pointer(&number))
	}
	var side *os.File
	if err == nil {
		side, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		main.Close()
		return nil, nil, err
	}
	var mode syscall.Termios
	if err = ioctl(side, syscall.TCGETS, unsafe.Pointer(&mode)); err == nil {
		mode.Oflag &^= syscall.OPOST
		err = ioctl(side, syscall.TCSETS, unsafe.Pointer(&mode))
	}
	if err == nil {
		size := [4]uint16{24, uint16(columns)}
		err = ioctl(side, syscall.TIOCSWINSZ, unsafe.Pointer(&size))
	}
	if err != nil {
		side.Close()
		main.Close()
		return nil, nil, err
	}
	var text bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = text.ReadFrom(main) // Ends with EIO once every writer is gone.
	}()
	return side, func() []byte {
		side.Close()
		<-done
		main.Close()
		return text.Bytes()
	}, nil
}
