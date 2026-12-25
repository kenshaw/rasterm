package rasterm

import (
	"os"
	"syscall"
	"unsafe"
)

// openPtyFiles opens a pseudo-terminal, and returns its master and slave sides.
func openPtyFiles() (*os.File, *os.File, error) {
	ptm, err := os.OpenFile("/dev/ptm", os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	defer ptm.Close()
	// struct ptmget of sys/tty.h. The kernel opens both sides
	var get struct {
		master, slave         int32
		masterName, slaveName [16]byte
	}
	// PTMGET is _IOR('t', 1, struct ptmget), and x/sys does not have it
	const ptmget = 0x40287401
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptm.Fd(), ptmget, uintptr(unsafe.Pointer(&get))); errno != 0 {
		return nil, nil, errno
	}
	return os.NewFile(uintptr(get.master), "pty"), os.NewFile(uintptr(get.slave), "tty"), nil
}
