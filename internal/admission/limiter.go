package admission

import (
	"context"
	"errors"
	"sync"
)

var ErrOverloaded = errors.New("backend overloaded")

type Limiter struct {
	active chan struct{}
	total  chan struct{}
}

func NewLimiter(n, q int) *Limiter {
	if n <= 0 || q < 0 {
		panic("invalid admission limits")
	}

	return &Limiter{
		active: make(chan struct{}, n),
		total:  make(chan struct{}, n+q),
	}
}

func (l *Limiter) Acquire(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	select {
	case l.total <- struct{}{}:
	default:
		return nil, ErrOverloaded
	}

	select {
	case l.active <- struct{}{}:
	case <-ctx.Done():
		<-l.total
		return nil, ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		<-l.active
		<-l.total
		return nil, err
	}

	var once sync.Once

	release := func() {
		once.Do(func() {
			<-l.active
			<-l.total
		})
	}

	return release, nil
}
