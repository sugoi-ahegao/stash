package falcon

// Copying a finished torrent from the Pi over SFTP. Resumable: each file
// continues from the size of its partial copy in staging.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// sshConfig is what dialing the Pi needs, taken from Settings.
type sshConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	KeyPath  string
	// HostKey is the pinned key ("<type> <base64>"); empty trusts the first one seen.
	HostKey string
}

func (s Settings) ssh() sshConfig {
	return sshConfig{Host: s.SSHHost, Port: s.SSHPort, User: s.SSHUser, Password: s.SSHPassword,
		KeyPath: s.SSHKeyPath, HostKey: s.SSHHostKey}
}

func marshalHostKey(key ssh.PublicKey) string {
	return key.Type() + " " + base64.StdEncoding.EncodeToString(key.Marshal())
}

// dialSFTP connects and returns the SSH and SFTP clients, and the host key seen
// (to pin it).
func dialSFTP(ctx context.Context, cfg sshConfig) (*ssh.Client, *sftp.Client, string, error) {
	var auth []ssh.AuthMethod
	if cfg.KeyPath != "" {
		pem, err := os.ReadFile(cfg.KeyPath)
		if err != nil {
			return nil, nil, "", fmt.Errorf("reading the SSH key: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(pem)
		if err != nil {
			return nil, nil, "", fmt.Errorf("reading the SSH key: %w", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if cfg.Password != "" {
		auth = append(auth, ssh.Password(cfg.Password))
	}
	if len(auth) == 0 {
		return nil, nil, "", errors.New("no SSH key or password is set in Falcon's settings")
	}

	var seen string
	config := &ssh.ClientConfig{
		User: cfg.User,
		Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = marshalHostKey(key)
			if cfg.HostKey != "" && seen != cfg.HostKey {
				return errors.New("the Pi's SSH host key changed since Falcon first connected; " +
					"if that's expected, reset the host key in Falcon's settings")
			}
			return nil
		},
		Timeout: 15 * time.Second,
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := net.Dialer{Timeout: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, "", fmt.Errorf("reaching %s: %w", addr, err)
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		conn.Close()
		return nil, nil, seen, fmt.Errorf("SSH login to %s: %w", addr, err)
	}
	sshClient := ssh.NewClient(sshConn, chans, reqs)
	client, err := sftp.NewClient(sshClient)
	if err != nil {
		sshClient.Close()
		return nil, nil, seen, fmt.Errorf("starting SFTP: %w", err)
	}
	return sshClient, client, seen, nil
}

type remoteFile struct {
	rel  string // slash-separated, relative to the copied item's parent
	size int64
}

// listRemote lists the files of remotePath (a file or a folder), relative to its parent.
func listRemote(client *sftp.Client, remotePath string) ([]remoteFile, error) {
	parent := path.Dir(remotePath)
	var files []remoteFile
	walker := client.Walk(remotePath)
	for walker.Step() {
		if err := walker.Err(); err != nil {
			return nil, err
		}
		info := walker.Stat()
		if !info.Mode().IsRegular() {
			continue
		}
		rel := strings.TrimPrefix(walker.Path(), parent+"/")
		files = append(files, remoteFile{rel: rel, size: info.Size()})
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("nothing to copy at %s", remotePath)
	}
	return files, nil
}

// copyProgress reports bytes copied so far out of the total.
type copyProgress func(done, total int64)

// copyTree copies remotePath (a file or folder on the Pi) into localDir, so it
// ends up at localDir/<base of remotePath>. Files already complete are skipped and
// partial ones continue from their size. It stops when ctx is cancelled.
func copyTree(ctx context.Context, client *sftp.Client, remotePath, localDir string, progress copyProgress) error {
	files, err := listRemote(client, remotePath)
	if err != nil {
		return err
	}
	parent := path.Dir(remotePath)

	var total, done int64
	for _, f := range files {
		total += f.size
		if info, err := os.Stat(filepath.Join(localDir, filepath.FromSlash(f.rel))); err == nil {
			done += min(info.Size(), f.size)
		}
	}
	progress(done, total)

	var lastReport time.Time
	report := func(n int64) {
		done += n
		if time.Since(lastReport) > 500*time.Millisecond {
			lastReport = time.Now()
			progress(done, total)
		}
	}

	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		local := filepath.Join(localDir, filepath.FromSlash(f.rel))
		if err := copyFile(ctx, client, parent+"/"+f.rel, local, f.size, report); err != nil {
			return err
		}
	}
	progress(done, total)
	return nil
}

func copyFile(ctx context.Context, client *sftp.Client, remote, local string, size int64, report func(int64)) error {
	var offset int64
	exists := false
	if info, err := os.Stat(local); err == nil {
		offset, exists = info.Size(), true
	}
	if offset == size && exists {
		return nil
	}
	if size == 0 {
		// an empty file (a torrent's placeholder or .nfo): nothing to read, but
		// it must exist in staging for the verify and the move
		if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
			return err
		}
		return os.WriteFile(local, nil, 0o644)
	}
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		return err
	}
	if offset > size {
		// a partial file bigger than the source isn't a partial of it: start again
		report(-size)
		offset = 0
		if err := os.Truncate(local, 0); err != nil {
			return err
		}
	}

	src, err := client.Open(remote)
	if err != nil {
		return fmt.Errorf("opening %s on the Pi: %w", remote, err)
	}
	defer src.Close()
	if _, err := src.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	dst, err := os.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := src.WriteTo(&ctxWriter{ctx: ctx, w: dst, report: report})
	closeErr := dst.Close()
	if copyErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("copying %s: %w", remote, copyErr)
	}
	if closeErr != nil {
		return closeErr
	}
	if info, err := os.Stat(local); err != nil || info.Size() != size {
		return fmt.Errorf("copying %s: ended at the wrong size", remote)
	}
	return nil
}

// ctxWriter stops a copy when ctx is cancelled and reports each write.
type ctxWriter struct {
	ctx    context.Context
	w      io.Writer
	report func(int64)
}

func (c *ctxWriter) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	// the speed limit (throttle.go): the Pi's upload is what's limited, and the
	// reads ahead of this write are bounded, so waiting here slows them too
	if err := waitThrottle(c.ctx, len(p)); err != nil {
		return 0, err
	}
	n, err := c.w.Write(p)
	c.report(int64(n))
	return n, err
}

