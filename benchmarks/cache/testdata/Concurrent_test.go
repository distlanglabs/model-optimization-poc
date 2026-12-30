package cache_test

import (
	"cache"
	"sync"
	"testing"
	"time"
)

func TestConcurrent(t *testing.T) {
	c := cache.New[int, int](64)
	var wg sync.WaitGroup
	for k := 0; k < 12; k++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.SetWithTTL(k, j, time.Minute)
				c.Get(100)
				c.Set(100, k)
				if v, ok := c.Get(k); !ok || v != j {
					t.Error("lost write")
					return
				}
				c.Delete(k)
			}
		}(k)
	}
	wg.Wait()
}
