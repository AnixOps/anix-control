package middleware

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// tokenBucket implements a token bucket rate limiter for a single client.
type tokenBucket struct {
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time
}

// allow checks if a request is allowed, consuming one token if so.
func (b *tokenBucket) allow() bool {
	now := time.Now()
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens = math.Min(b.maxTokens, b.tokens+elapsed*b.refillRate)
	b.lastRefill = now
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// RateLimiter is a thread-safe per-IP rate limiter using token buckets.
type RateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*tokenBucket
	rate        float64 // requests per second
	burst       float64 // max burst size
	ttl         time.Duration
	exemptPaths []string
	bypassTest  bool
	errorCode   bool
}

// RateLimiterOption configures optional behaviour on a RateLimiter.
type RateLimiterOption func(*RateLimiter)

// WithTTL sets the expiry duration for unused buckets.
func WithTTL(ttl time.Duration) RateLimiterOption {
	return func(rl *RateLimiter) { rl.ttl = ttl }
}

// WithExemptPaths sets URL path prefixes that bypass rate limiting.
func WithExemptPaths(paths []string) RateLimiterOption {
	return func(rl *RateLimiter) { rl.exemptPaths = paths }
}

// WithTestModeBypass controls whether gin.TestMode bypasses this limiter.
// Existing API limiters keep the historical bypass; security-sensitive node
// downloads can exercise the exact limiter in integration tests.
func WithTestModeBypass(enabled bool) RateLimiterOption {
	return func(rl *RateLimiter) { rl.bypassTest = enabled }
}

// WithErrorCode adds {"error": {"code": "rate_limited", "message"}} to the
// refusal, the error shape of the kernel and device APIs.
func WithErrorCode() RateLimiterOption {
	return func(rl *RateLimiter) { rl.errorCode = true }
}

// NewRateLimiter creates a new RateLimiter with the given rate and burst.
//   - rate: sustained requests per second
//   - burst: maximum burst size (initial tokens)
func NewRateLimiter(rate, burst float64, opts ...RateLimiterOption) *RateLimiter {
	rl := &RateLimiter{
		buckets:    make(map[string]*tokenBucket),
		rate:       rate,
		burst:      burst,
		ttl:        5 * time.Minute,
		bypassTest: true,
	}
	for _, opt := range opts {
		opt(rl)
	}
	return rl
}

// isExempt returns true when the request path matches an exempt prefix.
func (rl *RateLimiter) isExempt(path string) bool {
	for _, p := range rl.exemptPaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// cleanup removes expired buckets to bound memory usage.
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	for ip, b := range rl.buckets {
		if now.Sub(b.lastRefill) > rl.ttl {
			delete(rl.buckets, ip)
		}
	}
}

// StartCleanup starts a periodic cleanup goroutine.
// It should be called once at application startup.
func (rl *RateLimiter) StartCleanup(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for range ticker.C {
			rl.cleanup()
		}
	}()
}

// Allow takes a token from key's bucket and reports whether the call may
// proceed. The middleware keys buckets by client; a caller outside an HTTP
// request (the gRPC AgentEnrollment.Join) keys them itself. It applies in
// gin's test mode too.
func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	bucket, ok := rl.buckets[key]
	if !ok {
		bucket = &tokenBucket{
			tokens:     rl.burst,
			maxTokens:  rl.burst,
			refillRate: rl.rate,
			lastRefill: time.Now(),
		}
		rl.buckets[key] = bucket
	}
	return bucket.allow()
}

// Middleware returns a gin.HandlerFunc that enforces rate limiting per client IP.
func (rl *RateLimiter) Middleware() gin.HandlerFunc {
	return rl.middleware(func(c *gin.Context) string { return c.ClientIP() })
}

func (rl *RateLimiter) middleware(keyFor func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Test mode: skip rate limiting entirely
		if gin.Mode() == gin.TestMode && rl.bypassTest {
			c.Next()
			return
		}

		// Exempt paths skip rate limiting entirely.
		if rl.isExempt(c.Request.URL.Path) {
			c.Next()
			return
		}

		if !rl.Allow(keyFor(c)) {
			retryAfter := int(math.Ceil(1.0 / rl.rate))
			if retryAfter < 1 {
				retryAfter = 1
			}
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			c.Header("X-RateLimit-Limit", strconv.FormatFloat(rl.rate, 'f', 0, 64))
			c.Header("X-RateLimit-Remaining", "0")
			body := gin.H{"message": "请求过于频繁，请稍后再试"}
			if rl.errorCode {
				body["error"] = gin.H{"code": "rate_limited", "message": "too many requests"}
			}
			c.AbortWithStatusJSON(http.StatusTooManyRequests, body)
			return
		}

		c.Next()
	}
}

// SplitByClient returns a gin.HandlerFunc that rate limits requests from
// clients that pick reports true with other, and every other request with
// rl. Both key buckets by client IP. The install routes use it for region
// relays (grpc.relay_sources): every node behind a relay reaches Control
// from the relay's address, so the per-address public limit would let a
// handful of parallel installs exhaust the region's budget.
func (rl *RateLimiter) SplitByClient(pick func(net.IP) bool, other *RateLimiter) gin.HandlerFunc {
	mine := rl.Middleware()
	if pick == nil || other == nil {
		return mine
	}
	theirs := other.Middleware()
	return func(c *gin.Context) {
		if pick(net.ParseIP(c.ClientIP())) {
			theirs(c)
			return
		}
		mine(c)
	}
}
