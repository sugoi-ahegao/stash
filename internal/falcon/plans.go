package falcon

// Planned copies: a destination picked when a torrent is added (from the
// extension's toast) or on the page, before it finishes. The poller starts the
// copy when qBittorrent says it has finished; the plan is then removed, so a
// torrent is copied once. Plans live in falcon.sqlite and survive restarts.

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
	if err := s.store.PutPlan(ctx, &Plan{Hash: hash, Name: name, Destination: destination}); err != nil {
		return PlanResult{}, err
	}
	if err := s.applyPlans(ctx); err != nil {
		logger.Warnf("falcon: %v", err)
	}
	return s.planResult(ctx, hash)
}

// ClearPlan removes a torrent's plan.
func (s *Service) ClearPlan(ctx context.Context, hash string) error {
	return s.store.DeletePlan(ctx, strings.ToLower(hash))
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
	plans, err := s.store.Plans(ctx)
	if err != nil {
		return err
	}
	if len(plans) == 0 {
		return nil
	}
	settings, err := s.settings(ctx)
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
