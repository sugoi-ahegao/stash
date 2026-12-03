// Package falcon sends torrents from the browser to qBittorrent on the Pi, polls it
// for finished ones, and copies the ones Pranav picks to this PC over SFTP, on its own
// runner (runner.go): into a staging folder, then a final folder, then a Stash scan of
// just that.
// It knows nothing of Stash beyond the Stash interface, which internal/manager fills.
package falcon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/stashapp/stash/internal/falcon/match"
	"github.com/stashapp/stash/pkg/logger"
	"golang.org/x/time/rate"
)

// Stash is what Falcon needs from Stash.
type Stash interface {
	// FFmpegPaths are Stash's own ffmpeg and ffprobe; "" when it has none.
	FFmpegPaths() (ffmpeg, ffprobe string)
	// Scan starts a Stash scan of just these paths, generating what gen says
	// for the videos in them, then, with identify, Stash's Identify of just the
	// scenes that scan made.
	Scan(ctx context.Context, paths []string, gen Generate, identify bool) error
	// LibraryPaths are Stash's library folders.
	LibraryPaths() []string
	// MatchLibrary is Stash's scenes, studios and performers, for the search bar.
	MatchLibrary(ctx context.Context) (*match.Library, error)
}

// Service is Falcon. One runs per server.
type Service struct {
	store *Store
	stash Stash
	now   func() time.Time
	// dial is replaceable in tests.
	dial func(ctx context.Context, cfg sshConfig) (sftpClient, string, error)

	mu        sync.Mutex
	qbit      *qbitClient
	qbitKey   string
	torrents  []Torrent
	polledAt  *time.Time
	pollError string
	runs      map[string]*run // copies queued or running, by hash
	queue     []string        // queued copies, oldest first
	limit     int             // copies running at once
	holding   bool            // tests: queued copies wait
	inflight  sync.WaitGroup  // copies queued or running
	// missing counts successful polls in a row that didn't list a torrent
	// Falcon knows (sweep.go)
	missing map[string]int
	pollNow chan struct{}
	// throttle is the copy speed limit, shared by all copies (throttle.go)
	throttle *rate.Limiter

	// copyMu makes starting a copy (by a click, or by a plan) one at a time,
	// so a torrent is never copied twice.
	copyMu sync.Mutex
}

func NewService(store *Store, stash Stash) *Service {
	return &Service{
		store:    store,
		stash:    stash,
		now:      time.Now,
		dial:     dialSFTPClient,
		runs:     map[string]*run{},
		limit:    DefaultSettings().CopyParallel,
		missing:  map[string]int{},
		pollNow:  make(chan struct{}, 1),
		throttle: newThrottle(),
	}
}

// Start marks copies a previous server left running as paused and starts polling.
func (s *Service) Start(ctx context.Context) {
	if err := s.store.PauseUnfinished(ctx); err != nil {
		logger.Errorf("falcon: %v", err)
	}
	if settings, err := s.settings(ctx); err == nil {
		s.setLimit(settings.CopyParallel)
		s.setSpeedLimit(settings.CopySpeedLimit)
	}
	go s.pollLoop(ctx)
}

func (s *Service) settings(ctx context.Context) (Settings, error) {
	return s.store.Settings(ctx)
}

// client returns a qBittorrent client for the current settings, kept between calls
// so its login cookie is reused.
func (s *Service) client(settings Settings) (*qbitClient, error) {
	if settings.QbitURL == "" {
		return nil, errors.New("qBittorrent's URL isn't set in Falcon's settings")
	}
	key := settings.QbitURL + "\x00" + settings.QbitUsername + "\x00" + settings.QbitPassword
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.qbit == nil || s.qbitKey != key {
		s.qbit = newQbitClient(settings.QbitURL, settings.QbitUsername, settings.QbitPassword)
		s.qbitKey = key
	}
	return s.qbit, nil
}

// AddInput is a torrent sent by the extension.
type AddInput struct {
	Magnet       string `json:"magnet"`
	Torrent      []byte `json:"torrent"` // base64 in JSON
	Filename     string `json:"filename"`
	StartStopped *bool  `json:"startStopped"`
}

