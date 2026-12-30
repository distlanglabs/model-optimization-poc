package cache_test

import (
	"cache"
	"testing"
)

func TestLRU(t *testing.T) {
	c := cache.New[int, int](2)
	c.Set(1, 1)
	c.Set(2, 2)
	c.Get(1)
	c.Set(3, 3)
	if _, ok := c.Get(2); ok {
		t.Fatal("get promotion")
	}
	c.Set(1, 4)
	c.Set(5, 5)
	if _, ok := c.Get(3); ok {
		t.Fatal("set promotion")
	}
	if v, ok := c.Get(1); !ok || v != 4 {
		t.Fatal("replacement")
	}
	c.Delete(1)
	c.Set(6, 6)
	if _, ok := c.Get(5); !ok {
		t.Fatal("stale eviction")
	}
}
