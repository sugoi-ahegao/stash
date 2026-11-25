package falcon

// Verifying a copy before it enters the library: every staged file must have
// the source's size and the same SHA-256. The Pi hashes its file (sha256sum over
// the copy's own SSH connection) while this PC hashes the staged one.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
)

// fileCheck is one verified file.
type fileCheck struct {
	Rel    string `db:"rel_path"`
	Size   int64  `db:"size"`
	SHA256 string `db:"sha256"`
}

// verifyError is a staged file that isn't the Pi's.
type verifyError struct {
	Rel   string
	Local string
	Why   string
}

func (e *verifyError) Error() string { return fmt.Sprintf("%s: %s", e.Rel, e.Why) }

// verifyTree checks every file of remotePath against its copy under localDir.
func verifyTree(ctx context.Context, conn sftpClient, remotePath, localDir string, progress copyProgress) ([]fileCheck, error) {
	files, err := conn.List(remotePath)
	if err != nil {
		return nil, err
	}
	parent := path.Dir(remotePath)
	var total, done int64
	for _, f := range files {
		total += f.size
	}
	progress(0, total)

	checks := make([]fileCheck, 0, len(files))
	for _, f := range files {
		local := filepath.Join(localDir, filepath.FromSlash(f.rel))
		info, err := os.Stat(local)
		if err != nil {
			return nil, &verifyError{Rel: f.rel, Local: local, Why: "missing from staging"}
		}
		if info.Size() != f.size {
			return nil, &verifyError{Rel: f.rel, Local: local,
				Why: fmt.Sprintf("size %d, but %d on the Pi", info.Size(), f.size)}
		}

		type result struct {
			sum string
			err error
		}
		remote := make(chan result, 1)
		go func() {
			sum, err := conn.RemoteSHA256(ctx, parent+"/"+f.rel)
			remote <- result{sum, err}
		}()
		base := done
		localSum, localErr := hashFile(ctx, local, func(n int64) { progress(base+n, total) })
		r := <-remote
		if localErr != nil {
			return nil, localErr
		}
		if r.err != nil {
			return nil, r.err
		}
		if localSum != r.sum {
			return nil, &verifyError{Rel: f.rel, Local: local, Why: "SHA-256 differs from the Pi's: the copy is corrupt"}
		}
		done += f.size
		progress(done, total)
		checks = append(checks, fileCheck{Rel: f.rel, Size: f.size, SHA256: localSum})
	}
	return checks, nil
}

// hashFile is a file's SHA-256 (lower-case hex), reporting bytes read.
func hashFile(ctx context.Context, name string, read func(int64)) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var n int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		m, err := f.Read(buf)
		if m > 0 {
			h.Write(buf[:m])
			n += int64(m)
			read(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
