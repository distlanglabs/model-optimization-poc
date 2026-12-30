package cache_test

import (
	"cache"
	"testing"
	"time"
)

func TestExpiry(t *testing.T) {
	now := time.Unix(100, 0)
	c := cache.NewWithClock[int, int](2, func() time.Time { return now })
	c.SetWithTTL(1, 1, time.Second)
	now = now.Add(time.Second - 1)
	if _, ok := c.Get(1); !ok {
		t.Fatal("early")
	}
	now = now.Add(1)
	if _, ok := c.Get(1); ok {
		t.Fatal("deadline")
	}
	c.SetWithTTL(2, 2, -1)
	c.SetWithTTL(3, 3, time.Second)
	now = now.Add(time.Hour)
	c.Set(4, 4)
	if _, ok := c.Get(2); !ok {
		t.Fatal("evicted live")
	}
	c.SetWithTTL(2, 2, time.Second)
	c.Set(2, 7)
	now = now.Add(time.Hour)
	if v, ok := c.Get(2); !ok || v != 7 {
		t.Fatal("stale expiry")
	}
}
