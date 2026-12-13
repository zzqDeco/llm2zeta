package app

import "context"

// Limiter bounds concurrent in-flight upstream inference requests while
// honoring caller context cancellation.
type Limiter struct {
	sem chan struct{}
}

func NewLimiter(limit int) *Limiter {
	if limit <= 0 {
		return &Limiter{}
	}
	return &Limiter{sem: make(chan struct{}, limit)}
}

// Acquire blocks until a slot is available or ctx is canceled.
func (l *Limiter) Acquire(ctx context.Context) (func(), error) {
	if l == nil || l.sem == nil {
		return func() {}, nil
	}
	select {
	case l.sem <- struct{}{}:
		released := false
		return func() {
			if !released {
				released = true
				<-l.sem
			}
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
