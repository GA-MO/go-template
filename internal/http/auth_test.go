package http_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GA-MO/go-template/internal/config"
	apihttp "github.com/GA-MO/go-template/internal/http"
)

const (
	tokenA = "token-a-0123456789abcdef"
	tokenB = "token-b-0123456789abcdef"
	hello  = `{"messages":[{"id":"m1","role":"user","parts":[{"type":"text","text":"hi"}]}]}`
)

func withTokens(raw string) func(*apihttp.Deps) {
	return func(d *apihttp.Deps) {
		cfg, err := config.Parse(func(k string) string {
			return map[string]string{"DATABASE_URL": "postgres://localhost/app", "API_TOKENS": raw}[k]
		})
		if err != nil {
			panic(err)
		}
		d.APITokens = cfg.APITokens
	}
}

type clock struct{ offset atomic.Int64 }

func (c *clock) now() time.Time {
	return time.Unix(1_800_000_000, 0).Add(time.Duration(c.offset.Load()))
}
func (c *clock) advance(d time.Duration) { c.offset.Add(int64(d)) }

func TestChatRejectsMissingOrWrongTokens(t *testing.T) {
	s := newServer(t, config.Production, true, withTokens(tokenA))
	cases := map[string][]string{
		"no header":            nil,
		"basic scheme":         {"Authorization", "Basic " + tokenA},
		"token scheme":         {"Authorization", "Token " + tokenA},
		"scheme only":          {"Authorization", "Bearer"},
		"empty token":          {"Authorization", "Bearer    "},
		"wrong token":          {"Authorization", "Bearer token-x-0123456789abcdef"},
		"token prefix":         {"Authorization", "Bearer " + tokenA[:10]},
		"token with extra":     {"Authorization", "Bearer " + tokenA + "x"},
		"two tokens":           {"Authorization", "Bearer " + tokenA + " " + tokenA},
		"token without scheme": {"Authorization", tokenA},
	}
	var details []string
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			r := s.do("POST", "/chat", hello, header...)
			p := decode[problem](t, r)
			if r.status != http.StatusUnauthorized || r.contentType != "application/problem+json" {
				t.Fatalf("status %d %s: %s", r.status, r.contentType, r.body)
			}
			if got := r.header.Get("WWW-Authenticate"); !strings.HasPrefix(got, "Bearer") {
				t.Errorf("WWW-Authenticate = %q", got)
			}
			if strings.Contains(string(r.body), "token-") {
				t.Errorf("response echoes a token: %s", r.body)
			}
			details = append(details, p.Detail)
		})
	}
	for _, d := range details {
		if d != details[0] {
			t.Errorf("401 details differ, so a caller can tell why its token failed: %q vs %q", d, details[0])
		}
	}
}

func TestChatAcceptsEveryConfiguredToken(t *testing.T) {
	s := newServer(t, config.Production, true, withTokens(" "+tokenA+" , "+tokenB+" ,"+tokenA))
	for _, h := range []string{"Bearer " + tokenA, "Bearer " + tokenB, "bearer " + tokenA, "Bearer   " + tokenB + "  "} {
		if r := s.do("POST", "/chat", hello, "Authorization", h); r.status != http.StatusOK {
			t.Errorf("%q: status %d: %s", h, r.status, r.body)
		}
	}
}

func TestChatRateLimitsEachToken(t *testing.T) {
	c := &clock{}
	s := newServer(t, config.Production, true, withTokens(tokenA+","+tokenB), func(d *apihttp.Deps) {
		d.ChatRateLimit = 2
		d.Now = c.now
	})
	send := func(token string) response {
		t.Helper()
		return s.do("POST", "/chat", hello, "Authorization", "Bearer "+token)
	}
	expectLimited := func(retryAfter string) {
		t.Helper()
		r := send(tokenA)
		p := decode[problem](t, r)
		if r.status != http.StatusTooManyRequests || r.contentType != "application/problem+json" {
			t.Fatalf("status %d %s: %s", r.status, r.contentType, r.body)
		}
		if got := r.header.Get("Retry-After"); got != retryAfter {
			t.Errorf("Retry-After = %q, want %q", got, retryAfter)
		}
		if !strings.Contains(p.Detail, retryAfter+" seconds") {
			t.Errorf("detail = %q", p.Detail)
		}
	}

	for range 2 {
		if r := send(tokenA); r.status != http.StatusOK {
			t.Fatalf("within burst: status %d", r.status)
		}
	}
	expectLimited("30")
	expectLimited("30")

	if r := send(tokenB); r.status != http.StatusOK {
		t.Errorf("token B shares token A's bucket: status %d", r.status)
	}

	c.advance(10 * time.Second)
	expectLimited("20")

	c.advance(19*time.Second + 500*time.Millisecond)
	expectLimited("1")

	c.advance(500 * time.Millisecond)
	if r := send(tokenA); r.status != http.StatusOK {
		t.Errorf("after waiting Retry-After: status %d: %s", r.status, r.body)
	}
	expectLimited("30")
}

func TestChatOpenWithoutTokensStillRateLimits(t *testing.T) {
	s := newServer(t, config.Development, true, func(d *apihttp.Deps) { d.ChatRateLimit = 1 })
	if r := s.do("POST", "/chat", hello); r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	if r := s.do("POST", "/chat", hello); r.status != http.StatusTooManyRequests || r.header.Get("Retry-After") != "60" {
		t.Errorf("status %d Retry-After %q", r.status, r.header.Get("Retry-After"))
	}
}

func TestAuthRunsBeforeTheChatSetupCheck(t *testing.T) {
	s := newServer(t, config.Production, false, withTokens(tokenA))
	if r := s.do("POST", "/chat", hello); r.status != http.StatusUnauthorized {
		t.Errorf("status %d, want 401 before revealing that chat is not set up", r.status)
	}
}

func TestChatChecksTokenThenLimitThenBody(t *testing.T) {
	s := newServer(t, config.Production, true, withTokens(tokenA), func(d *apihttp.Deps) { d.ChatRateLimit = 1 })
	bad := `{"messages":[{"id":"m1","role":"user","parts":[{"type":"video"}]}]}`
	if r := s.do("POST", "/chat", bad); r.status != http.StatusUnauthorized {
		t.Errorf("bad body without token: status %d, want 401", r.status)
	}
	if r := s.do("POST", "/chat", bad, "Authorization", "Bearer "+tokenA); r.status != http.StatusUnprocessableEntity {
		t.Errorf("bad body with token: status %d, want 422", r.status)
	}
	if r := s.do("POST", "/chat", hello, "Authorization", "Bearer "+tokenA); r.status != http.StatusTooManyRequests {
		t.Errorf("after a 422 used the only request: status %d, want 429", r.status)
	}
}
