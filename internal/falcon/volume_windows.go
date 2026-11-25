package falcon

import (
	"strings"

	"golang.org/x/sys/windows"
)

// volumeOf names the drive (volume mount point) an existing folder is on.
func volumeOf(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(path, &buf[0], uint32(len(buf))); err != nil {
		return "", false
	}
	return strings.ToLower(windows.UTF16ToString(buf)), true
}
