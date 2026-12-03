package falcon

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // v1 infohashes
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"github.com/stashapp/stash/internal/falcon/match"
)

// pipeSFTP serves the local filesystem over an in-process SFTP connection.
func pipeSFTP(t *testing.T) *sftp.Client {
	client, _ := pipeSFTPConn(t)
	return client
}

// pipeConn is a test connection; closing it stops the server first, which is what
// lets the client's read loop end.
type pipeConn struct {
	sftpConn
	server     *sftp.Server
	afterCopy  func(localDir string)
	beforeCopy func(ctx context.Context, remotePath string) error
}

// CopyTree copies, then runs afterCopy (a test's way to damage the copy).
func (c pipeConn) CopyTree(ctx context.Context, remotePath, localDir string, progress copyProgress) error {
	if c.beforeCopy != nil {
		if err := c.beforeCopy(ctx, remotePath); err != nil {
			return err
		}
	}
	if err := c.sftpConn.CopyTree(ctx, remotePath, localDir, progress); err != nil {
		return err
	}
	if c.afterCopy != nil {
		c.afterCopy(localDir)
	}
	return nil
}

// RemoteSHA256 hashes the "Pi's" file, which in tests is a local one.
func (c pipeConn) RemoteSHA256(ctx context.Context, p string) (string, error) {
	return hashFile(ctx, filepath.FromSlash(p), func(int64) {})
}

func (c pipeConn) Close() error {
	c.server.Close()
	return c.client.Close()
}

func pipeSFTPConn(t *testing.T) (*sftp.Client, *sftp.Server) {
	t.Helper()
	clientRead, serverWrite := io.Pipe()
	serverRead, clientWrite := io.Pipe()
	server, err := sftp.NewServer(struct {
		io.Reader
		io.WriteCloser
	}{serverRead, serverWrite})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve() }()
	client, err := sftp.NewClientPipe(clientRead, clientWrite)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close(); client.Close() })
	return client, server
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func pattern(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7) + seed
	}
	return b
}

func TestCopyTreeResumesPartialFiles(t *testing.T) {
	remote := t.TempDir()
	local := t.TempDir()
	big := pattern(300_000, 1)
	small := pattern(1000, 2)
	writeFile(t, filepath.Join(remote, "Show", "a.mkv"), big)
	writeFile(t, filepath.Join(remote, "Show", "sub", "b.srt"), small)

	// a partial copy of a.mkv, and a complete b.srt
	writeFile(t, filepath.Join(local, "Show", "a.mkv"), big[:120_000])
	writeFile(t, filepath.Join(local, "Show", "sub", "b.srt"), small)

	var first, last [2]int64
	calls := 0
	err := copyTree(context.Background(), pipeSFTP(t), filepath.ToSlash(filepath.Join(remote, "Show")), local,
		func(done, total int64) {
			if calls == 0 {
				first = [2]int64{done, total}
			}
			last = [2]int64{done, total}
			calls++
		})
	if err != nil {
		t.Fatal(err)
	}
	if first != [2]int64{121_000, 301_000} {
		t.Errorf("first progress = %v, want the partial sizes counted", first)
	}
	if last != [2]int64{301_000, 301_000} {
		t.Errorf("last progress = %v", last)
	}
	got, _ := os.ReadFile(filepath.Join(local, "Show", "a.mkv"))
	if !bytes.Equal(got, big) {
		t.Errorf("a.mkv differs after resume (len %d)", len(got))
	}
}

func TestCopyTreeSingleFileAndOversizedPartial(t *testing.T) {
	remote := t.TempDir()
	local := t.TempDir()
	data := pattern(5000, 3)
	writeFile(t, filepath.Join(remote, "movie.mp4"), data)
	writeFile(t, filepath.Join(local, "movie.mp4"), pattern(9000, 9)) // not a partial of it

	err := copyTree(context.Background(), pipeSFTP(t), filepath.ToSlash(filepath.Join(remote, "movie.mp4")), local,
		func(int64, int64) {})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(local, "movie.mp4"))
	if !bytes.Equal(got, data) {
		t.Errorf("movie.mp4 wasn't recopied from the start")
	}
}

func TestCopyTreeStopsWhenCancelled(t *testing.T) {
	remote := t.TempDir()
	writeFile(t, filepath.Join(remote, "x.bin"), pattern(1000, 0))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := copyTree(ctx, pipeSFTP(t), filepath.ToSlash(filepath.Join(remote, "x.bin")), t.TempDir(), func(int64, int64) {})
	if err == nil {
		t.Fatal("expected the cancelled copy to stop")
	}
}

// fakeQbit is a qBittorrent Web API with one login and a torrent list.
type fakeQbit struct {
	mu         sync.Mutex
	torrents   []qbitTorrent
	added      []map[string]string
	files      [][]byte
	logins     int
	expireOnce bool
}

func (f *fakeQbit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/api/v2/auth/login" {
		_ = r.ParseForm()
		if r.Form.Get("username") != "admin" || r.Form.Get("password") != "secret pass" {
			_, _ = w.Write([]byte("Fails."))
			return
		}
		f.logins++
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "s1", Path: "/"})
		_, _ = w.Write([]byte("Ok."))
		return
	}
	if c, err := r.Cookie("SID"); err != nil || c.Value != "s1" || f.expireOnce {
		f.expireOnce = false
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/api/v2/app/version":
		_, _ = w.Write([]byte("v5.1.4"))
	case "/api/v2/torrents/info":
		if err := json.NewEncoder(w).Encode(f.torrents); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	case "/api/v2/torrents/add":
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		reader := multipart.NewReader(r.Body, params["boundary"])
		fields := map[string]string{}
		for {
			part, err := reader.NextPart()
			if err != nil {
				break
			}
			data, _ := io.ReadAll(part)
			if part.FormName() == "torrents" {
				f.files = append(f.files, data)
			} else {
				fields[part.FormName()] = string(data)
			}
		}
		f.added = append(f.added, fields)
		_, _ = w.Write([]byte("Ok."))
	default:
		http.NotFound(w, r)
	}
}

// fakeStash runs jobs right away on a goroutine.
type fakeStash struct {
	mu         sync.Mutex
	scanned    []string
	generated  []Generate
	identified []bool
	libs       []string
}

func (f *fakeStash) Scan(_ context.Context, paths []string, gen Generate, identify bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scanned = append(f.scanned, paths...)
	f.generated = append(f.generated, gen)
	f.identified = append(f.identified, identify)
	return nil
}

func (f *fakeStash) LibraryPaths() []string { return f.libs }

func (f *fakeStash) MatchLibrary(context.Context) (*match.Library, error) {
	return &match.Library{}, nil
}

// FFmpegPaths are the system's, when installed.
func (f *fakeStash) FFmpegPaths() (string, string) {
	ffmpegPath, _ := exec.LookPath("ffmpeg")
	ffprobePath, _ := exec.LookPath("ffprobe")
	return ffmpegPath, ffprobePath
}