// sftpClient is a connection to the Pi, as the copy job uses it.
type sftpClient interface {
	CopyTree(ctx context.Context, remotePath, localDir string, progress copyProgress) error
	// List is the files of remotePath (a file or folder), relative to its parent.
	List(remotePath string) ([]remoteFile, error)
	// RemoteSHA256 hashes a file on the Pi, there (lower-case hex).
	RemoteSHA256(ctx context.Context, path string) (string, error)
	Stat(path string) (os.FileInfo, error)
	Close() error
}

type sftpConn struct {
	ssh    *ssh.Client
	client *sftp.Client
}

func (c sftpConn) List(remotePath string) ([]remoteFile, error) {
	return listRemote(c.client, remotePath)
}

// RemoteSHA256 runs sha256sum on the Pi over the same SSH connection.
func (c sftpConn) RemoteSHA256(ctx context.Context, p string) (string, error) {
	session, err := c.ssh.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	stop := context.AfterFunc(ctx, func() { session.Close() })
	defer stop()
	out, err := session.Output("sha256sum -b -- " + shellQuote(p))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("sha256sum on the Pi: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", fmt.Errorf("sha256sum on the Pi said %q", strings.TrimSpace(string(out)))
	}
	return strings.ToLower(fields[0]), nil
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (c sftpConn) CopyTree(ctx context.Context, remotePath, localDir string, progress copyProgress) error {
	// closing the connection is what interrupts a read already in flight
	stop := context.AfterFunc(ctx, func() { c.client.Close() })
	defer stop()
	return copyTree(ctx, c.client, remotePath, localDir, progress)
}

func (c sftpConn) Stat(p string) (os.FileInfo, error) { return c.client.Stat(p) }
func (c sftpConn) Close() error {
	c.client.Close()
	return c.ssh.Close()
}

func dialSFTPClient(ctx context.Context, cfg sshConfig) (sftpClient, string, error) {
	sshClient, client, seen, err := dialSFTP(ctx, cfg)
	if err != nil {
		return nil, seen, err
	}
	return sftpConn{ssh: sshClient, client: client}, seen, nil
}
