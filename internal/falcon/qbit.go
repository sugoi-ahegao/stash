package falcon

// A small qBittorrent Web API (v2) client: log in, add a torrent, list finished ones.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Torrent is a torrent in qBittorrent.
type Torrent struct {
	Hash        string    `json:"hash"`
	HashV1      string    `json:"-"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	ContentPath string    `json:"contentPath"`
	SavePath    string    `json:"savePath"`
	AddedOn     time.Time `json:"addedOn"`
	CompletedOn time.Time `json:"completedOn"`
	State       string    `json:"state"`
	Progress    float64   `json:"progress"`
	Finished    bool      `json:"finished"`
}

type qbitClient struct {
	mu       sync.Mutex
	base     string
	username string
	password string
	http     *http.Client
	loggedIn bool
}

func newQbitClient(base, username, password string) *qbitClient {
	jar, _ := cookiejar.New(nil)
	return &qbitClient{
		base:     strings.TrimRight(base, "/"),
		username: username,
		password: password,
		http:     &http.Client{Jar: jar, Timeout: 30 * time.Second},
	}
}

var errQbitForbidden = errors.New("qBittorrent refused the login")

func (c *qbitClient) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	// qBittorrent's CSRF check wants Referer/Origin to match its own host.
	req.Header.Set("Referer", c.base)
	req.Header.Set("Origin", c.base)
	return req, nil
}

func (c *qbitClient) login(ctx context.Context) error {
	form := url.Values{"username": {c.username}, "password": {c.password}}
	req, err := c.newRequest(ctx, http.MethodPost, "/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("reaching qBittorrent: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w: too many failed logins, IP banned for a while", errQbitForbidden)
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "Ok." {
		return fmt.Errorf("%w: wrong username or password", errQbitForbidden)
	}
	c.loggedIn = true
	return nil
}

// do sends a request, logging in first or again when the session has expired.
func (c *qbitClient) do(ctx context.Context, method, path string, contentType string, body []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if !c.loggedIn {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
		}
		req, err := c.newRequest(ctx, method, path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("reaching qBittorrent: %w", err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusForbidden && attempt == 0 {
			c.loggedIn = false
			continue
		}
		if resp.StatusCode != http.StatusOK {
			msg := strings.TrimSpace(string(data))
			if msg == "" {
				msg = resp.Status
			}
			return nil, fmt.Errorf("qBittorrent %s: %s", path, msg)
		}
		return data, nil
	}
	return nil, errQbitForbidden
}

func (c *qbitClient) Version(ctx context.Context) (string, error) {
	data, err := c.do(ctx, http.MethodGet, "/api/v2/app/version", "", nil)
	return strings.TrimSpace(string(data)), err
}

// AddRequest is one torrent to add: a magnet link or .torrent bytes.
type AddRequest struct {
	Magnet   string
	Torrent  []byte
	Filename string
	SavePath string
	Stopped  bool
}

func (c *qbitClient) Add(ctx context.Context, add AddRequest) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if add.Magnet != "" {
		_ = w.WriteField("urls", add.Magnet)
	} else {
		name := add.Filename
		if name == "" {
			name = "falcon.torrent"
		}
		part, err := w.CreateFormFile("torrents", name)
		if err != nil {
			return err
		}
		if _, err := part.Write(add.Torrent); err != nil {
			return err
		}
	}
	_ = w.WriteField("savepath", add.SavePath)
	stopped := fmt.Sprint(add.Stopped)
	_ = w.WriteField("stopped", stopped) // qBittorrent 5
	_ = w.WriteField("paused", stopped)  // qBittorrent 4
	if err := w.Close(); err != nil {
		return err
	}
	data, err := c.do(ctx, http.MethodPost, "/api/v2/torrents/add", w.FormDataContentType(), buf.Bytes())
	if err != nil {
		return err
	}
	// qBittorrent answers 200 "Fails." when it rejects the torrent (bad file, a duplicate).
	if strings.TrimSpace(string(data)) == "Fails." {
		return errors.New("qBittorrent didn't add it (already added, or not a valid torrent)")
	}
	return nil
}

type qbitTorrent struct {
	Hash         string  `json:"hash"`
	InfohashV1   string  `json:"infohash_v1"` // differs from hash for a hybrid torrent
	Name         string  `json:"name"`
	Size         int64   `json:"size"`
	TotalSize    int64   `json:"total_size"`
	ContentPath  string  `json:"content_path"`
	SavePath     string  `json:"save_path"`
	AddedOn      int64   `json:"added_on"`
	CompletionOn int64   `json:"completion_on"`
	Progress     float64 `json:"progress"`
	State        string  `json:"state"`
}

// Torrents lists every torrent; Finished marks those done downloading.
func (c *qbitClient) Torrents(ctx context.Context) ([]Torrent, error) {
	data, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/info", "", nil)
	if err != nil {
		return nil, err
	}
	var raw []qbitTorrent
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("reading qBittorrent's torrent list: %w", err)
	}
	torrents := make([]Torrent, 0, len(raw))
	for _, t := range raw {
		size := t.Size
		if size == 0 {
			size = t.TotalSize
		}
		var added, completed time.Time
		if t.AddedOn > 0 {
			added = time.Unix(t.AddedOn, 0).UTC()
		}
		finished := t.Progress >= 1
		if finished && t.CompletionOn > 0 {
			completed = time.Unix(t.CompletionOn, 0).UTC()
		}
		torrents = append(torrents, Torrent{
			Hash: t.Hash, HashV1: t.InfohashV1, Name: t.Name, Size: size, ContentPath: t.ContentPath,
			SavePath: t.SavePath, AddedOn: added, CompletedOn: completed, State: t.State,
			Progress: t.Progress, Finished: finished,
		})
	}
	return torrents, nil
}