type testEnv struct {
	service *Service
	stash   *fakeStash
	qbit    *fakeQbit
	server  *httptest.Server
	remote  string
	dest    Destination
	// afterCopy, when set, runs after each SFTP copy, before verifying.
	afterCopy func(localDir string)
	// beforeCopy, when set, runs before each SFTP copy; an error ends it.
	beforeCopy func(ctx context.Context, remotePath string) error
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	store, err := openStorePath(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	qbit := &fakeQbit{}
	qbitServer := httptest.NewServer(qbit)
	t.Cleanup(qbitServer.Close)

	root := t.TempDir()
	env := &testEnv{
		stash:  &fakeStash{libs: []string{filepath.Join(root, "library")}},
		qbit:   qbit,
		remote: filepath.Join(root, "pi"),
		dest: Destination{Name: "E drive", Staging: filepath.Join(root, "staging"),
			Final: filepath.Join(root, "library", "Falcon")},
	}
	env.service = NewService(store, env.stash)
	env.service.now = func() time.Time { return time.Date(2026, 11, 24, 15, 0, 0, 0, time.Local) }
	env.service.dial = func(context.Context, sshConfig) (sftpClient, string, error) {
		client, server := pipeSFTPConn(t)
		return pipeConn{sftpConn: sftpConn{client: client}, server: server, afterCopy: env.afterCopy,
				beforeCopy: env.beforeCopy},
			"ssh-ed25519 AAAAtest", nil
	}
	_, err = env.service.SaveSettings(context.Background(), Settings{
		QbitURL: qbitServer.URL, QbitUsername: "admin", QbitPassword: "secret pass",
		SavePathBase: "/media/pranav/Seagate/torrents", PollSeconds: 30,
		SSHHost: "raspberrypi", SSHPort: 22, SSHUser: "pranav", SSHPassword: "pw",
		// the copy tests' files are made-up bytes; the video tests turn it on
		VideoCheck:   VideoCheckOff,
		Destinations: []Destination{env.dest},
	})
	if err != nil {
		t.Fatal(err)
	}
	env.server = httptest.NewServer(env.service.Routes())
	t.Cleanup(env.server.Close)
	return env
}

func (e *testEnv) call(t *testing.T, method, path string, body any, out any) int {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, e.server.URL+path, reader)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func TestAddMagnetAndTorrent(t *testing.T) {
	env := newTestEnv(t)

	var result AddResult
	status := env.call(t, "POST", "/add", map[string]any{
		"magnet": "magnet:?xt=urn:btih:abcdef&dn=Some+Show+S01", "startStopped": true}, &result)
	if status != 200 || result.Name != "Some Show S01" || !result.StartStopped ||
		result.SavePath != "/media/pranav/Seagate/torrents/2026-11-24" {
		t.Fatalf("magnet: %d %+v", status, result)
	}

	torrent := []byte("d8:announce3:url4:infod6:lengthi5e4:name9:movie.mp412:piece lengthi1e6:pieces0:ee")
	status = env.call(t, "POST", "/add", map[string]any{"torrent": torrent, "filename": "x.torrent"}, &result)
	if status != 200 || result.Name != "movie.mp4" || result.StartStopped {
		t.Fatalf("torrent: %d %+v", status, result)
	}

	added := env.qbit.added
	if len(added) != 2 || added[0]["urls"] == "" || added[0]["stopped"] != "true" || added[0]["paused"] != "true" ||
		added[1]["stopped"] != "false" || added[1]["savepath"] != "/media/pranav/Seagate/torrents/2026-11-24" {
		t.Errorf("qBittorrent got %+v", added)
	}
	if len(env.qbit.files) != 1 || !bytes.Equal(env.qbit.files[0], torrent) {
		t.Errorf("torrent file not passed on")
	}

	var errBody map[string]string
	if status := env.call(t, "POST", "/add", map[string]any{}, &errBody); status != 400 || errBody["error"] == "" {
		t.Errorf("empty add: %d %v", status, errBody)
	}
}

func TestQbitLogsInAgainWhenSessionExpires(t *testing.T) {
	env := newTestEnv(t)
	if err := env.service.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	env.qbit.mu.Lock()
	env.qbit.expireOnce = true
	env.qbit.mu.Unlock()
	if err := env.service.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env.qbit.logins != 2 {
		t.Errorf("logins = %d, want 2", env.qbit.logins)
	}
}

func TestSettingsHidePasswords(t *testing.T) {
	env := newTestEnv(t)
	var got Settings
	env.call(t, "GET", "/settings", nil, &got)
	if got.QbitPassword != "" || !got.QbitPasswordSet || got.SSHPassword != "" || !got.SSHPasswordSet {
		t.Errorf("passwords leaked or not flagged: %+v", got)
	}
	if len(got.Destinations) != 1 || !got.Destinations[0].InLibrary {
		t.Errorf("destination not seen inside the library: %+v", got.Destinations)
	}
	// saving with blank passwords keeps them
	got.PollSeconds = 60
	env.call(t, "PUT", "/settings", got, &got)
	stored, _ := env.service.store.Settings(context.Background())
	if stored.QbitPassword != "secret pass" || stored.SSHPassword != "pw" || stored.PollSeconds != 60 {
		t.Errorf("stored after save: %+v", stored)
	}
	var defaults map[string]bool
	env.call(t, "GET", "/defaults", nil, &defaults)
	if v, ok := defaults["startStopped"]; !ok || v {
		t.Errorf("defaults = %v", defaults)
	}
}

func (e *testEnv) finished(t *testing.T, hash, name string, files map[string][]byte) {
	t.Helper()
	var size int64
	for rel, data := range files {
		writeFile(t, filepath.Join(e.remote, filepath.FromSlash(rel)), data)
		size += int64(len(data))
	}
	e.qbit.mu.Lock()
	e.qbit.torrents = append(e.qbit.torrents, qbitTorrent{Hash: hash, Name: name, Size: size,
		ContentPath: filepath.ToSlash(filepath.Join(e.remote, name)), SavePath: filepath.ToSlash(e.remote),
		CompletionOn: 1764000000, Progress: 1, State: "stoppedUP"})
	e.qbit.mu.Unlock()
	if err := e.service.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *testEnv) copyOf(t *testing.T, hash string) *Copy {
	t.Helper()
	var list TorrentList
	e.call(t, "GET", "/torrents", nil, &list)
	for _, tv := range list.Torrents {
		if tv.Hash == hash {
			return tv.Copy
		}
	}
	t.Fatalf("torrent %s not listed", hash)
	return nil
}

func TestCopyStagesMovesAndScans(t *testing.T) {
	env := newTestEnv(t)
	video := pattern(200_000, 5)
	env.finished(t, "h1", "Show", map[string][]byte{"Show/ep1.mkv": video, "Show/info.nfo": []byte("x")})

	if c := env.copyOf(t, "h1"); c != nil {
		t.Fatalf("copy before any was asked for: %+v", c)
	}
	var c Copy
	if status := env.call(t, "POST", "/torrents/h1/copy", map[string]string{"destination": "E drive"}, &c); status != 200 {
		t.Fatalf("copy: %d", status)
	}
	env.service.waitIdle()

	c = *env.copyOf(t, "h1")
	final := filepath.Join(env.dest.Final, "Show")
	if c.Status != StatusDone || !c.Verified || c.BytesDone != 200_001 || c.FinalPath != final || c.Active {
		t.Fatalf("after copy: %+v", c)
	}
	if got, _ := os.ReadFile(filepath.Join(final, "ep1.mkv")); !bytes.Equal(got, video) {
		t.Error("final file differs")
	}
	if _, err := os.Stat(filepath.Join(env.dest.Staging, "Show")); !os.IsNotExist(err) {
		t.Error("staging copy still there")
	}
	if len(env.stash.scanned) != 1 || env.stash.scanned[0] != final {
		t.Errorf("scanned %v", env.stash.scanned)
	}
	stored, _ := env.service.store.Settings(context.Background())
	if stored.SSHHostKey != "ssh-ed25519 AAAAtest" {
		t.Errorf("host key not pinned: %q", stored.SSHHostKey)
	}

	// copying a done torrent again does nothing
	env.call(t, "POST", "/torrents/h1/copy", map[string]string{"destination": "E drive"}, &c)
	env.service.waitIdle()
	if len(env.stash.scanned) != 1 {
		t.Error("copied again")
	}
}

func TestPauseBeforeStartAndResume(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "h2", "clip.mp4", map[string][]byte{"clip.mp4": pattern(5000, 1)})
	env.service.hold()

	var c Copy
	env.call(t, "POST", "/torrents/h2/copy", map[string]string{"destination": "E drive"}, &c)
	if c.Status != StatusQueued || c.Position != 1 || c.Active {
		t.Fatalf("queued copy: %+v", c)
	}
	env.call(t, "POST", "/torrents/h2/pause", nil, &c)
	if c.Status != StatusPaused || c.Position != 0 {
		t.Fatalf("paused copy: %+v", c)
	}
	env.service.release() // the paused copy left the queue: nothing runs
	env.service.waitIdle()

	// partial file in staging, then resume with no destination given
	writeFile(t, filepath.Join(env.dest.Staging, "clip.mp4"), pattern(5000, 1)[:1234])
	env.call(t, "POST", "/torrents/h2/copy", nil, &c)
	env.service.waitIdle()
	c = *env.copyOf(t, "h2")
	if c.Status != StatusDone {
		t.Fatalf("resumed copy: %+v", c)
	}
	if got, _ := os.ReadFile(filepath.Join(env.dest.Final, "clip.mp4")); !bytes.Equal(got, pattern(5000, 1)) {
		t.Error("resumed file differs")
	}
}