type AddResult struct {
	Name         string `json:"name"`
	SavePath     string `json:"savePath"`
	StartStopped bool   `json:"startStopped"`
	// Hash is the infohash to plan a copy by; "" if it couldn't be read.
	Hash string `json:"hash"`
	// Destinations are the names a copy can be planned to.
	Destinations []string `json:"destinations"`
	// Planned is the destination it's already planned to (the default), or "".
	Planned string `json:"planned"`
	// AlreadyThere: qBittorrent had it, so nothing was added or planned.
	AlreadyThere bool `json:"alreadyThere"`
}

// Add sends one torrent to qBittorrent, saved under a folder for today's date.
func (s *Service) Add(ctx context.Context, in AddInput) (AddResult, error) {
	var name, hash string
	switch {
	case in.Magnet != "":
		if !strings.HasPrefix(strings.ToLower(in.Magnet), "magnet:") {
			return AddResult{}, errors.New("not a magnet link")
		}
		name = magnetName(in.Magnet)
		hash = magnetHash(in.Magnet)
	case len(in.Torrent) > 0:
		name = torrentName(in.Torrent)
		hash = torrentHash(in.Torrent)
		if name == "" {
			name = strings.TrimSuffix(in.Filename, ".torrent")
		}
	default:
		return AddResult{}, errors.New("send a magnet link or a .torrent file")
	}

	settings, err := s.settings(ctx)
	if err != nil {
		return AddResult{}, err
	}
	client, err := s.client(settings)
	if err != nil {
		return AddResult{}, err
	}
	if have, ok := onPi(ctx, client, hash); ok {
		return AddResult{Name: have.Name, SavePath: have.SavePath, Hash: have.Hash,
			Destinations: []string{}, AlreadyThere: true}, nil
	}
	stopped := settings.StartStopped
	if in.StartStopped != nil {
		stopped = *in.StartStopped
	}
	savePath := path.Join(settings.SavePathBase, s.now().Format("2006-01-02"))
	err = client.Add(ctx, AddRequest{Magnet: in.Magnet, Torrent: in.Torrent, Filename: in.Filename,
		SavePath: savePath, Stopped: stopped})
	if err != nil {
		return AddResult{}, err
	}
	logger.Infof("falcon: added %q to qBittorrent in %s", name, savePath)
	destinations := []string{}
	if hash != "" {
		for _, d := range settings.Destinations {
			destinations = append(destinations, d.Name)
		}
	}
	planned, err := s.planDefault(ctx, settings, hash, name)
	if err != nil {
		logger.Warnf("falcon: planning the default destination for %q: %v", name, err)
	}
	return AddResult{Name: name, SavePath: savePath, StartStopped: stopped, Hash: hash,
		Destinations: destinations, Planned: planned}, nil
}

// onPi is qBittorrent's torrent with this infohash, if it lists one. A list
// that can't be read counts as not there: adding then reports what's wrong.
func onPi(ctx context.Context, client *qbitClient, hash string) (Torrent, bool) {
	if hash == "" {
		return Torrent{}, false
	}
	torrents, err := client.Torrents(ctx)
	if err != nil {
		logger.Debugf("falcon: checking for %s before adding: %v", hash, err)
		return Torrent{}, false
	}
	for _, t := range torrents {
		if strings.EqualFold(t.Hash, hash) || strings.EqualFold(t.HashV1, hash) {
			return t, true
		}
	}
	return Torrent{}, false
}

// --- polling

func (s *Service) pollLoop(ctx context.Context) {
	for {
		if err := s.Poll(ctx); err != nil {
			logger.Debugf("falcon: poll: %v", err)
		}
		wait := 30 * time.Second
		if settings, err := s.settings(ctx); err == nil && settings.PollSeconds > 0 {
			wait = time.Duration(settings.PollSeconds) * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-s.pollNow:
		}
	}
}

// Poll asks qBittorrent for its torrents now, then starts the copies planned
// for any that have finished.
func (s *Service) Poll(ctx context.Context) error {
	listed, err := s.poll(ctx)
	if err != nil {
		return err
	}
	if err := s.sweepMissing(ctx, listed); err != nil {
		logger.Warnf("falcon: %v", err)
	}
	return s.applyPlans(ctx)
}

