package execution

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := newLimiter()
	now := time.Now()
	l.now = func() time.Time { return now }
	a, ok := l.acquire("a")
	if !ok {
		t.Fatal("first job rejected")
	}
	if _, ok = l.acquire("a"); ok {
		t.Fatal("concurrent user job accepted")
	}
	b, ok := l.acquire("b")
	if !ok {
		t.Fatal("second job rejected")
	}
	if _, ok = l.acquire("c"); ok {
		t.Fatal("global limit exceeded")
	}
	a()
	b()
	for i := 1; i < 12; i++ {
		release, ok := l.acquire("a")
		if !ok {
			t.Fatal("premature limit")
		}
		release()
	}
	if _, ok = l.acquire("a"); ok {
		t.Fatal("rate limit bypassed")
	}
	now = now.Add(time.Minute)
	release, ok := l.acquire("a")
	if !ok {
		t.Fatal("limit did not reset")
	}
	release()
	for i := 0; i < 4095; i++ {
		release, ok := l.acquire(fmt.Sprint(i))
		if !ok {
			t.Fatal("premature map bound")
		}
		release()
	}
	if _, ok = l.acquire("overflow"); ok {
		t.Fatal("unbounded map")
	}
}
