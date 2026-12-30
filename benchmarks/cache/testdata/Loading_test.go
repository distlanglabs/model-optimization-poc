package cache_test

import (
	"cache"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoading(t *testing.T) {
	c := cache.New[int, int](8)
	bg := context.Background()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	load := func() (int, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return 42, nil
	}
	leader := make(chan error, 1)
	go func() { _, e := c.GetOrLoad(ctx, 1, load); leader <- e }()
	<-started
	done := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		go func() { v, e := c.GetOrLoad(bg, 1, load); done <- v == 42 && e == nil }()
	}
	if v, e := c.GetOrLoad(bg, 2, func() (int, error) { return 7, nil }); v != 7 || e != nil {
		t.Fatal("independent")
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-leader:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked")
	}
	close(release)
	for i := 0; i < 8; i++ {
		if !<-done {
			t.Fatal("waiter")
		}
	}
	if v, e := c.GetOrLoad(bg, 1, load); v != 42 || e != nil || calls.Load() != 1 {
		t.Fatal("duplicate")
	}
	if _, e := c.GetOrLoad(ctx, 3, load); !errors.Is(e, context.Canceled) || calls.Load() != 1 {
		t.Fatal("pre-canceled")
	}
	boom := errors.New("failed")
	if _, e := c.GetOrLoad(bg, 4, func() (int, error) { return 0, boom }); !errors.Is(e, boom) {
		t.Fatal("error")
	}
	if v, e := c.GetOrLoad(bg, 4, load); e != nil || v != 42 {
		t.Fatal("retry")
	}
}
