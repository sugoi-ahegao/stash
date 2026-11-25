package falcon

// Planned copies: a destination picked when a torrent is added (from the
// extension's toast) or on the page, before it finishes. The poller starts the
// copy when qBittorrent says it has finished; the plan is then removed, so a
// torrent is copied once. Plans live in falcon.sqlite and survive restarts.
//
// The default destination (Settings.DefaultDestination) is a plan too: each poll
// gives every listed torrent that hasn't finished, and has no plan and no copy,
// a PlanDefault plan. Those follow the setting (re-pointed when it changes, removed
// when it's unset). A pick replaces one; "No copy" leaves a PlanNone plan so the
// default doesn't come back. Torrents that had finished before the default was
// set are never planned by it.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/stashapp/stash/pkg/logger"
)

// PlanResult is a torrent's plan after a change, and its copy if the change
// started one (the torrent had already finished).
type PlanResult struct {
	Plan *Plan `json:"plan"`
	Copy *Copy `json:"copy"`
}

// SetPlan plans a copy of a torrent to a destination, or copies it now if it
// has already finished.
func (s *Service) SetPlan(ctx context.Context, hash, name, destination string) (PlanResult, error) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" {
		return PlanResult{}, errors.New("no torrent hash")
	}
	settings, err := s.settings(ctx)
	if err != nil {
		return PlanResult{}, err
	}
	if _, ok := settings.destination(destination); !ok {
		return PlanResult{}, fmt.Errorf("no destination named %q in Falcon's settings", destination)
	}
	existing, err := s.store.Copy(ctx, hash)
	if err != nil {
		return PlanResult{}, err
	}
	if existing != nil {
		s.withJob(existing)
		return PlanResult{Copy: existing}, fmt.Errorf("already copied to %s (%s)", existing.Destination, existing.Status)
	}
	if t, ok := s.torrent(hash); ok && name == "" {
		name = t.Name
	}
	if err := s.store.PutPlan(ctx, &Plan{Hash: hash, Name: name, Destination: destination, Source: PlanPicked}); err != nil {
		return PlanResult{}, err
	}
	if err := s.applyPlans(ctx); err != nil {
		logger.Warnf("falcon: %v", err)
	}
	return s.planResult(ctx, hash)
}

// ClearPlan removes a torrent's plan: "No copy". With a default destination set
// it leaves a PlanNone plan, so the default isn't planned again.
func (s *Service) ClearPlan(ctx context.Context, hash string) error {
	hash = strings.ToLower(hash)
	settings, err := s.settings(ctx)
	if err != nil {
		return err
	}
	if settings.DefaultDestination == "" {
		return s.store.DeletePlan(ctx, hash)
	}
	return s.store.PutPlan(ctx, &Plan{Hash: hash, Source: PlanNone})
}

// planDefault gives a torrent just added the default destination, if one is set
// and it has no plan or copy yet; it returns the destination planned, or "".
func (s *Service) planDefault(ctx context.Context, settings Settings, hash, name string) (string, error) {
	if settings.DefaultDestination == "" || hash == "" {
		return "", nil
	}
	if p, err := s.store.Plan(ctx, hash); err != nil || p != nil {
		if p != nil && p.Destination != "" {
			return p.Destination, err
		}
		return "", err
	}
	if c, err := s.store.Copy(ctx, hash); err != nil || c != nil {
		return "", err
	}
	err := s.store.PutPlan(ctx, &Plan{Hash: hash, Name: name, Destination: settings.DefaultDestination, Source: PlanDefault})
	if err != nil {
		return "", err
	}
	return settings.DefaultDestination, nil
}

// syncDefaultPlans re-points PlanDefault plans at the current default (or drops
// them if there's none), and plans the default for every listed torrent that
// hasn't finished and has no plan or copy.
func (s *Service) syncDefaultPlans(ctx context.Context, settings Settings) error {
	plans, err := s.store.Plans(ctx)
	if err != nil {
		return err
	}
	planned := map[string]bool{}
	for i := range plans {
		p := &plans[i]
		planned[p.Hash] = true
		if p.Source != PlanDefault || p.Destination == settings.DefaultDestination {
			continue
		}
		if settings.DefaultDestination == "" {
			if err := s.store.DeletePlan(ctx, p.Hash); err != nil {
				return err
			}
			continue
		}
		p.Destination = settings.DefaultDestination
		p.Note = ""
		if err := s.store.PutPlan(ctx, p); err != nil {
			return err
		}
	}
	if settings.DefaultDestination == "" {
		return nil
	}
	s.mu.Lock()
	var waiting []Torrent
	for _, t := range s.torrents {
		if !t.Finished && !planned[t.Hash] {
			waiting = append(waiting, t)
		}
	}
	s.mu.Unlock()
	for _, t := range waiting {
		if _, err := s.planDefault(ctx, settings, t.Hash, t.Name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) planResult(ctx context.Context, hash string) (PlanResult, error) {
	var result PlanResult
	var err error
	if result.Plan, err = s.store.Plan(ctx, hash); err != nil {
		return result, err
	}
	if result.Copy, err = s.store.Copy(ctx, hash); err != nil {
		return result, err
	}
	if result.Copy != nil {
		s.withJob(result.Copy)
	}
	return result, nil
}

// applyPlans clears plans whose destination is gone, and starts the copy for
// each planned torrent the last poll saw finished.
func (s *Service) applyPlans(ctx context.Context) error {
	settings, err := s.settings(ctx)
	if err != nil {
		return err
	}
	if err := s.syncDefaultPlans(ctx, settings); err != nil {
		return err
	}
	plans, err := s.store.Plans(ctx)
	if err != nil {
		return err
	}
	for i := range plans {
		p := &plans[i]
		if p.Destination == "" {
			continue
		}
		if _, ok := settings.destination(p.Destination); !ok {
			p.Note = fmt.Sprintf("planned for %q, which was removed from the destinations", p.Destination)
			p.Destination = ""
			if err := s.store.PutPlan(ctx, p); err != nil {
				return err
			}
			continue
		}
		t, ok := s.torrent(p.Hash)
		if !ok || !t.Finished {
			continue
		}
		existing, err := s.store.Copy(ctx, p.Hash)
		if err != nil {
			return err
		}
		if existing == nil {
			if _, err := s.StartCopy(ctx, p.Hash, p.Destination); err != nil {
				p.Note = "couldn't start the copy: " + err.Error()
				if err := s.store.PutPlan(ctx, p); err != nil {
					return err
				}
				continue
			}
			logger.Infof("falcon: %q finished; copying to %s as planned", t.Name, p.Destination)
		}
		if err := s.store.DeletePlan(ctx, p.Hash); err != nil {
			return err
		}
	}
	return nil
}