// poll fetches qBittorrent's torrents; on success it returns them.
func (s *Service) poll(ctx context.Context) ([]Torrent, error) {
	settings, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	var torrents []Torrent
	if settings.QbitUsername == "" && settings.QbitPassword == "" {
		err = errors.New("qBittorrent's login isn't set in Falcon's settings")
	} else {
		var client *qbitClient
		client, err = s.client(settings)
		if err == nil {
			torrents, err = client.Torrents(ctx)
		}
	}
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.polledAt = &now
	if err != nil {
		s.pollError = err.Error()
		return nil, err
	}
	s.pollError = ""
	s.torrents = torrents
	return torrents, nil
}

// TorrentView is a torrent with its copy and its planned copy, if any.
type TorrentView struct {
	Torrent
	Copy *Copy `json:"copy"`
	Plan *Plan `json:"plan"`
}

type TorrentList struct {
	PolledAt  *time.Time `json:"polledAt"`
	PollError string     `json:"pollError"`
	// Copies running, and waiting in Falcon's queue.
	Active   int           `json:"active"`
	Queued   int           `json:"queued"`
	Torrents []TorrentView `json:"torrents"`
}

// Torrents is the last poll's torrents, plus copies whose torrent has since
// left qBittorrent and plans for torrents it doesn't list (yet). Unfinished
// ones come first, newest added first, then finished ones, newest first.
func (s *Service) Torrents(ctx context.Context) (TorrentList, error) {
	copies, err := s.store.Copies(ctx)
	if err != nil {
		return TorrentList{}, err
	}
	plans, err := s.store.Plans(ctx)
	if err != nil {
		return TorrentList{}, err
	}
	planOf := map[string]*Plan{}
	for i := range plans {
		planOf[plans[i].Hash] = &plans[i]
	}
	byHash := map[string]*Copy{}
	for i := range copies {
		c := &copies[i]
		s.withJob(c)
		byHash[c.Hash] = c
	}

	s.mu.Lock()
	list := TorrentList{PolledAt: s.polledAt, PollError: s.pollError, Torrents: []TorrentView{},
		Active: s.activeLocked(), Queued: len(s.queue)}
	for _, t := range s.torrents {
		list.Torrents = append(list.Torrents, TorrentView{Torrent: t, Copy: byHash[t.Hash], Plan: planOf[t.Hash]})
		delete(byHash, t.Hash)
		delete(planOf, t.Hash)
	}
	s.mu.Unlock()

	for hash, p := range planOf {
		if p.Source == PlanNone {
			continue
		}
		list.Torrents = append(list.Torrents, TorrentView{
			Torrent: Torrent{Hash: hash, Name: p.Name, AddedOn: p.CreatedAt, State: "waiting"},
			Copy:    byHash[hash],
			Plan:    p,
		})
		delete(byHash, hash)
	}

	for _, c := range byHash {
		list.Torrents = append(list.Torrents, TorrentView{
			Torrent: Torrent{Hash: c.Hash, Name: c.Name, Size: c.BytesTotal, ContentPath: c.RemotePath,
				CompletedOn: c.CreatedAt, State: "gone", Finished: true, Progress: 1},
			Copy: c,
		})
	}
	sort.SliceStable(list.Torrents, func(i, j int) bool {
		a, b := list.Torrents[i], list.Torrents[j]
		if a.Finished != b.Finished {
			return !a.Finished
		}
		if !a.Finished {
			return a.AddedOn.After(b.AddedOn)
		}
		return a.CompletedOn.After(b.CompletedOn)
	})
	return list, nil
}

func (s *Service) withJob(c *Copy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fillRunLocked(c)
}

func (s *Service) torrent(hash string) (Torrent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.torrents {
		if t.Hash == hash {
			return t, true
		}
	}
	return Torrent{}, false
}

// --- copies

var errNotFound = errors.New("not found")