func TestCopyFailsWhenFinalExistsAndCanBeForgotten(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "h3", "dup.mp4", map[string][]byte{"dup.mp4": []byte("abc")})
	writeFile(t, filepath.Join(env.dest.Final, "dup.mp4"), []byte("old"))

	var c Copy
	env.call(t, "POST", "/torrents/h3/copy", map[string]string{"destination": "E drive"}, &c)
	env.service.waitIdle()
	c = *env.copyOf(t, "h3")
	if c.Status != StatusFailed || !strings.Contains(c.Error, "already exists") {
		t.Fatalf("copy over an existing file: %+v", c)
	}
	if status := env.call(t, "DELETE", "/torrents/h3/copy", nil, nil); status != 204 {
		t.Fatalf("forget: %d", status)
	}
	if env.copyOf(t, "h3") != nil {
		t.Error("copy not forgotten")
	}

	var errBody map[string]string
	if status := env.call(t, "POST", "/torrents/h3/copy", map[string]string{"destination": "nope"}, &errBody); status == 200 {
		t.Error("unknown destination accepted")
	}
}

func TestNames(t *testing.T) {
	if got := magnetName("magnet:?xt=urn:btih:ABC123"); got != "ABC123" {
		t.Errorf("magnet without dn: %q", got)
	}
	if got := torrentName([]byte("garbage")); got != "" {
		t.Errorf("garbage torrent: %q", got)
	}
}

func TestSettingsMerge(t *testing.T) {
	current := DefaultSettings()
	current.SSHHostKey = "key"
	in := current
	in.ResetHostKey = true
	out, err := current.merge(in)
	if err != nil || out.SSHHostKey != "" {
		t.Errorf("reset host key: %v %q", err, out.SSHHostKey)
	}
	in = current
	in.Destinations = []Destination{{Name: "a", Staging: "s"}}
	if _, err := current.merge(in); err == nil {
		t.Error("destination without a final folder accepted")
	}
}

func TestFinalFolderDatePlaceholder(t *testing.T) {
	late := time.Date(2026, 3, 5, 23, 30, 0, 0, time.Local)
	d := Destination{Final: filepath.Join("lib", "Calendar", "<date>")}
	// qBittorrent's added_on arrives in UTC; the folder is this PC's day
	got, err := d.finalFolder(late.UTC())
	if want := filepath.Join("lib", "Calendar", "2026-03-05"); err != nil || got != want {
		t.Errorf("final folder %q %v, want %q", got, err, want)
	}
	if _, err := d.finalFolder(time.Time{}); err == nil {
		t.Error("no added date accepted")
	}
	if got, err := (Destination{Final: "lib"}).finalFolder(time.Time{}); err != nil || got != "lib" {
		t.Errorf("without a placeholder: %q %v", got, err)
	}
	for final, want := range map[string]string{
		filepath.Join("lib", "Calendar"):                    filepath.Join("lib", "Calendar"),
		filepath.Join("lib", "Calendar", "<date>"):          filepath.Join("lib", "Calendar"),
		filepath.Join("lib", "Calendar", "day <date>", "v"): filepath.Join("lib", "Calendar"),
	} {
		if got := (Destination{Final: final}).fixedFinal(); got != want {
			t.Errorf("fixed part of %q is %q, want %q", final, got, want)
		}
	}

	current := DefaultSettings()
	in := current
	in.Destinations = []Destination{{Name: "a", Staging: "s/<date>", Final: "f"}}
	if _, err := current.merge(in); err == nil {
		t.Error("<date> in the staging folder accepted")
	}
}

// The production destinations' folder names: spaces, and an emoji with its
// variation selector.
func TestCopyIntoDatedEmojiFolder(t *testing.T) {
	env := newTestEnv(t)
	const calendar = "\U0001F5D3\uFE0F Calendar"
	root := filepath.Dir(env.dest.Staging)
	library := filepath.Join(root, "Neptune Stash Library")
	if err := os.MkdirAll(library, 0o755); err != nil {
		t.Fatal(err)
	}
	env.stash.libs = []string{library}
	dest := Destination{Name: "Neptune", Staging: filepath.Join(root, "Falcon Staging"),
		Final: filepath.Join(library, calendar, "<date>")}
	settings, err := env.service.settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.Destinations = []Destination{dest}
	var view Settings
	if status := env.call(t, "PUT", "/settings", settings, &view); status != 200 {
		t.Fatalf("settings: %d", status)
	}
	// judged by the part before <date>, though neither folder exists yet
	if got := view.Destinations[0]; got.Final != dest.Final || !got.InLibrary || got.CrossVolume {
		t.Errorf("destination %+v", got)
	}

	video := pattern(3000, 7)
	env.finished(t, "d1", "My Show", map[string][]byte{"My Show/ep 1.mkv": video})
	added := time.Date(2026, 3, 5, 23, 30, 0, 0, time.Local)
	env.qbit.mu.Lock()
	env.qbit.torrents[0].AddedOn = added.Unix()
	env.qbit.mu.Unlock()
	if err := env.service.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}

	if status := env.call(t, "POST", "/torrents/d1/copy", map[string]string{"destination": "Neptune"}, nil); status != 200 {
		t.Fatalf("copy: %d", status)
	}
	env.service.waitIdle()

	final := filepath.Join(library, calendar, "2026-03-05", "My Show")
	if c := env.copyOf(t, "d1"); c.Status != StatusDone || c.FinalPath != final {
		t.Fatalf("after copy: %+v", c)
	}
	if got, _ := os.ReadFile(filepath.Join(final, "ep 1.mkv")); !bytes.Equal(got, video) {
		t.Error("final file differs")
	}
	if len(env.stash.scanned) != 1 || env.stash.scanned[0] != final {
		t.Errorf("scanned %q", env.stash.scanned)
	}
}

func TestCrossVolume(t *testing.T) {
	dir := t.TempDir()
	same := Destination{Staging: filepath.Join(dir, "a"), Final: filepath.Join(dir, "b", "<date>")}
	if same.crossVolume() {
		t.Error("two folders in one place reported on different drives")
	}
	if runtime.GOOS == "linux" {
		// /proc is a filesystem of its own
		if !(Destination{Staging: dir, Final: "/proc/falcon/<date>"}).crossVolume() {
			t.Error("different drives not reported")
		}
	}
}

func (e *testEnv) setProgress(t *testing.T, hash string, progress float64) {
	t.Helper()
	e.qbit.mu.Lock()
	for i := range e.qbit.torrents {
		if e.qbit.torrents[i].Hash == hash {
			e.qbit.torrents[i].Progress = progress
		}
	}
	e.qbit.mu.Unlock()
	if err := e.service.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *testEnv) view(t *testing.T, hash string) TorrentView {
	t.Helper()
	var list TorrentList
	e.call(t, "GET", "/torrents", nil, &list)
	for _, tv := range list.Torrents {
		if tv.Hash == hash {
			return tv
		}
	}
	t.Fatalf("torrent %s not listed", hash)
	return TorrentView{}
}

func TestPlanCopiesOnceWhenFinished(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "h4", "planned.mp4", map[string][]byte{"planned.mp4": pattern(3000, 4)})
	env.setProgress(t, "h4", 0.4)

	var result PlanResult
	if status := env.call(t, "PUT", "/torrents/H4/plan", map[string]string{"destination": "E drive"}, &result); status != 200 {
		t.Fatalf("plan: %d", status)
	}
	if result.Plan == nil || result.Plan.Destination != "E drive" || result.Copy != nil {
		t.Fatalf("plan result: %+v", result)
	}
	tv := env.view(t, "h4")
	if tv.Finished || tv.Plan == nil || tv.Plan.Destination != "E drive" || tv.Copy != nil {
		t.Fatalf("unfinished, planned: %+v", tv)
	}

	env.setProgress(t, "h4", 1) // the poller sees it finish
	env.service.waitIdle()
	tv = env.view(t, "h4")
	if tv.Copy == nil || tv.Copy.Status != StatusDone || tv.Plan != nil {
		t.Fatalf("after finishing: copy %+v plan %+v", tv.Copy, tv.Plan)
	}
	if got, _ := os.ReadFile(filepath.Join(env.dest.Final, "planned.mp4")); !bytes.Equal(got, pattern(3000, 4)) {
		t.Error("planned copy differs")
	}

	// later polls, and planning again, never copy it a second time
	env.setProgress(t, "h4", 1)
	var errBody map[string]string
	if status := env.call(t, "PUT", "/torrents/h4/plan", map[string]string{"destination": "E drive"}, &errBody); status == 200 {
		t.Error("planned a torrent that was already copied")
	}
	env.service.waitIdle()
	if len(env.stash.scanned) != 1 {
		t.Errorf("scanned %d times", len(env.stash.scanned))
	}
}

