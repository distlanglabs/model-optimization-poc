package cache_test

import (
	"cache"
	"testing"
)

func TestBasic(t *testing.T) {
	c := cache.New[string, int](4)
	c.Set("a", 1)
	c.Set("b", 0)
	c.Set("a", 2)
	if v, ok := c.Get("a"); !ok || v != 2 {
		t.Fatal("update")
	}
	c.Delete("a")
	c.Delete("a")
	if v, ok := c.Get("a"); ok || v != 0 {
		t.Fatal("delete")
	}
	if v, ok := c.Get("b"); !ok || v != 0 {
		t.Fatal("zero")
	}
	for _, n := range []int{0, -1} {
		d := cache.New[int, string](n)
		d.Set(1, "x")
		if _, ok := d.Get(1); ok {
			t.Fatal("capacity")
		}
	}
}
