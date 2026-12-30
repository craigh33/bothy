package watch

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
)

// Files tracks the last stable contents of a group of configuration files.
type Files struct {
	paths         []string
	seen, pending [sha256.Size]byte
}

// New samples the initial files, including missing optional overrides.
func New(paths ...string) *Files {
	f := &Files{paths: paths}
	f.seen = f.digest()
	return f
}

// Digest identifies the last accepted state.
func (c *Files) Digest() [sha256.Size]byte { return c.seen }

// Current checks for edits since review, including an in-progress write.
func (c *Files) Current() bool { return c.digest() == c.seen }

func (c *Files) digest() [sha256.Size]byte {
	hash := sha256.New()
	for _, file := range c.paths {
		data, err := os.ReadFile(file)
		if err != nil {
			// The UI and its worker may use different spellings of the same state directory.
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			fmt.Fprintf(hash, "error:%v\x00", err)
			continue
		}
		fmt.Fprintf(hash, "%d:", len(data))
		hash.Write(data)
	}
	var sum [sha256.Size]byte
	hash.Sum(sum[:0])
	return sum
}

// Poll reports a change once, after two consecutive identical samples.
func (c *Files) Poll() bool {
	digest := c.digest()
	if digest != c.pending {
		c.pending = digest
		return false
	}
	if digest == c.seen {
		return false
	}
	c.seen = digest
	return true
}