func TestPlanOnFinishedTorrentCopiesNow(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "h5", "now.mp4", map[string][]byte{"now.mp4": []byte("data")})
	var result PlanResult
	env.call(t, "PUT", "/torrents/h5/plan", map[string]string{"destination": "E drive"}, &result)
	if result.Copy == nil || result.Plan != nil {
		t.Fatalf("plan on a finished torrent: %+v", result)
	}
	env.service.waitIdle()
	if c := env.copyOf(t, "h5"); c == nil || c.Status != StatusDone {
		t.Fatalf("copy: %+v", c)
	}
}

func TestPlanClearedWhenDestinationRemovedAndKeptAcrossRestart(t *testing.T) {
	env := newTestEnv(t)
	// planned before qBittorrent lists it (a magnet still fetching metadata)
	env.call(t, "PUT", "/torrents/h6/plan", map[string]string{"destination": "E drive", "name": "Waiting Show"}, nil)
	tv := env.view(t, "h6")
	if tv.State != "waiting" || tv.Name != "Waiting Show" || tv.Plan == nil {
		t.Fatalf("waiting plan: %+v", tv)
	}
	if status := env.call(t, "PUT", "/torrents/h6/plan", map[string]string{"destination": "nope"}, nil); status != 400 {
		t.Errorf("unknown destination: %d", status)
	}

	// a new service on the same database (a restart) still has the plan
	restarted := NewService(env.service.store, env.stash)
	if p, _ := restarted.store.Plan(context.Background(), "h6"); p == nil || p.Destination != "E drive" {
		t.Fatalf("plan after restart: %+v", p)
	}

	settings, _ := env.service.SettingsView(context.Background())
	settings.Destinations = []Destination{}
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	_ = env.service.Poll(context.Background())
	tv = env.view(t, "h6")
	if tv.Plan == nil || tv.Plan.Destination != "" || !strings.Contains(tv.Plan.Note, "removed") {
		t.Fatalf("plan after its destination went: %+v", tv.Plan)
	}

	if status := env.call(t, "DELETE", "/torrents/h6/plan", nil, nil); status != 204 {
		t.Fatalf("clear plan: %d", status)
	}
	var list TorrentList
	env.call(t, "GET", "/torrents", nil, &list)
	for _, tv := range list.Torrents {
		if tv.Hash == "h6" {
			t.Error("cleared plan still listed")
		}
	}
}

func TestAddReturnsHashAndDestinations(t *testing.T) {
	env := newTestEnv(t)
	var result AddResult
	env.call(t, "POST", "/add", map[string]any{
		"magnet": "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=x"}, &result)
	if result.Hash != "abcdef0123456789abcdef0123456789abcdef01" ||
		len(result.Destinations) != 1 || result.Destinations[0] != "E drive" {
		t.Fatalf("add result: %+v", result)
	}
}

func TestInfoHashes(t *testing.T) {
	// base32 form of the same hash as hex
	if got := magnetHash("magnet:?xt=urn:btih:VPG66AJDIVTYTK6N54ASGRLHRGV433YB"); got != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Errorf("base32 magnet: %q", got)
	}
	v2 := "1220" + strings.Repeat("ab", 32)
	if got := magnetHash("magnet:?xt=urn:btmh:" + v2); got != strings.Repeat("ab", 20) {
		t.Errorf("v2 magnet: %q", got)
	}
	if got := magnetHash("magnet:?dn=nothing"); got != "" {
		t.Errorf("no xt: %q", got)
	}
	info := "d6:lengthi5e4:name9:movie.mp412:piece lengthi1e6:pieces0:e"
	torrent := []byte("d8:announce3:url4:info" + info + "e")
	sum := sha1.Sum([]byte(info)) //nolint:gosec // test of a v1 infohash
	if got := torrentHash(torrent); got != hex.EncodeToString(sum[:]) {
		t.Errorf("torrent hash: %q", got)
	}
	if torrentHash([]byte("garbage")) != "" {
		t.Error("garbage has a hash")
	}
}

func TestVerifyCatchesCorruptCopyAndRetryRecopiesOnlyThatFile(t *testing.T) {
	env := newTestEnv(t)
	video := pattern(150_000, 7)
	env.finished(t, "h7", "Pack", map[string][]byte{"Pack/a.mkv": video, "Pack/b.nfo": []byte("info")})

	// one bit flipped in the staged a.mkv, same size: only the hash can tell
	env.afterCopy = func(localDir string) {
		name := filepath.Join(localDir, "Pack", "a.mkv")
		data, _ := os.ReadFile(name)
		data[1234] ^= 0x01
		_ = os.WriteFile(name, data, 0o644)
	}
	var c Copy
	env.call(t, "POST", "/torrents/h7/copy", map[string]string{"destination": "E drive"}, &c)
	env.service.waitIdle()

	c = *env.copyOf(t, "h7")
	if c.Status != StatusVerifyFailed || !strings.Contains(c.Error, "a.mkv") || c.Verified {
		t.Fatalf("after a corrupt copy: %+v", c)
	}
	staged := filepath.Join(env.dest.Staging, "Pack")
	if _, err := os.Stat(filepath.Join(staged, "a.mkv")); !os.IsNotExist(err) {
		t.Error("the bad staged file was kept")
	}
	nfo := filepath.Join(staged, "b.nfo")
	before, err := os.Stat(nfo)
	if err != nil {
		t.Fatal("the good staged file was deleted")
	}
	if _, err := os.Stat(filepath.Join(env.dest.Final, "Pack")); !os.IsNotExist(err) {
		t.Error("moved into the library despite the failed verify")
	}
	if len(env.stash.scanned) != 0 {
		t.Error("scanned despite the failed verify")
	}

	// Retry (a resume): copies a.mkv again, leaves b.nfo, verifies, moves, scans.
	env.afterCopy = nil
	time.Sleep(10 * time.Millisecond) // so a rewrite of b.nfo would change its mtime
	env.call(t, "POST", "/torrents/h7/copy", nil, &c)
	env.service.waitIdle()
	c = *env.copyOf(t, "h7")
	if c.Status != StatusDone || !c.Verified {
		t.Fatalf("after the retry: %+v", c)
	}
	if got, _ := os.ReadFile(filepath.Join(env.dest.Final, "Pack", "a.mkv")); !bytes.Equal(got, video) {
		t.Error("final a.mkv differs")
	}
	after, _ := os.Stat(filepath.Join(env.dest.Final, "Pack", "b.nfo"))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("b.nfo was copied again")
	}
	hashes, _ := env.service.store.FileHashes(context.Background(), "h7")
	sum := sha256.Sum256(video)
	if len(hashes) != 2 || hashes[0].Rel != "Pack/a.mkv" || hashes[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("recorded hashes: %+v", hashes)
	}
	if len(env.stash.scanned) != 1 {
		t.Errorf("scanned %d times", len(env.stash.scanned))
	}
}

func TestVerifyFlagsAStagedFileOfTheWrongSize(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "h8", "short.mp4", map[string][]byte{"short.mp4": pattern(4000, 1)})
	env.afterCopy = func(localDir string) {
		_ = os.Truncate(filepath.Join(localDir, "short.mp4"), 100)
	}
	env.call(t, "POST", "/torrents/h8/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	c := env.copyOf(t, "h8")
	if c.Status != StatusVerifyFailed || !strings.Contains(c.Error, "size 100") {
		t.Fatalf("after a short copy: %+v", c)
	}
}

