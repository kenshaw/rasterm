package rasterm

import (
	"os"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// openPtyFiles opens a pseudo-terminal, and returns its master and slave sides.
func openPtyFiles() (*os.File, *os.File, error) {
	fd, _, errno := syscall.Syscall(unix.SYS_POSIX_OPENPT, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0, 0)
	if errno != 0 {
		return nil, nil, errno
	}
	master := os.NewFile(fd, "pty")
	n, err := unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}
