package falcon

// A destination's folders: the <date> placeholder in the final folder, and
// whether staging and final are on one drive.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// datePlaceholder in a final folder stands for the day (YYYY-MM-DD, this PC's
// time) the torrent was added to qBittorrent, matching the Pi's dated folders.
const datePlaceholder = "<date>"

// finalFolder is the final folder for a torrent added at added.
func (d Destination) finalFolder(added time.Time) (string, error) {
	if !strings.Contains(d.Final, datePlaceholder) {
		return d.Final, nil
	}
	if added.IsZero() {
		return "", errors.New("qBittorrent hasn't said when this torrent was added, " +
			"which the final folder's " + datePlaceholder + " needs")
	}
	return strings.ReplaceAll(d.Final, datePlaceholder, added.Local().Format(time.DateOnly)), nil
}

// fixedFinal is the part of the final folder that's the same for every torrent:
// all of it, or the folders above the first one with a placeholder.
func (d Destination) fixedFinal() string {
	before, _, found := strings.Cut(d.Final, datePlaceholder)
	if !found {
		return d.Final
	}
	// the x stands in for the rest of the placeholder's folder name
	return filepath.Dir(before + "x")
}

// crossVolume reports that staging and final are on different drives, where the
// move into final (a rename) fails. False when it can't tell, such as a drive
// that isn't there.
func (d Destination) crossVolume() bool {
	staging, ok := volumeOf(existingDir(d.Staging))
	if !ok {
		return false
	}
	final, ok := volumeOf(existingDir(d.fixedFinal()))
	return ok && staging != final
}

// existingDir is dir, or the nearest folder above it that exists; "" if none
// does. Falcon creates the missing ones, so they land on that folder's drive.
func existingDir(dir string) string {
	if dir == "" {
		return ""
	}
	dir = filepath.Clean(dir)
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
