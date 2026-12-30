package checkout

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// Identity identifies the directory containing a checkout across configuration edits.
func Identity(file string) (string, error) {
	path := Root(file)
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d:%d", stat.Ino, stat.Btim.Sec, stat.Btim.Nsec), nil
}