func TestPauseDuringVerifyThenResumeVerifiesAgain(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "h9", "p.mp4", map[string][]byte{"p.mp4": pattern(8000, 2)})
	env.afterCopy = func(string) { env.service.cancelRun("h9") } // paused as verifying starts
	env.call(t, "POST", "/torrents/h9/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	c := env.copyOf(t, "h9")
	if c.Status != StatusPaused || c.Verified {
		t.Fatalf("paused while verifying: %+v", c)
	}
	if _, err := os.Stat(filepath.Join(env.dest.Staging, "p.mp4")); err != nil {
		t.Fatal("staged file lost on pause")
	}
	env.afterCopy = nil
	env.call(t, "POST", "/torrents/h9/copy", nil, nil)
	env.service.waitIdle()
	if c := env.copyOf(t, "h9"); c.Status != StatusDone || !c.Verified {
		t.Fatalf("resumed: %+v", c)
	}
}

// makeVideo writes a 3 s test video (picture and sound), skipping the test
// without ffmpeg.
func makeVideo(t *testing.T, path string) []byte {
	t.Helper()
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ffmpegPath, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=duration=3:size=160x120:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "mpeg4", "-c:a", "mp2", "-shortest", path).CombinedOutput()
	if err != nil {
		t.Fatalf("making a test video: %v\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCheckVideoPassesGoodAndFlagsTruncated(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.mkv")
	data := makeVideo(t, good)
	short := filepath.Join(dir, "short.mkv")
	writeFile(t, short, data[:len(data)*55/100])
	ffmpegPath, ffprobePath := (&fakeStash{}).FFmpegPaths()
	ctx := context.Background()

	for _, quick := range []bool{false, true} {
		var last float64
		r, err := checkVideo(ctx, ffmpegPath, ffprobePath, good, quick, probeDuration(ctx, ffprobePath, good),
			func(d float64) { last = d })
		if err != nil || r.Status != CheckOK || r.Errors != 0 {
			t.Fatalf("good video (quick %v): %v %+v", quick, err, r)
		}
		if r.Expected < 2.9 || last < 2 {
			t.Errorf("good video (quick %v): expected %.2f, progress reached %.2f", quick, r.Expected, last)
		}
	}

	// a cut-off file still claims the full duration in its header (mkv's is at
	// the start), so the decode ends short, or ffmpeg complains
	r, err := checkVideo(ctx, ffmpegPath, ffprobePath, short, false, probeDuration(ctx, ffprobePath, good),
		func(float64) {})
	if err != nil || r.Status == CheckOK {
		t.Fatalf("truncated video passed: %v %+v", err, r)
	}
	if r.problem() == "" {
		t.Error("no description of the problem")
	}
}

func TestVideoCheckFailureStaysStagedUntilMovedOrDiscarded(t *testing.T) {
	env := newTestEnv(t)
	src := filepath.Join(t.TempDir(), "v.mkv")
	data := makeVideo(t, src)
	settings, _ := env.service.SettingsView(context.Background())
	settings.VideoCheck = VideoCheckFull
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "v1", "Clip", map[string][]byte{"Clip/ok.mkv": data, "Clip/notes.txt": []byte("x")})
	env.finished(t, "v2", "Bad", map[string][]byte{"Bad/bad.mkv": data[:len(data)*55/100]})
	env.finished(t, "v3", "Bad2", map[string][]byte{"Bad2/bad.mkv": data[:len(data)*55/100]})

	// a good video passes, and its result is recorded
	env.call(t, "POST", "/torrents/v1/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	if c := env.copyOf(t, "v1"); c.Status != StatusDone || !c.Verified {
		t.Fatalf("good video copy: %+v", c)
	}
	var report Report
	env.call(t, "GET", "/torrents/v1/report", nil, &report)
	if len(report.Videos) != 1 || report.Videos[0].Status != CheckOK || report.Videos[0].Mode != VideoCheckFull ||
		len(report.Files) != 2 {
		t.Fatalf("report: %+v", report)
	}

	// a damaged one (damaged on the Pi too: its hash matches) stays in staging
	env.call(t, "POST", "/torrents/v2/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	c := env.copyOf(t, "v2")
	if c.Status != StatusCheckFailed || !c.Verified || !strings.Contains(c.Error, "Bad/bad.mkv") ||
		!strings.Contains(c.Error, "on the Pi too") {
		t.Fatalf("damaged video copy: %+v", c)
	}
	if _, err := os.Stat(filepath.Join(env.dest.Staging, "Bad", "bad.mkv")); err != nil {
		t.Error("not left in staging")
	}
	if len(env.stash.scanned) != 1 {
		t.Error("a failed check was scanned")
	}
	env.call(t, "GET", "/torrents/v2/report", nil, &report)
	if len(report.Videos) != 1 || report.Videos[0].Status == CheckOK {
		t.Fatalf("report of the damaged video: %+v", report)
	}

	// Move anyway: into the library and scanned
	env.call(t, "POST", "/torrents/v2/move-anyway", nil, &c)
	if c.Status != StatusDone || len(env.stash.scanned) != 2 {
		t.Fatalf("move anyway: %+v, scanned %v", c, env.stash.scanned)
	}
	if _, err := os.Stat(filepath.Join(env.dest.Final, "Bad", "bad.mkv")); err != nil {
		t.Error("not moved")
	}

	// Delete staged copy: gone from staging, and the torrent is uncopied again
	env.call(t, "POST", "/torrents/v3/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	if status := env.call(t, "POST", "/torrents/v3/discard", nil, nil); status != 204 {
		t.Fatalf("discard: %d", status)
	}
	if _, err := os.Stat(filepath.Join(env.dest.Staging, "Bad2")); !os.IsNotExist(err) {
		t.Error("staged copy not deleted")
	}
	if env.copyOf(t, "v3") != nil {
		t.Error("copy not forgotten")
	}
}

func TestVideoCheckOffSkipsIt(t *testing.T) {
	env := newTestEnv(t)
	src := filepath.Join(t.TempDir(), "v.mkv")
	data := makeVideo(t, src)
	settings, _ := env.service.SettingsView(context.Background())
	settings.VideoCheck = VideoCheckOff
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "v4", "Cut", map[string][]byte{"Cut/cut.mkv": data[:len(data)/2]})
	env.call(t, "POST", "/torrents/v4/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	if c := env.copyOf(t, "v4"); c.Status != StatusDone {
		t.Fatalf("with the check off: %+v", c)
	}
	var report Report
	env.call(t, "GET", "/torrents/v4/report", nil, &report)
	if len(report.Videos) != 0 {
		t.Errorf("checked anyway: %+v", report.Videos)
	}
}

// removeTorrent deletes a torrent from the fake qBittorrent.
func (e *testEnv) removeTorrent(hash string) {
	e.qbit.mu.Lock()
	defer e.qbit.mu.Unlock()
	kept := e.qbit.torrents[:0]
	for _, t := range e.qbit.torrents {
		if t.Hash != hash {
			kept = append(kept, t)
		}
	}
	e.qbit.torrents = kept
}

func (e *testEnv) poll(t *testing.T) {
	t.Helper()
	_ = e.service.Poll(context.Background())
}

func (e *testEnv) listed(t *testing.T, hash string) bool {
	t.Helper()
	var list TorrentList
	e.call(t, "GET", "/torrents", nil, &list)
	for _, tv := range list.Torrents {
		if tv.Hash == hash {
			return true
		}
	}
	return false
}

