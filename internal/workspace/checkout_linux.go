package workspace

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func directoryIdentity(path string) (string, error) {
	var stat unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_INO|unix.STATX_BTIME, &stat)
	if err == nil && stat.Mask&unix.STATX_BTIME != 0 && stat.Mask&unix.STATX_INO != 0 {
		return fmt.Sprintf("%d:%d:%d", stat.Ino, stat.Btime.Sec, stat.Btime.Nsec), nil
	}
	if err != nil && !errors.Is(err, unix.ENOSYS) && !errors.Is(err, unix.EPERM) {
		return "", err
	}
	// Older kernels and some filesystems cannot report directory creation time.
	var basic unix.Stat_t
	if err := unix.Stat(path, &basic); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d", basic.Dev, basic.Ino), nil
}
