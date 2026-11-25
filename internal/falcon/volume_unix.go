//go:build !windows

package falcon

import (
	"fmt"
	"os"
	"syscall"
)

// volumeOf names the drive an existing folder is on.
func volumeOf(dir string) (string, bool) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprint(stat.Dev), true
}
