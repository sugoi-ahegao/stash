package falcon

import (
	"crypto/sha1" //nolint:gosec // BitTorrent v1 infohashes are SHA-1
	"encoding/base32"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
)

// magnetName is a magnet link's display name (dn), or its hash.
func magnetName(magnet string) string {
	q := magnet
	if i := strings.Index(q, "?"); i >= 0 {
		q = q[i+1:]
	}
	values, err := url.ParseQuery(q)
	if err != nil {
		return "magnet link"
	}
	if dn := values.Get("dn"); dn != "" {
		return dn
	}
	if xt := values.Get("xt"); xt != "" {
		return xt[strings.LastIndex(xt, ":")+1:]
	}
	return "magnet link"
}

// torrentName reads info.name from a .torrent's bencoding, or "" if it can't.
func torrentName(data []byte) string {
	d := bdecoder{data: data}
	v, ok := d.value(0)
	if !ok {
		return ""
	}
	top, _ := v.(map[string]any)
	info, _ := top["info"].(map[string]any)
	name, _ := info["name"].(string)
	return name
}

// magnetHash is the infohash qBittorrent will know a magnet by (lower-case hex),
// or "" if the link has none it can read. A v2-only link (btmh) is known by its
// SHA-256 cut to 40 characters, as qBittorrent does.
func magnetHash(magnet string) string {
	q := magnet
	if i := strings.Index(q, "?"); i >= 0 {
		q = q[i+1:]
	}
	values, err := url.ParseQuery(q)
	if err != nil {
		return ""
	}
	var v2 string
	for _, xt := range values["xt"] {
		lower := strings.ToLower(xt)
		switch {
		case strings.HasPrefix(lower, "urn:btih:"):
			h := xt[len("urn:btih:"):]
			if len(h) == 40 {
				if _, err := hex.DecodeString(h); err == nil {
					return strings.ToLower(h)
				}
			}
			if len(h) == 32 {
				if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h)); err == nil {
					return hex.EncodeToString(b)
				}
			}
		case strings.HasPrefix(lower, "urn:btmh:1220") && len(lower) >= len("urn:btmh:1220")+40:
			v2 = lower[len("urn:btmh:1220") : len("urn:btmh:1220")+40]
		}
	}
	return v2
}

// torrentHash is a .torrent's v1 infohash (lower-case hex), or "" if it can't
// be read.
func torrentHash(data []byte) string {
	d := bdecoder{data: data}
	if _, ok := d.value(0); !ok || d.infoEnd == 0 {
		return ""
	}
	sum := sha1.Sum(data[d.infoStart:d.infoEnd]) //nolint:gosec // see import
	return hex.EncodeToString(sum[:])
}

// bdecoder is just enough bencoding to read a torrent's name, and where its
// info dictionary is.
type bdecoder struct {
	data               []byte
	pos                int
	infoStart, infoEnd int
}

func (d *bdecoder) value(depth int) (any, bool) {
	if depth > 64 || d.pos >= len(d.data) {
		return nil, false
	}
	switch c := d.data[d.pos]; {
	case c == 'i':
		end := d.find('e')
		if end < 0 {
			return nil, false
		}
		n, err := strconv.ParseInt(string(d.data[d.pos+1:end]), 10, 64)
		d.pos = end + 1
		return n, err == nil
	case c == 'l':
		d.pos++
		var list []any
		for d.pos < len(d.data) && d.data[d.pos] != 'e' {
			v, ok := d.value(depth + 1)
			if !ok {
				return nil, false
			}
			list = append(list, v)
		}
		d.pos++
		return list, d.pos <= len(d.data)
	case c == 'd':
		d.pos++
		dict := map[string]any{}
		for d.pos < len(d.data) && d.data[d.pos] != 'e' {
			k, ok := d.value(depth + 1)
			key, isString := k.(string)
			if !ok || !isString {
				return nil, false
			}
			start := d.pos
			v, ok := d.value(depth + 1)
			if !ok {
				return nil, false
			}
			if depth == 0 && key == "info" {
				d.infoStart, d.infoEnd = start, d.pos
			}
			dict[key] = v
		}
		d.pos++
		return dict, d.pos <= len(d.data)
	case c >= '0' && c <= '9':
		colon := d.find(':')
		if colon < 0 {
			return nil, false
		}
		n, err := strconv.Atoi(string(d.data[d.pos:colon]))
		if err != nil || n < 0 || colon+1+n > len(d.data) {
			return nil, false
		}
		s := string(d.data[colon+1 : colon+1+n])
		d.pos = colon + 1 + n
		return s, true
	}
	return nil, false
}

func (d *bdecoder) find(b byte) int {
	for i := d.pos; i < len(d.data); i++ {
		if d.data[i] == b {
			return i
		}
	}
	return -1
}
