package falcon

// The decode check, ported from scripts/video-check: ffmpeg decodes every packet
// of the first video stream and all audio streams to nowhere (-f null -).
// Damage that playback would trip over shows up as decoder errors on stderr, as
// an ffmpeg failure, or as a decode that ends short of the file's duration.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	stashExec "github.com/stashapp/stash/pkg/exec"
)

// Decode check modes (Settings.VideoCheck).
const (
	VideoCheckOff   = "off"
	VideoCheckQuick = "quick" // keyframes only: far less CPU, still reads every byte
	VideoCheckFull  = "full"
)

var videoExts = map[string]bool{".mp4": true, ".m4v": true, ".mkv": true, ".avi": true, ".wmv": true,
	".mov": true, ".webm": true, ".flv": true, ".mpg": true, ".mpeg": true, ".ts": true, ".m2ts": true,
	".3gp": true, ".gif": true}

func isVideo(name string) bool { return videoExts[strings.ToLower(filepath.Ext(name))] }

const (
	// a decode that ends this far short of the expected duration is truncated
	shortTolerance = 0.98
	// stderr lines kept per file; Errors counts all of them
	keepLines = 15
)

// Video check results.
const (
	CheckOK        = "ok"
	CheckFailed    = "failed"    // ffmpeg exited with an error
	CheckTruncated = "truncated" // decoded less than the duration
	CheckErrors    = "errors"    // decoder errors on stderr
)

// VideoCheck is one file's decode check.
type VideoCheck struct {
	Rel      string   `json:"file" db:"rel_path"`
	Mode     string   `json:"mode" db:"mode"`
	Status   string   `json:"status" db:"status"`
	Errors   int      `json:"errors" db:"errors"`
	Lines    []string `json:"lines" db:"-"`
	LinesRaw string   `json:"-" db:"lines"`
	Decoded  float64  `json:"decoded" db:"decoded"`
	Expected float64  `json:"expected" db:"expected"`
	Seconds  float64  `json:"seconds" db:"seconds"`
}

func (v VideoCheck) problem() string {
	switch v.Status {
	case CheckTruncated:
		return fmt.Sprintf("decodes only %.0fs of %.0fs", v.Decoded, v.Expected)
	case CheckFailed:
		return "ffmpeg couldn't decode it"
	case CheckErrors:
		return fmt.Sprintf("%d decoder errors", v.Errors)
	}
	return ""
}

// probeDuration is a file's duration in seconds, or 0 if ffprobe can't tell.
func probeDuration(ctx context.Context, ffprobe, path string) float64 {
	out, err := stashExec.CommandContext(ctx, ffprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", path).Output()
	if err != nil {
		return 0
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return d
}

// checkVideo decodes one file. progress gets the seconds decoded so far.
func checkVideo(ctx context.Context, ffmpeg, ffprobe, path string, quick bool, expected float64,
	progress func(decoded float64)) (VideoCheck, error) {
	result := VideoCheck{Mode: VideoCheckFull, Status: CheckOK, Expected: expected, Lines: []string{}}
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-v", "error", "-progress", "pipe:1"}
	if quick {
		result.Mode = VideoCheckQuick
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, "-i", path, "-map", "0:v:0?", "-map", "0:a?", "-f", "null", "-")

	cmd := stashExec.CommandContext(ctx, ffmpeg, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return result, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return result, err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return result, fmt.Errorf("running ffmpeg: %w", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			result.Errors++
			if len(result.Lines) < keepLines {
				result.Lines = append(result.Lines, line)
			}
		}
		_, _ = io.Copy(io.Discard, stderr)
	}()
	var decoded float64
	haveDecoded := false
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
			if us, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && us >= 0 {
				decoded = float64(us) / 1e6
				haveDecoded = true
				progress(decoded)
			}
		}
	}
	_, _ = io.Copy(io.Discard, stdout)
	wg.Wait()
	runErr := cmd.Wait()
	result.Seconds = time.Since(start).Seconds()
	result.Decoded = decoded
	if ctx.Err() != nil {
		return result, ctx.Err()
	}

	var exitErr interface{ ExitCode() int }
	switch {
	case runErr != nil && !errors.As(runErr, &exitErr):
		return result, fmt.Errorf("running ffmpeg: %w", runErr)
	case runErr != nil:
		result.Status = CheckFailed
	case expected > 0 && (!haveDecoded || decoded < expected*shortTolerance):
		result.Status = CheckTruncated
	case result.Errors > 0:
		result.Status = CheckErrors
	}
	return result, nil
}

// checkVideos decodes the video files among checks (the verified files), under
// localDir. progress gets a fraction of the total duration.
func checkVideos(ctx context.Context, ffmpeg, ffprobe, localDir string, files []fileCheck, quick bool,
	progress func(float64)) ([]VideoCheck, error) {
	type item struct {
		rel, path string
		duration  float64
	}
	var items []item
	var total float64
	for _, f := range files {
		if !isVideo(f.Rel) {
			continue
		}
		p := filepath.Join(localDir, filepath.FromSlash(f.Rel))
		d := probeDuration(ctx, ffprobe, p)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		items = append(items, item{f.Rel, p, d})
		total += d
	}
	var done float64
	results := make([]VideoCheck, 0, len(items))
	for _, it := range items {
		r, err := checkVideo(ctx, ffmpeg, ffprobe, it.path, quick, it.duration, func(decoded float64) {
			if total > 0 {
				progress(min(1, (done+min(decoded, it.duration))/total))
			}
		})
		if err != nil {
			return nil, err
		}
		r.Rel = it.rel
		results = append(results, r)
		done += it.duration
	}
	return results, nil
}

func (v *VideoCheck) encode() {
	data, err := json.Marshal(v.Lines)
	if err != nil {
		data = []byte("[]")
	}
	v.LinesRaw = string(data)
}

func (v *VideoCheck) decode() {
	v.Lines = []string{}
	_ = json.Unmarshal([]byte(v.LinesRaw), &v.Lines)
}
