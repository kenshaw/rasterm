package rasterm

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openPtyFiles opens a pseudo-terminal, and returns its master and slave sides.
func openPtyFiles() (*os.File, *os.File, error) {
	ptm, err := os.OpenFile("/dev/ptm", os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	defer ptm.Close()
	// struct ptmget of sys/ttycom.h, in the size that TIOCPTMGET gives. The
	// kernel opens both sides
	var get struct {
		master, slave         int32
		masterName, slaveName [16]byte
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptm.Fd(), unix.TIOCPTMGET, uintptr(unsafe.Pointer(&get))); errno != 0 {
		return nil, nil, errno
	}
	return os.NewFile(uintptr(get.master), "pty"), os.NewFile(uintptr(get.slave), "tty"), nil
}
