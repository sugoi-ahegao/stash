package falcon

import (
	"fmt"
	"math"
	"strings"
)

// Destination is where a copy lands on this PC: staging while it copies, then a
// rename into final. Both must be on the same drive for the rename to work.
// Final may contain <date> (destination.go).
type Destination struct {
	Name    string `json:"name"`
	Staging string `json:"staging"`
	Final   string `json:"final"`
	// read-only, filled on GET: final is inside one of Stash's library paths,
	// and staging is on another drive than final
	InLibrary   bool `json:"inLibrary"`
	CrossVolume bool `json:"crossVolume"`
}

// Generate is what Stash's scan of an imported torrent generates for its videos,
// only for those files.
type Generate struct {
	Covers   bool `json:"covers"`
	Phashes  bool `json:"phashes"`
	Previews bool `json:"previews"`
	Sprites  bool `json:"sprites"`
}

// allGenerate is Generate when it was never set: everything.
var allGenerate = Generate{Covers: true, Phashes: true, Previews: true, Sprites: true}

// Settings are Falcon's server-side settings. Passwords are write-only through
// the API (see view and merge).
type Settings struct {
	QbitURL         string `json:"qbitUrl"`
	QbitUsername    string `json:"qbitUsername"`
	QbitPassword    string `json:"qbitPassword"`
	QbitPasswordSet bool   `json:"qbitPasswordSet"`

	SavePathBase string `json:"savePathBase"`
	StartStopped bool   `json:"startStopped"`
	PollSeconds  int    `json:"pollSeconds"`

	SSHHost        string `json:"sshHost"`
	SSHPort        int    `json:"sshPort"`
	SSHUser        string `json:"sshUser"`
	SSHPassword    string `json:"sshPassword"`
	SSHPasswordSet bool   `json:"sshPasswordSet"`
	SSHKeyPath     string `json:"sshKeyPath"`
	SSHHostKey     string `json:"sshHostKey"`
	ResetHostKey   bool   `json:"resetHostKey,omitempty"`

	// VideoCheck is the decode check after verifying: off, quick (keyframes)
	// or full.
	VideoCheck string `json:"videoCheck"`
	// CopyParallel is how many copies run at once; the rest queue.
	CopyParallel int `json:"copyParallel"`
	// CopySpeedLimit caps the total SFTP copy speed from the Pi, in MB/s
	// (1024-based), across all copies at once; 0 is unlimited.
	CopySpeedLimit float64 `json:"copySpeedLimit"`

	Destinations []Destination `json:"destinations"`
	// DefaultDestination names the destination every torrent that hasn't
	// finished is planned to unless one is picked for it (plans.go); "" for none.
	DefaultDestination string `json:"defaultDestination"`

	// Generate is filled on GET; nil (never saved) means allGenerate, and a PUT
	// without it keeps the stored one.
	Generate *Generate `json:"generate"`

	// Identify runs Stash's Identify on the scenes each import's scan made; nil
	// (never saved) means on, and a PUT without it keeps the stored one.
	Identify *bool `json:"identify"`
}

// identify is whether imports are identified: the setting, or on if unset.
func (s Settings) identify() bool { return s.Identify == nil || *s.Identify }

// generate is what the scan generates: the setting, or everything if unset.
func (s Settings) generate() Generate {
	if s.Generate == nil {
		return allGenerate
	}
	return *s.Generate
}

func DefaultSettings() Settings {
	return Settings{
		QbitURL:      "http://raspberrypi:8080",
		SavePathBase: "/media/pranav/Seagate/torrents",
		PollSeconds:  30,
		SSHHost:      "raspberrypi",
		SSHPort:      22,
		SSHUser:      "pranav",
		VideoCheck:   VideoCheckFull,
		CopyParallel: 2,
		Destinations: []Destination{},
	}
}

// stored is what goes into the database: no read-only or one-shot fields.
func (s Settings) stored() Settings {
	s.QbitPasswordSet = false
	s.SSHPasswordSet = false
	s.ResetHostKey = false
	for i := range s.Destinations {
		s.Destinations[i].InLibrary = false
		s.Destinations[i].CrossVolume = false
	}
	return s
}