// StartCopy starts (or resumes) copying a finished torrent to a destination. An
// empty destination resumes with the copy's own.
func (s *Service) StartCopy(ctx context.Context, hash, destination string) (*Copy, error) {
	s.copyMu.Lock()
	defer s.copyMu.Unlock()
	settings, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := s.store.Copy(ctx, hash)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	_, running := s.runs[hash]
	s.mu.Unlock()
	if running {
		s.withJob(existing)
		return existing, nil
	}
	if existing != nil && existing.Status == StatusDone {
		return existing, nil
	}

	if destination == "" && existing != nil {
		destination = existing.Destination
	}
	dest, ok := settings.destination(destination)
	if !ok {
		return nil, fmt.Errorf("no destination named %q in Falcon's settings", destination)
	}

	c := existing
	if c == nil || c.Destination != dest.Name {
		t, ok := s.torrent(hash)
		if ok && !t.Finished {
			return nil, errors.New("this torrent hasn't finished downloading")
		}
		if !ok {
			if c == nil {
				return nil, fmt.Errorf("torrent %s: %w (not a finished torrent in qBittorrent)", hash, errNotFound)
			}
			t = Torrent{Hash: c.Hash, Name: c.Name, Size: c.BytesTotal, ContentPath: c.RemotePath}
		}
		if t.ContentPath == "" {
			return nil, errors.New("qBittorrent didn't say where this torrent's files are")
		}
		item := path.Base(t.ContentPath)
		finalDir, err := dest.finalFolder(t.AddedOn)
		if err != nil {
			return nil, err
		}
		created := time.Time{}
		if c != nil {
			created = c.CreatedAt
		}
		c = &Copy{
			Hash: hash, Name: t.Name, Destination: dest.Name, RemotePath: t.ContentPath,
			StagingPath: filepath.Join(dest.Staging, item), FinalPath: filepath.Join(finalDir, item),
			BytesTotal: t.Size, CreatedAt: created,
		}
	}
	c.Status = StatusQueued
	c.Error = ""
	if err := s.store.PutCopy(ctx, c); err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.enqueueLocked(hash)
	s.mu.Unlock()
	s.withJob(c)
	return c, nil
}

// PauseCopy stops a copy, queued or running; the partial files stay in staging
// for a resume.
func (s *Service) PauseCopy(ctx context.Context, hash string) (*Copy, error) {
	if s.stopRun(hash, 5*time.Second) {
		if err := s.setStatus(ctx, hash, StatusPaused, ""); err != nil {
			return nil, err
		}
	}
	c, err := s.store.Copy(ctx, hash)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("copy of %s: %w", hash, errNotFound)
	}
	s.withJob(c)
	return c, nil
}

// ForgetCopy removes a copy that isn't running. Its files stay where they are.
func (s *Service) ForgetCopy(ctx context.Context, hash string) error {
	s.mu.Lock()
	_, running := s.runs[hash]
	s.mu.Unlock()
	if running {
		return errors.New("pause the copy first")
	}
	return s.store.ForgetCopy(ctx, hash)
}

func (s *Service) setStatus(ctx context.Context, hash, status, errText string) error {
	c, err := s.store.Copy(ctx, hash)
	if err != nil || c == nil {
		return err
	}
	c.Status = status
	c.Error = errText
	return s.store.PutCopy(ctx, c)
}