func TestDeletedTorrentsLeaveFalcon(t *testing.T) {
	env := newTestEnv(t)
	// one torrent that stays, so qBittorrent's list is never empty
	env.finished(t, "keep", "keep.mp4", map[string][]byte{"keep.mp4": []byte("k")})

	// no copy, no plan: gone from the page at the next poll
	env.finished(t, "plain", "plain.mp4", map[string][]byte{"plain.mp4": []byte("p")})
	// planned
	env.finished(t, "planned", "planned.mp4", map[string][]byte{"planned.mp4": []byte("p")})
	env.setProgress(t, "planned", 0.5)
	env.call(t, "PUT", "/torrents/planned/plan", map[string]string{"destination": "E drive"}, nil)
	// done: its library file must survive
	env.finished(t, "done", "done.mp4", map[string][]byte{"done.mp4": []byte("d")})
	env.call(t, "POST", "/torrents/done/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	// paused, with a partial file in staging
	env.finished(t, "paused", "paused.mp4", map[string][]byte{"paused.mp4": pattern(1000, 1)})
	env.service.hold()
	env.call(t, "POST", "/torrents/paused/copy", map[string]string{"destination": "E drive"}, nil)
	env.call(t, "POST", "/torrents/paused/pause", nil, nil)
	env.service.release()
	env.service.waitIdle()
	writeFile(t, filepath.Join(env.dest.Staging, "paused.mp4"), []byte("partial"))
	// queued (its job never starts until the end)
	env.finished(t, "queued", "queued.mp4", map[string][]byte{"queued.mp4": []byte("q")})
	env.service.hold()
	env.call(t, "POST", "/torrents/queued/copy", map[string]string{"destination": "E drive"}, nil)

	for _, h := range []string{"plain", "planned", "done", "paused", "queued"} {
		env.removeTorrent(h)
	}

	env.poll(t) // first miss: only the plain one is gone (it was never stored)
	if env.listed(t, "plain") {
		t.Error("a deleted torrent with no copy or plan still listed")
	}
	for _, h := range []string{"planned", "done", "paused", "queued"} {
		if !env.listed(t, h) {
			t.Errorf("%s forgotten after a single miss", h)
		}
	}

	env.poll(t) // second miss: forgotten
	for _, h := range []string{"planned", "done", "paused", "queued"} {
		if env.listed(t, h) {
			t.Errorf("%s still listed after two misses", h)
		}
	}
	if p, _ := env.service.store.Plan(context.Background(), "planned"); p != nil {
		t.Errorf("plan kept: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(env.dest.Staging, "paused.mp4")); !os.IsNotExist(err) {
		t.Error("the paused copy's staged file was kept")
	}
	if got, err := os.ReadFile(filepath.Join(env.dest.Final, "done.mp4")); err != nil || string(got) != "d" {
		t.Error("the copied file in the library was touched")
	}
	env.service.release() // the forgotten queued copy left the queue
	env.service.waitIdle()
	if _, err := os.Stat(filepath.Join(env.dest.Final, "queued.mp4")); !os.IsNotExist(err) {
		t.Error("the queued copy ran after its torrent was deleted")
	}
	if !env.listed(t, "keep") {
		t.Error("a torrent still in qBittorrent was dropped")
	}
}

func TestDeletedTorrentCancelsARunningCopy(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "keep", "keep.mp4", map[string][]byte{"keep.mp4": []byte("k")})
	env.finished(t, "run", "Run", map[string][]byte{"Run/a.mkv": pattern(5000, 3)})
	// the copy is running (in verify) when the torrent is deleted
	started := make(chan struct{})
	release := make(chan struct{})
	env.afterCopy = func(string) {
		close(started)
		<-release
	}
	env.call(t, "POST", "/torrents/run/copy", map[string]string{"destination": "E drive"}, nil)
	<-started
	env.removeTorrent("run")
	env.poll(t)
	done := make(chan struct{})
	go func() { env.poll(t); close(done) }() // forgets it: cancels the job and waits
	time.Sleep(50 * time.Millisecond)
	close(release)
	<-done
	env.service.waitIdle()
	if env.listed(t, "run") {
		t.Error("still listed")
	}
	if _, err := os.Stat(filepath.Join(env.dest.Staging, "Run")); !os.IsNotExist(err) {
		t.Error("staged files kept")
	}
	if _, err := os.Stat(filepath.Join(env.dest.Final, "Run")); !os.IsNotExist(err) {
		t.Error("moved into the library")
	}
}

func TestOfflineOrEmptyPollsForgetNothing(t *testing.T) {
	env := newTestEnv(t)
	env.finished(t, "p1", "p1.mp4", map[string][]byte{"p1.mp4": []byte("x")})
	env.setProgress(t, "p1", 0.5)
	env.call(t, "PUT", "/torrents/p1/plan", map[string]string{"destination": "E drive"}, nil)

	// qBittorrent answers with an empty list (a fresh session, a hiccup)
	saved := env.qbit.torrents
	env.removeTorrent("p1")
	for i := 0; i < 3; i++ {
		env.poll(t)
	}
	// the Pi is offline: polls fail
	env.qbit.mu.Lock()
	env.qbit.torrents = saved
	env.qbit.mu.Unlock()
	settings, _ := env.service.SettingsView(context.Background())
	good := settings.QbitURL
	settings.QbitURL = "http://127.0.0.1:1"
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := env.service.Poll(context.Background()); err == nil {
			t.Fatal("an offline poll succeeded")
		}
	}
	if p, _ := env.service.store.Plan(context.Background(), "p1"); p == nil {
		t.Fatal("plan forgotten by empty or failed polls")
	}
	// back online and listed: one success with it missing, then present, resets
	settings.QbitURL = good
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "other", "other.mp4", map[string][]byte{"other.mp4": []byte("o")})
	env.removeTorrent("p1")
	env.poll(t)
	env.qbit.mu.Lock()
	env.qbit.torrents = append(env.qbit.torrents, saved...)
	env.qbit.mu.Unlock()
	env.poll(t)
	env.removeTorrent("p1")
	env.poll(t)
	if p, _ := env.service.store.Plan(context.Background(), "p1"); p == nil {
		t.Error("misses that weren't in a row added up")
	}
}

// gates holds copies at their start until each is let go (or cancelled), and
// reports which started, in order.
type gates struct {
	mu      sync.Mutex
	open    map[string]chan struct{}
	started chan string
}

