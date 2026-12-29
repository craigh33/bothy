package workspace

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func directoryIdentity(path string) (string, error) {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d:%d", stat.Ino, stat.Btim.Sec, stat.Btim.Nsec), nil
}