// runCopy is the job: copy into staging, move into final, scan.
func (s *Service) runCopy(ctx context.Context, hash string, r *run) {
	step := func(_ string, fn func()) { fn() } // names the phases below

	// The store is written with a context of its own, so a cancelled job can still
	// record that it paused.
	store := context.Background()
	c, err := s.store.Copy(store, hash)
	if err != nil || c == nil {
		logger.Errorf("falcon: copy %s: %v", hash, err)
		return
	}
	fail := func(err error) {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			c.Status = StatusPaused
			c.Error = ""
			logger.Infof("falcon: paused copying %q", c.Name)
		} else {
			c.Status = StatusFailed
			c.Error = err.Error()
			logger.Errorf("falcon: copying %q: %v", c.Name, err)
		}
		if err := s.store.PutCopy(store, c); err != nil {
			logger.Errorf("falcon: %v", err)
		}
	}

	c.Status = StatusCopying
	if err := s.store.PutCopy(store, c); err != nil {
		logger.Errorf("falcon: %v", err)
	}

	if _, err := os.Stat(c.FinalPath); err == nil {
		fail(fmt.Errorf("%s already exists in the final folder", c.FinalPath))
		return
	}

	settings, err := s.settings(store)
	if err != nil {
		fail(err)
		return
	}
	client, seenKey, err := s.dial(ctx, settings.ssh())
	if err != nil {
		fail(err)
		return
	}
	defer client.Close()
	if settings.SSHHostKey == "" && seenKey != "" {
		settings.SSHHostKey = seenKey
		if err := s.store.SaveSettings(store, settings); err != nil {
			logger.Errorf("falcon: pinning the host key: %v", err)
		}
	}

	var lastSaved time.Time
	speedAt, speedBytes := time.Now(), c.BytesDone
	startDone := int64(-1)
	wrote := false // whether this run copied any bytes
	track := func(done, total int64) {
		if startDone < 0 {
			startDone = done
		}
		wrote = wrote || done != startDone
		c.BytesDone, c.BytesTotal = done, total
		if now := time.Now(); now.Sub(speedAt) >= time.Second {
			s.mu.Lock()
			r.speed = float64(done-speedBytes) / now.Sub(speedAt).Seconds()
			s.mu.Unlock()
			speedAt, speedBytes = now, done
		}
		if time.Since(lastSaved) > 2*time.Second {
			lastSaved = time.Now()
			if err := s.store.PutCopy(store, c); err != nil {
				logger.Errorf("falcon: %v", err)
			}
		}
	}
	step("Copying from the Pi", func() {
		err = client.CopyTree(withThrottle(ctx, s.throttle), c.RemotePath, filepath.Dir(c.StagingPath), track)
	})
	if err != nil {
		fail(err)
		return
	}

	// Verify: sizes and SHA-256 against the Pi's, before anything moves. A resume
	// that copied nothing keeps the verify it had.
	var checks []fileCheck
	if wrote || !c.Verified {
		c.Verified = false
		c.Status = StatusVerifying
		if err := s.store.PutCopy(store, c); err != nil {
			logger.Errorf("falcon: %v", err)
		}
		started := time.Now()
		step("Verifying…", func() {
			checks, err = verifyTree(ctx, client, c.RemotePath, filepath.Dir(c.StagingPath), func(done, total int64) {
				if total > 0 {
					s.phase(r, float64(done)/float64(total))
				}
			})
		})
		var bad *verifyError
		if errors.As(err, &bad) {
			// Only the bad file goes, so a retry copies just that one again.
			if info, statErr := os.Stat(bad.Local); statErr == nil {
				c.BytesDone = max(0, c.BytesDone-info.Size())
			}
			if rmErr := os.Remove(bad.Local); rmErr != nil && !os.IsNotExist(rmErr) {
				logger.Warnf("falcon: deleting %s: %v", bad.Local, rmErr)
			}
			c.Status = StatusVerifyFailed
			c.Error = bad.Error()
			logger.Errorf("falcon: verifying %q: %v", c.Name, bad)
			if err := s.store.PutCopy(store, c); err != nil {
				logger.Errorf("falcon: %v", err)
			}
			return
		}
		if err != nil {
			fail(err)
			return
		}
		if err := s.store.SaveFileHashes(store, hash, checks); err != nil {
			logger.Errorf("falcon: %v", err)
		}
		c.Verified = true
		logger.Infof("falcon: verified %q (%d files) in %s", c.Name, len(checks), time.Since(started).Round(time.Millisecond))
	} else if checks, err = s.store.FileHashes(store, hash); err != nil {
		fail(err)
		return
	}

	// Decode check of the video files, by Stash's own ffmpeg. A torrent with no
	// video (pictures, documents) skips it and moves as it is.
	switch videos := countVideos(checks); {
	case settings.VideoCheck == VideoCheckOff:
		c.VideoCheck = "off"
	case videos == 0:
		c.VideoCheck = "skipped: no videos"
		logger.Infof("falcon: %q has no videos; video check skipped", c.Name)
	}
	if settings.VideoCheck != VideoCheckOff && countVideos(checks) > 0 {
		ffmpeg, ffprobe := s.stash.FFmpegPaths()
		if ffmpeg == "" || ffprobe == "" {
			fail(errors.New("stash has no ffmpeg and ffprobe set up, so the video check can't run"))
			return
		}
		c.Status = StatusChecking
		if err := s.store.PutCopy(store, c); err != nil {
			logger.Errorf("falcon: %v", err)
		}
		s.phase(r, 0)
		var results []VideoCheck
		started := time.Now()
		step("Checking video…", func() {
			results, err = checkVideos(ctx, ffmpeg, ffprobe, filepath.Dir(c.StagingPath), checks,
				settings.VideoCheck == VideoCheckQuick, func(f float64) { s.phase(r, f) })
		})
		if err != nil {
			fail(err)
			return
		}
		if err := s.store.SaveVideoChecks(store, hash, results); err != nil {
			logger.Errorf("falcon: %v", err)
		}
		logger.Infof("falcon: video check (%s) of %q took %s", settings.VideoCheck, c.Name,
			time.Since(started).Round(time.Millisecond))
		bad := 0
		for _, v := range results {
			if v.Status != CheckOK {
				bad++
			}
		}
		c.VideoCheck = fmt.Sprintf("%d of %d videos ok", len(results)-bad, len(results))
		if bad == 0 {
			c.VideoCheck = fmt.Sprintf("%d videos ok", len(results))
			if len(results) == 1 {
				c.VideoCheck = "1 video ok"
			}
		}
		for _, v := range results {
			if v.Status != CheckOK {
				// Left in staging; the page offers Move anyway or Delete staged copy.
				c.Status = StatusCheckFailed
				c.Error = fmt.Sprintf("%s %s. Its SHA-256 matches the Pi's, so the file is damaged on the Pi too.",
					v.Rel, v.problem())
				logger.Errorf("falcon: video check of %q: %s", c.Name, c.Error)
				if err := s.store.PutCopy(store, c); err != nil {
					logger.Errorf("falcon: %v", err)
				}
				return
			}
		}
	}

	if err := s.finish(store, c); err != nil {
		fail(err)
	}
}