func newGates(env *testEnv) *gates {
	g := &gates{open: map[string]chan struct{}{}, started: make(chan string, 16)}
	env.beforeCopy = func(ctx context.Context, remotePath string) error {
		name := path.Base(remotePath)
		g.started <- name
		select {
		case <-g.gate(name):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return g
}

func (g *gates) gate(name string) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open[name] == nil {
		g.open[name] = make(chan struct{})
	}
	return g.open[name]
}

func (g *gates) let(name string) { close(g.gate(name)) }

func (g *gates) next(t *testing.T) string {
	t.Helper()
	select {
	case name := <-g.started:
		return name
	case <-time.After(5 * time.Second):
		t.Fatal("no copy started")
		return ""
	}
}

func (g *gates) none(t *testing.T) {
	t.Helper()
	select {
	case name := <-g.started:
		t.Fatalf("%s started, but shouldn't have", name)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRunnerLimitOrderAndPauseWhileTwoRun(t *testing.T) {
	env := newTestEnv(t)
	g := newGates(env)
	for _, n := range []string{"q1", "q2", "q3", "q4"} {
		env.finished(t, n, n+".mp4", map[string][]byte{n + ".mp4": pattern(2000, 1)})
	}
	for _, n := range []string{"q1", "q2", "q3", "q4"} {
		env.call(t, "POST", "/torrents/"+n+"/copy", map[string]string{"destination": "E drive"}, nil)
	}

	// two run (the oldest two); the others wait, in order
	first, second := g.next(t), g.next(t)
	if first != "q1.mp4" || second != "q2.mp4" {
		t.Fatalf("started %s, %s; want q1 and q2", first, second)
	}
	g.none(t)
	var list TorrentList
	env.call(t, "GET", "/torrents", nil, &list)
	if list.Active != 2 || list.Queued != 2 {
		t.Fatalf("active %d, queued %d", list.Active, list.Queued)
	}
	if c := env.copyOf(t, "q3"); c.Position != 1 || c.Status != StatusQueued {
		t.Errorf("q3: %+v", c)
	}
	if c := env.copyOf(t, "q4"); c.Position != 2 {
		t.Errorf("q4: %+v", c)
	}
	if c := env.copyOf(t, "q1"); !c.Active || c.Status != StatusCopying {
		t.Errorf("q1: %+v", c)
	}

	// pausing a running one frees its place: q3 starts
	var c Copy
	env.call(t, "POST", "/torrents/q1/pause", nil, &c)
	if c.Status != StatusPaused || c.Active {
		t.Fatalf("paused q1: %+v", c)
	}
	if n := g.next(t); n != "q3.mp4" {
		t.Fatalf("after the pause %s started; want q3", n)
	}
	// resuming it queues it behind q4
	env.call(t, "POST", "/torrents/q1/copy", nil, &c)
	if c.Status != StatusQueued || c.Position != 2 {
		t.Fatalf("resumed q1: %+v", c)
	}
	g.let("q2.mp4")
	if n := g.next(t); n != "q4.mp4" {
		t.Fatalf("after q2 finished %s started; want q4", n)
	}
	g.let("q3.mp4")
	if n := g.next(t); n != "q1.mp4" {
		t.Fatalf("then %s started; want q1", n)
	}
	g.let("q4.mp4")
	g.let("q1.mp4")
	env.service.waitIdle()
	for _, n := range []string{"q1", "q2", "q3", "q4"} {
		if c := env.copyOf(t, n); c.Status != StatusDone {
			t.Errorf("%s: %+v", n, c)
		}
	}
}

func TestRunnerLimitSetting(t *testing.T) {
	env := newTestEnv(t)
	g := newGates(env)
	settings, _ := env.service.SettingsView(context.Background())
	settings.CopyParallel = 1
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b"} {
		env.finished(t, n, n+".mp4", map[string][]byte{n + ".mp4": []byte(n)})
		env.call(t, "POST", "/torrents/"+n+"/copy", map[string]string{"destination": "E drive"}, nil)
	}
	g.next(t)
	g.none(t)
	settings.CopyParallel = 2 // raising it starts the next at once
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	g.next(t)
	g.let("a.mp4")
	g.let("b.mp4")
	env.service.waitIdle()
}

func TestRestartLeavesUnfinishedCopiesPausedAndResumable(t *testing.T) {
	env := newTestEnv(t)
	data := pattern(9000, 5)
	env.finished(t, "r1", "r1.mp4", map[string][]byte{"r1.mp4": data})
	env.finished(t, "r2", "r2.mp4", map[string][]byte{"r2.mp4": []byte("two")})
	g := newGates(env)
	env.call(t, "POST", "/torrents/r1/copy", map[string]string{"destination": "E drive"}, nil)
	g.next(t) // r1 is running
	env.service.hold()
	env.call(t, "POST", "/torrents/r2/copy", map[string]string{"destination": "E drive"}, nil) // r2 queued
	writeFile(t, filepath.Join(env.dest.Staging, "r1.mp4"), data[:4000])

	// "restart": a new service on the same database; the old one's copies
	// never finish (its process would be gone)
	restarted := NewService(env.service.store, env.stash)
	restarted.dial = env.service.dial
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	restarted.Start(ctx)
	for _, h := range []string{"r1", "r2"} {
		if c, _ := restarted.store.Copy(context.Background(), h); c == nil || c.Status != StatusPaused {
			t.Fatalf("%s after the restart: %+v", h, c)
		}
	}
	env.beforeCopy = nil
	if _, err := restarted.StartCopy(context.Background(), "r1", ""); err != nil {
		t.Fatal(err)
	}
	restarted.waitIdle()
	if c, _ := restarted.store.Copy(context.Background(), "r1"); c.Status != StatusDone || !c.Verified {
		t.Fatalf("r1 resumed after the restart: %+v", c)
	}
	if got, _ := os.ReadFile(filepath.Join(env.dest.Final, "r1.mp4")); !bytes.Equal(got, data) {
		t.Error("r1 differs after resuming from its partial")
	}
	// let the old service's run end so the test can finish
	g.let("r1.mp4")
	env.service.release()
	env.service.waitIdle()
}

func (e *testEnv) setDefault(t *testing.T, name string, dests ...Destination) {
	t.Helper()
	settings, _ := e.service.SettingsView(context.Background())
	if dests != nil {
		settings.Destinations = dests
	}
	settings.DefaultDestination = name
	if _, err := e.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	if err := e.service.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultDestinationPlansWaitingTorrentsOnly(t *testing.T) {
	env := newTestEnv(t)
	other := Destination{Name: "Other", Staging: env.dest.Staging + "2", Final: env.dest.Final + "2"}
	env.finished(t, "old", "old.mp4", map[string][]byte{"old.mp4": []byte("old")})
	env.finished(t, "dl", "dl.mp4", map[string][]byte{"dl.mp4": pattern(2000, 7)})
	env.setProgress(t, "dl", 0.3)

	env.setDefault(t, "E drive", env.dest, other)
	if tv := env.view(t, "dl"); tv.Plan == nil || tv.Plan.Destination != "E drive" || tv.Plan.Source != PlanDefault {
		t.Fatalf("downloading torrent's plan: %+v", tv.Plan)
	}
	if tv := env.view(t, "old"); tv.Plan != nil || tv.Copy != nil {
		t.Fatalf("a torrent finished before the default was set got %+v %+v", tv.Plan, tv.Copy)
	}

	// a torrent added through the extension is planned at once, and says so
	var added AddResult
	env.call(t, "POST", "/add", map[string]any{
		"magnet": "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=x"}, &added)
	if added.Planned != "E drive" {
		t.Fatalf("add result: %+v", added)
	}
	addedHash := added.Hash

	// a pick overrides the default and doesn't follow it
	env.call(t, "PUT", "/torrents/"+addedHash+"/plan", map[string]string{"destination": "Other"}, nil)

	// the default moves: default plans follow (a rename is the same thing)
	renamed := env.dest
	renamed.Name = "Rescue"
	env.setDefault(t, "Rescue", renamed, other)
	if tv := env.view(t, "dl"); tv.Plan == nil || tv.Plan.Destination != "Rescue" || tv.Plan.Note != "" {
		t.Fatalf("default plan after a rename: %+v", tv.Plan)
	}
	if p, _ := env.service.store.Plan(context.Background(), addedHash); p == nil || p.Destination != "Other" || p.Source != PlanPicked {
		t.Fatalf("picked plan: %+v", p)
	}

	// it copies when done, exactly like a pick
	env.setProgress(t, "dl", 1)
	env.service.waitIdle()
	if c := env.copyOf(t, "dl"); c == nil || c.Status != StatusDone || c.Destination != "Rescue" {
		t.Fatalf("copy: %+v", c)
	}

	// deleting the default destination unsets the default and drops its plans
	env.qbit.torrents = append(env.qbit.torrents, qbitTorrent{Hash: "dl2", Name: "dl2", Progress: 0.1})
	env.setDefault(t, "Rescue")
	if tv := env.view(t, "dl2"); tv.Plan == nil || tv.Plan.Destination != "Rescue" {
		t.Fatalf("dl2: %+v", tv.Plan)
	}
	env.setDefault(t, "Rescue", other)
	settings, _ := env.service.SettingsView(context.Background())
	if settings.DefaultDestination != "" {
		t.Errorf("default after deleting it: %q", settings.DefaultDestination)
	}
	if tv := env.view(t, "dl2"); tv.Plan != nil {
		t.Errorf("default plan kept after its destination went: %+v", tv.Plan)
	}
}

func TestNoCopyKeepsTheDefaultOff(t *testing.T) {
	env := newTestEnv(t)
	env.qbit.torrents = append(env.qbit.torrents, qbitTorrent{Hash: "h7", Name: "h7", Progress: 0.2})
	env.setDefault(t, "E drive")
	if status := env.call(t, "DELETE", "/torrents/h7/plan", nil, nil); status != 204 {
		t.Fatalf("clear: %d", status)
	}
	_ = env.service.Poll(context.Background())
	tv := env.view(t, "h7")
	if tv.Plan == nil || tv.Plan.Source != PlanNone || tv.Plan.Destination != "" {
		t.Fatalf("after No copy: %+v", tv.Plan)
	}
	env.setProgress(t, "h7", 1)
	env.service.waitIdle()
	if c := env.copyOf(t, "h7"); c != nil {
		t.Fatalf("copied after No copy: %+v", c)
	}

	// without a default, No copy just removes the plan (as before)
	env.qbit.torrents = append(env.qbit.torrents, qbitTorrent{Hash: "h8", Name: "h8", Progress: 0.2})
	env.setDefault(t, "")
	env.call(t, "PUT", "/torrents/h8/plan", map[string]string{"destination": "E drive"}, nil)
	env.call(t, "DELETE", "/torrents/h8/plan", nil, nil)
	if p, _ := env.service.store.Plan(context.Background(), "h8"); p != nil {
		t.Errorf("plan kept without a default: %+v", p)
	}
}

func TestGenerateDefaultsToAllAndReachesTheScan(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	settings, _ := env.service.SettingsView(ctx)
	if settings.Generate == nil || *settings.Generate != allGenerate {
		t.Fatalf("never-set generate: %+v", settings.Generate)
	}

	// a PUT without generate keeps it; one with it replaces it
	settings.Generate = nil
	if _, err := env.service.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	settings.Generate = &Generate{Covers: true, Phashes: true, Sprites: true}
	saved, err := env.service.SaveSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Generate == nil || saved.Generate.Previews || !saved.Generate.Sprites {
		t.Fatalf("saved generate: %+v", saved.Generate)
	}

	env.finished(t, "g1", "gen.mp4", map[string][]byte{"gen.mp4": []byte("data")})
	env.call(t, "POST", "/torrents/g1/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	env.stash.mu.Lock()
	defer env.stash.mu.Unlock()
	if len(env.stash.generated) != 1 || env.stash.generated[0] != *saved.Generate {
		t.Fatalf("scan got %+v", env.stash.generated)
	}
}

// A pack: several videos, some in nested folders, with pictures, an .nfo and an
// empty file. Everything is copied and verified, every video checked, and the
// whole tree moved as it was.
func TestMultiFileTorrentWithNestedVideosAndPictures(t *testing.T) {
	env := newTestEnv(t)
	src := filepath.Join(t.TempDir(), "v.mkv")
	video := makeVideo(t, src)
	settings, _ := env.service.SettingsView(context.Background())
	settings.VideoCheck = VideoCheckQuick
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"Pack/a.mkv":                   video,
		"Pack/Season 1/b.mkv":          video,
		"Pack/Season 1/Extras/c.mkv":   video,
		"Pack/Pictures/cover.jpg":      []byte("\xff\xd8 not really a jpeg"),
		"Pack/Pictures/Set 2/0001.png": pattern(4000, 9),
		"Pack/info.nfo":                []byte("info"),
		"Pack/Season 1/empty.txt":      {},
	}
	env.finished(t, "m1", "Pack", files)
	env.call(t, "POST", "/torrents/m1/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()

	c := env.copyOf(t, "m1")
	if c.Status != StatusDone || !c.Verified || c.VideoCheck != "3 videos ok" {
		t.Fatalf("copy: %+v", c)
	}
	for rel, data := range files {
		got, err := os.ReadFile(filepath.Join(env.dest.Final, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s in the library: %v (%d bytes, want %d)", rel, err, len(got), len(data))
		}
	}
	var report Report
	env.call(t, "GET", "/torrents/m1/report", nil, &report)
	if len(report.Files) != len(files) || len(report.Videos) != 3 {
		t.Fatalf("report: %d files, %d videos", len(report.Files), len(report.Videos))
	}
	if len(env.stash.scanned) != 1 || env.stash.scanned[0] != filepath.Join(env.dest.Final, "Pack") {
		t.Errorf("scanned %v", env.stash.scanned)
	}
}

// A torrent with no video (a picture set) copies, verifies and moves; the video
// check is skipped and says so.
func TestTorrentWithoutVideoSkipsTheVideoCheck(t *testing.T) {
	env := newTestEnv(t)
	settings, _ := env.service.SettingsView(context.Background())
	settings.VideoCheck = VideoCheckFull
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "p1", "Photos", map[string][]byte{
		"Photos/001.jpg": pattern(3000, 1), "Photos/Set B/002.jpg": pattern(2000, 2)})
	env.finished(t, "p2", "one.jpg", map[string][]byte{"one.jpg": pattern(1500, 3)}) // a single file
	for _, h := range []string{"p1", "p2"} {
		env.call(t, "POST", "/torrents/"+h+"/copy", map[string]string{"destination": "E drive"}, nil)
	}
	env.service.waitIdle()
	for _, h := range []string{"p1", "p2"} {
		if c := env.copyOf(t, h); c.Status != StatusDone || !c.Verified || c.VideoCheck != "skipped: no videos" {
			t.Fatalf("%s: %+v", h, c)
		}
	}
	if _, err := os.Stat(filepath.Join(env.dest.Final, "Photos", "Set B", "002.jpg")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(env.dest.Final, "one.jpg")); err != nil {
		t.Error(err)
	}

	// with the check off, it says off
	settings.VideoCheck = VideoCheckOff
	if _, err := env.service.SaveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "p3", "More", map[string][]byte{"More/x.mkv": []byte("not checked")})
	env.call(t, "POST", "/torrents/p3/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	if c := env.copyOf(t, "p3"); c.Status != StatusDone || c.VideoCheck != "off" {
		t.Fatalf("p3: %+v", c)
	}
}

// The speed limit caps the total of copies running at once, roughly.
func TestSpeedLimitCapsAllCopiesTogether(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	settings, _ := env.service.SettingsView(ctx)
	settings.CopyParallel = 2
	settings.CopySpeedLimit = 1 // MB/s
	if _, err := env.service.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "s1", "One", map[string][]byte{"One/a.bin": pattern(768<<10, 1)})
	env.finished(t, "s2", "Two", map[string][]byte{"Two/b.bin": pattern(768<<10, 2)})
	started := time.Now()
	for _, h := range []string{"s1", "s2"} {
		env.call(t, "POST", "/torrents/"+h+"/copy", map[string]string{"destination": "E drive"}, nil)
	}
	env.service.waitIdle()
	took := time.Since(started)
	for _, h := range []string{"s1", "s2"} {
		if c := env.copyOf(t, h); c.Status != StatusDone {
			t.Fatalf("%s: %+v", h, c)
		}
	}
	// 1.5 MB at 1 MB/s, less the first 256 KB burst: about 1.25 s, whatever the split
	if took < 1100*time.Millisecond || took > 4*time.Second {
		t.Errorf("1.5 MB at a 1 MB/s limit took %s", took)
	}

	// unlimited again: the same again is quick
	settings.CopySpeedLimit = 0
	if _, err := env.service.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	env.finished(t, "s3", "Three", map[string][]byte{"Three/c.bin": pattern(1536<<10, 3)})
	started = time.Now()
	env.call(t, "POST", "/torrents/s3/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()
	if took := time.Since(started); took > time.Second {
		t.Errorf("unlimited copy took %s", took)
	}

	// a negative limit is saved as unlimited
	settings.CopySpeedLimit = -3
	saved, _ := env.service.SaveSettings(ctx, settings)
	if saved.CopySpeedLimit != 0 {
		t.Errorf("negative limit saved as %v", saved.CopySpeedLimit)
	}
}

func TestIdentifyDefaultsOnAndReachesTheScan(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	settings, _ := env.service.SettingsView(ctx)
	if settings.Identify == nil || !*settings.Identify {
		t.Fatalf("never-set identify: %v", settings.Identify)
	}
	env.finished(t, "i1", "id1.mp4", map[string][]byte{"id1.mp4": []byte("one")})
	env.call(t, "POST", "/torrents/i1/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()

	off := false
	settings.Identify = &off
	if _, err := env.service.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	settings.Identify = nil // a PUT without it keeps it off
	saved, _ := env.service.SaveSettings(ctx, settings)
	if saved.Identify == nil || *saved.Identify {
		t.Fatalf("identify after a PUT without it: %v", saved.Identify)
	}
	env.finished(t, "i2", "id2.mp4", map[string][]byte{"id2.mp4": []byte("two")})
	env.call(t, "POST", "/torrents/i2/copy", map[string]string{"destination": "E drive"}, nil)
	env.service.waitIdle()

	env.stash.mu.Lock()
	defer env.stash.mu.Unlock()
	if len(env.stash.identified) != 2 || !env.stash.identified[0] || env.stash.identified[1] {
		t.Fatalf("identify per scan: %v", env.stash.identified)
	}
}