// view is what the API returns: passwords blanked, their *Set flags filled, the
// destinations' read-only fields filled.
func (s Settings) view(inLibrary func(string) bool) Settings {
	s.QbitPasswordSet = s.QbitPassword != ""
	s.QbitPassword = ""
	s.SSHPasswordSet = s.SSHPassword != ""
	s.SSHPassword = ""
	generate := s.generate()
	s.Generate = &generate
	identify := s.identify()
	s.Identify = &identify
	dests := make([]Destination, len(s.Destinations))
	for i, d := range s.Destinations {
		d.InLibrary = inLibrary(d.fixedFinal())
		d.CrossVolume = d.crossVolume()
		dests[i] = d
	}
	s.Destinations = dests
	return s
}

// merge applies settings sent by the API onto the stored ones: blank passwords
// keep the stored ones, and the pinned host key is only cleared by ResetHostKey.
func (s Settings) merge(in Settings) (Settings, error) {
	out := in
	if in.QbitPassword == "" {
		out.QbitPassword = s.QbitPassword
	}
	if in.SSHPassword == "" {
		out.SSHPassword = s.SSHPassword
	}
	if in.Generate == nil {
		out.Generate = s.Generate
	}
	if in.Identify == nil {
		out.Identify = s.Identify
	}
	out.SSHHostKey = s.SSHHostKey
	if in.ResetHostKey || in.SSHHost != s.SSHHost || in.SSHPort != s.SSHPort {
		out.SSHHostKey = ""
	}
	out.ResetHostKey = false
	out.QbitURL = strings.TrimRight(strings.TrimSpace(out.QbitURL), "/")
	out.SavePathBase = strings.TrimRight(strings.TrimSpace(out.SavePathBase), "/")
	if out.PollSeconds < 5 {
		out.PollSeconds = 5
	}
	if out.SSHPort == 0 {
		out.SSHPort = 22
	}
	if out.CopyParallel == 0 {
		out.CopyParallel = DefaultSettings().CopyParallel
	}
	out.CopyParallel = min(max(out.CopyParallel, 1), 6)
	if out.CopySpeedLimit < 0 || math.IsNaN(out.CopySpeedLimit) || math.IsInf(out.CopySpeedLimit, 0) {
		out.CopySpeedLimit = 0
	}
	switch out.VideoCheck {
	case VideoCheckOff, VideoCheckQuick, VideoCheckFull:
	case "":
		out.VideoCheck = VideoCheckFull
	default:
		return s, fmt.Errorf("video check must be off, quick or full, not %q", out.VideoCheck)
	}
	if out.Destinations == nil {
		out.Destinations = []Destination{}
	}
	seen := map[string]bool{}
	for i, d := range out.Destinations {
		d.Name = strings.TrimSpace(d.Name)
		d.Staging = strings.TrimSpace(d.Staging)
		d.Final = strings.TrimSpace(d.Final)
		if d.Name == "" || d.Staging == "" || d.Final == "" {
			return s, fmt.Errorf("destination %d needs a name, a staging folder and a final folder", i+1)
		}
		if strings.Contains(d.Staging, datePlaceholder) {
			return s, fmt.Errorf("destination %q: only the final folder can use %s", d.Name, datePlaceholder)
		}
		if seen[d.Name] {
			return s, fmt.Errorf("two destinations are named %q", d.Name)
		}
		seen[d.Name] = true
		out.Destinations[i] = d
	}
	// a default that names no destination (it was deleted) means no default
	out.DefaultDestination = strings.TrimSpace(out.DefaultDestination)
	if !seen[out.DefaultDestination] {
		out.DefaultDestination = ""
	}
	return out, nil
}

func (s Settings) destination(name string) (Destination, bool) {
	for _, d := range s.Destinations {
		if d.Name == name {
			return d, true
		}
	}
	return Destination{}, false
}
