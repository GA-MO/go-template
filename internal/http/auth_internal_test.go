package http

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestRejectedRequestsDoNotUseUpTokens(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	lim := rate.NewLimiter(rate.Limit(10.0/60), 10)
	for range 10 {
		if s := retryAfter(lim, now); s != 0 {
			t.Fatalf("within burst: retry after %d", s)
		}
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 2000 {
				retryAfter(lim, now)
			}
		})
	}
	wg.Wait()

	if s := retryAfter(lim, now); s != 6 {
		t.Errorf("after 16000 rejected requests: retry after %d, want 6", s)
	}
	if s := retryAfter(lim, now.Add(6*time.Second)); s != 0 {
		t.Errorf("after waiting 6s: retry after %d, want allowed", s)
	}
}

func BenchmarkIdentify(b *testing.B) {
	for _, n := range []int{1, 10, 100} {
		tokens := make([]string, n)
		for i := range tokens {
			tokens[i] = fmt.Sprintf("token-%04d-0123456789abcdef0123456789abcdef", i)
		}
		g := newTokenGuard(tokens, nil)
		header := "Bearer " + tokens[n-1]
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for b.Loop() {
				g.identify(header)
			}
		})
	}
}
