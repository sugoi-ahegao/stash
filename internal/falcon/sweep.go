package falcon

// Torrents deleted in qBittorrent leave Falcon too. A torrent that Falcon knows
// (a copy or a plan) and qBittorrent no longer lists, on two successful polls in
// a row, is forgotten: its plan goes, a running copy is cancelled, staged files
// are deleted. A copy already in the library only loses its row: the files in
// the final folder and Stash are never touched.
//
// Guards against a false "deleted": only polls that succeeded count (a login
// error or an offline Pi doesn't), an empty list counts for nothing, and the
// count of misses lives in memory, so a restart starts it again.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/stashapp/stash/pkg/logger"
)

// missesToForget is how many successful polls in a row must miss a torrent.
const missesToForget = 2

// sweepMissing counts misses after a successful poll and forgets what has
// missed enough. listed is that poll's torrents.
func (s *Service) sweepMissing(ctx context.Context, listed []Torrent) error {
	if len(listed) == 0 {
		return nil // an empty list is more likely a hiccup than every torrent deleted
	}
	present := make(map[string]bool, len(listed))
	for _, t := range listed {
		present[t.Hash] = true
	}
	known := map[string]bool{}
	copies, err := s.store.Copies(ctx)
	if err != nil {
		return err
	}
	for _, c := range copies {
		known[c.Hash] = true
	}
	plans, err := s.store.Plans(ctx)
	if err != nil {
		return err
	}
	for _, p := range plans {
		known[p.Hash] = true
	}

	var gone []string
	s.mu.Lock()
	for hash := range s.missing {
		if present[hash] || !known[hash] {
			delete(s.missing, hash)
		}
	}
	for hash := range known {
		if present[hash] {
			continue
		}
		s.missing[hash]++
		if s.missing[hash] >= missesToForget {
			gone = append(gone, hash)
			delete(s.missing, hash)
		}
	}
	s.mu.Unlock()

	for _, hash := range gone {
		if err := s.forgetDeleted(ctx, hash); err != nil {
			logger.Errorf("falcon: forgetting deleted torrent %s: %v", hash, err)
		}
	}
	return nil
}

// forgetDeleted removes what Falcon has of a torrent deleted in qBittorrent.
func (s *Service) forgetDeleted(ctx context.Context, hash string) error {
	if err := s.store.DeletePlan(ctx, hash); err != nil {
		return err
	}
	c, err := s.store.Copy(ctx, hash)
	if err != nil || c == nil {
		return err
	}

	s.mu.Lock()
	r := s.runs[hash]
	s.mu.Unlock()
	if r != nil {
		if _, err := s.PauseCopy(ctx, hash); err != nil {
			return err
		}
		s.mu.Lock()
		_, still := s.runs[hash]
		s.mu.Unlock()
		if still {
			return errors.New("its copy didn't stop; trying again next poll")
		}
		if c, err = s.store.Copy(ctx, hash); err != nil || c == nil {
			return err
		}
	}

	s.copyMu.Lock()
	defer s.copyMu.Unlock()
	if c.Status != StatusDone {
		if err := removeStaged(c); err != nil {
			return err
		}
		logger.Infof("falcon: %q was deleted in qBittorrent; deleted its staged copy", c.Name)
	} else {
		logger.Infof("falcon: %q was deleted in qBittorrent; its copy in the library stays", c.Name)
	}
	return s.store.ForgetCopy(ctx, hash)
}

// removeStaged deletes a copy's staged files, refusing any path that isn't an
// item inside a staging folder.
func removeStaged(c *Copy) error {
	p := filepath.Clean(c.StagingPath)
	base := filepath.Base(p)
	if c.StagingPath == "" || base == "." || base == ".." || base == string(filepath.Separator) ||
		filepath.Dir(p) == p {
		return fmt.Errorf("won't delete %q: not a staged item", c.StagingPath)
	}
	if err := os.RemoveAll(p); err != nil {
		return fmt.Errorf("deleting %s: %w", p, err)
	}
	return nil
}
