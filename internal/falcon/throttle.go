package falcon

// The copy speed limit (Settings.CopySpeedLimit): one token bucket on the
// Service, shared by every copy running at once, so it caps the Pi's total
// SFTP upload however many copies run. Copies reach it through their context.

import (
	"context"
	"math"

	"golang.org/x/time/rate"
)

// mb is the limit's unit, the same as the page's sizes (1024-based).
const mb = 1 << 20

// throttleBurst is the most a copy may send at once; writes larger than it wait
// in pieces.
const throttleBurst = 256 << 10

func newThrottle() *rate.Limiter { return rate.NewLimiter(rate.Inf, throttleBurst) }

// setSpeedLimit applies a limit in MB/s; 0 or less is unlimited.
func (s *Service) setSpeedLimit(mbPerSecond float64) {
	if mbPerSecond <= 0 || math.IsNaN(mbPerSecond) {
		s.throttle.SetLimit(rate.Inf)
		return
	}
	s.throttle.SetLimit(rate.Limit(mbPerSecond * mb))
}

type throttleKey struct{}

func withThrottle(ctx context.Context, l *rate.Limiter) context.Context {
	return context.WithValue(ctx, throttleKey{}, l)
}

// waitThrottle waits until n bytes may be copied under ctx's limiter, if any.
func waitThrottle(ctx context.Context, n int) error {
	l, _ := ctx.Value(throttleKey{}).(*rate.Limiter)
	if l == nil || l.Limit() == rate.Inf {
		return nil
	}
	for n > 0 {
		take := min(n, throttleBurst)
		if err := l.WaitN(ctx, take); err != nil {
			return err
		}
		n -= take
	}
	return nil
}