// phase records the current phase's progress (verifying, checking) for the page.
func (s *Service) phase(r *run, fraction float64) {
	s.mu.Lock()
	r.phase = fraction
	s.mu.Unlock()
}

func countVideos(checks []fileCheck) int {
	n := 0
	for _, c := range checks {
		if isVideo(c.Rel) {
			n++
		}
	}
	return n
}

// finish moves a staged copy into its final folder and scans it.
func (s *Service) finish(ctx context.Context, c *Copy) error {
	if _, err := os.Stat(c.FinalPath); err == nil {
		return fmt.Errorf("%s already exists in the final folder", c.FinalPath)
	}
	if err := os.MkdirAll(filepath.Dir(c.FinalPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(c.StagingPath, c.FinalPath); err != nil {
		return fmt.Errorf("moving into the final folder: %w", err)
	}
	c.Status = StatusDone
	c.Error = ""
	if err := s.store.PutCopy(ctx, c); err != nil {
		logger.Errorf("falcon: %v", err)
	}
	logger.Infof("falcon: copied %q to %s", c.Name, c.FinalPath)

	gen, identify := allGenerate, true
	if settings, err := s.settings(ctx); err == nil {
		gen, identify = settings.generate(), settings.identify()
	}
	if err := s.stash.Scan(ctx, []string{c.FinalPath}, gen, identify); err != nil {
		c.Error = "copied, but the scan didn't start: " + err.Error()
		_ = s.store.PutCopy(ctx, c)
	}
	return nil
}

// idleCopy is a copy that has no job running, or an error.
func (s *Service) idleCopy(ctx context.Context, hash string) (*Copy, error) {
	s.mu.Lock()
	_, running := s.runs[hash]
	s.mu.Unlock()
	if running {
		return nil, errors.New("pause the copy first")
	}
	c, err := s.store.Copy(ctx, hash)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("copy of %s: %w", hash, errNotFound)
	}
	return c, nil
}

// MoveAnyway moves a copy that failed its video check into the library.
func (s *Service) MoveAnyway(ctx context.Context, hash string) (*Copy, error) {
	s.copyMu.Lock()
	defer s.copyMu.Unlock()
	c, err := s.idleCopy(ctx, hash)
	if err != nil {
		return nil, err
	}
	if c.Status != StatusCheckFailed {
		return nil, errors.New("only a copy that failed its video check can be moved anyway")
	}
	if err := s.finish(ctx, c); err != nil {
		return nil, err
	}
	logger.Warnf("falcon: moved %q into the library despite its failed video check", c.Name)
	return c, nil
}

// DiscardStaged deletes a copy's staged files and forgets the copy, so the
// torrent shows as not copied.
func (s *Service) DiscardStaged(ctx context.Context, hash string) error {
	s.copyMu.Lock()
	defer s.copyMu.Unlock()
	c, err := s.idleCopy(ctx, hash)
	if err != nil {
		return err
	}
	if c.Status == StatusDone {
		return errors.New("this copy is already in the library")
	}
	if err := removeStaged(c); err != nil {
		return err
	}
	logger.Infof("falcon: deleted the staged copy of %q", c.Name)
	return s.store.ForgetCopy(ctx, hash)
}

// Report is what Falcon recorded about a copy's files.
type Report struct {
	Files  []FileHash   `json:"files"`
	Videos []VideoCheck `json:"videos"`
}

// FileHash is a verified file, for the API.
type FileHash struct {
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func (s *Service) Report(ctx context.Context, hash string) (Report, error) {
	report := Report{Files: []FileHash{}, Videos: []VideoCheck{}}
	checks, err := s.store.FileHashes(ctx, hash)
	if err != nil {
		return report, err
	}
	for _, c := range checks {
		report.Files = append(report.Files, FileHash{File: c.Rel, Size: c.Size, SHA256: c.SHA256})
	}
	if report.Videos, err = s.store.VideoChecks(ctx, hash); err != nil {
		return report, err
	}
	return report, nil
}

// --- settings

func (s *Service) inLibrary(dir string) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	for _, lib := range s.stash.LibraryPaths() {
		lib = filepath.Clean(lib)
		rel, err := filepath.Rel(lib, dir)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// SettingsView is the settings for the API: passwords hidden.
func (s *Service) SettingsView(ctx context.Context) (Settings, error) {
	settings, err := s.settings(ctx)
	if err != nil {
		return settings, err
	}
	return settings.view(s.inLibrary), nil
}

func (s *Service) SaveSettings(ctx context.Context, in Settings) (Settings, error) {
	current, err := s.settings(ctx)
	if err != nil {
		return current, err
	}
	merged, err := current.merge(in)
	if err != nil {
		return current, err
	}
	if err := s.store.SaveSettings(ctx, merged); err != nil {
		return current, err
	}
	s.setLimit(merged.CopyParallel)
	s.setSpeedLimit(merged.CopySpeedLimit)
	select {
	case s.pollNow <- struct{}{}:
	default:
	}
	return merged.view(s.inLibrary), nil
}

type TestResult struct {
	Qbit string `json:"qbit"`
	SSH  string `json:"ssh"`
}

// Test tries the qBittorrent login and the SSH connection.
func (s *Service) Test(ctx context.Context) (TestResult, error) {
	settings, err := s.settings(ctx)
	if err != nil {
		return TestResult{}, err
	}
	var result TestResult
	if client, err := s.client(settings); err != nil {
		result.Qbit = err.Error()
	} else if version, err := client.Version(ctx); err != nil {
		result.Qbit = err.Error()
	} else {
		result.Qbit = "ok: qBittorrent " + version
	}

	client, seenKey, err := s.dial(ctx, settings.ssh())
	if err != nil {
		result.SSH = err.Error()
		return result, nil
	}
	defer client.Close()
	if _, err := client.Stat(settings.SavePathBase); err != nil {
		result.SSH = fmt.Sprintf("connected, but can't see %s: %v", settings.SavePathBase, err)
	} else {
		result.SSH = "ok"
	}
	if settings.SSHHostKey == "" && seenKey != "" {
		settings.SSHHostKey = seenKey
		_ = s.store.SaveSettings(ctx, settings)
	}
	return result, nil
}
