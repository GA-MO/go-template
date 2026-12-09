package http

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/time/rate"
)

const bearerScheme = "bearer"

type tokenGuard struct {
	digests [][sha256.Size]byte
	now     func() time.Time
}

func newTokenGuard(tokens []string, now func() time.Time) *tokenGuard {
	if now == nil {
		now = time.Now
	}
	g := &tokenGuard{now: now}
	for _, t := range tokens {
		g.digests = append(g.digests, sha256.Sum256([]byte(t)))
	}
	return g
}

func (g *tokenGuard) protect(api huma.API, op *huma.Operation, perMinute int) {
	if perMinute < 1 {
		panic(fmt.Sprintf("%s %s: rate limit must be at least 1 request per minute, got %d", op.Method, op.Path, perMinute))
	}
	op.Security = append(op.Security, map[string][]string{bearerScheme: {}})
	op.Errors = append(op.Errors, http.StatusUnauthorized, http.StatusTooManyRequests)

	limiters := make([]*rate.Limiter, max(1, len(g.digests)))
	for i := range limiters {
		limiters[i] = rate.NewLimiter(rate.Limit(float64(perMinute)/60), perMinute)
	}

	check := func(ctx huma.Context, next func(huma.Context)) {
		caller, ok := g.identify(ctx.Header("Authorization"))
		if !ok {
			ctx.SetHeader("WWW-Authenticate", `Bearer realm="api"`)
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Send a valid API token in the Authorization header as Bearer <token>.")
			return
		}
		now := g.now()
		r := limiters[caller].ReserveN(now, 1)
		if wait := r.DelayFrom(now); wait > 0 {
			r.CancelAt(now)
			seconds := int(math.Ceil(wait.Seconds()))
			ctx.SetHeader("Retry-After", strconv.Itoa(seconds))
			_ = huma.WriteErr(api, ctx, http.StatusTooManyRequests, fmt.Sprintf("Too many requests with this token. Try again in %d seconds.", seconds))
			return
		}
		next(ctx)
	}
	op.Middlewares = append(huma.Middlewares{check}, op.Middlewares...)
}

func (g *tokenGuard) identify(header string) (int, bool) {
	if len(g.digests) == 0 {
		return 0, true
	}
	scheme, token, _ := strings.Cut(strings.TrimSpace(header), " ")
	token = strings.TrimSpace(token)
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		return 0, false
	}
	sum := sha256.Sum256([]byte(token))
	caller, matched := 0, 0
	for i, d := range g.digests {
		eq := subtle.ConstantTimeCompare(sum[:], d[:])
		caller = subtle.ConstantTimeSelect(eq, i, caller)
		matched |= eq
	}
	return caller, matched == 1
}

func documentRetryAfter(_ *huma.OpenAPI, op *huma.Operation) {
	if res, ok := op.Responses[strconv.Itoa(http.StatusTooManyRequests)]; ok {
		res.Headers = map[string]*huma.Param{"Retry-After": {
			Description: "Seconds to wait before the next request with this token.",
			Schema:      &huma.Schema{Type: huma.TypeInteger, Minimum: new(1.0)},
		}}
	}
}
