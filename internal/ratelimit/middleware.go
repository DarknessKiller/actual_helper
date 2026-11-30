package ratelimit

import (
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// maxVisitors bounds the per-IP map; cleanup also prunes stale entries.
const maxVisitors = 10_000

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type RateLimiter struct {
	mu       sync.Mutex
	visitors map[string]*visitor
	rate     rate.Limit
	burst    int
}

func New() *RateLimiter {
	const (
		defaultRate  = 10.0 / 60.0
		defaultBurst = 10
	)

	r := &RateLimiter{visitors: make(map[string]*visitor)}
	r.rate = rate.Limit(getEnvFloat("RATE_LIMIT_RATE", defaultRate))
	if r.rate <= 0 || math.IsNaN(float64(r.rate)) {
		slog.Warn("invalid RATE_LIMIT_RATE, using default", "value", r.rate, "default", defaultRate)
		r.rate = rate.Limit(defaultRate)
	}
	r.burst = getEnvInt("RATE_LIMIT_BURST", defaultBurst)
	if r.burst <= 0 {
		slog.Warn("invalid RATE_LIMIT_BURST, using default", "value", r.burst, "default", defaultBurst)
		r.burst = defaultBurst
	}

	go r.cleanup()
	return r
}

func (rl *RateLimiter) getVisitor(ip string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	v, exists := rl.visitors[ip]
	if !exists {
		// Never let the map grow without bound; drop one arbitrary entry when
		// full (its budget resets, which is safe for a rate limit).
		if len(rl.visitors) >= maxVisitors {
			for stale := range rl.visitors {
				delete(rl.visitors, stale)
				break
			}
		}
		limiter := rate.NewLimiter(rl.rate, rl.burst)
		rl.visitors[ip] = &visitor{limiter: limiter, lastSeen: time.Now()}
		return limiter
	}
	v.lastSeen = time.Now()
	return v.limiter
}

func (rl *RateLimiter) cleanup() {
	for {
		time.Sleep(5 * time.Minute)
		rl.mu.Lock()
		for ip, v := range rl.visitors {
			if time.Since(v.lastSeen) > 5*time.Minute {
				delete(rl.visitors, ip)
			}
		}
		rl.mu.Unlock()
	}
}

// forwardedIP returns the client address a trusted proxy wrote into
// X-Forwarded-For, or X-Real-IP as a fallback. The last X-Forwarded-For entry
// is the one the proxy appended; earlier entries are client-controlled.
// Unparseable values return "" so the socket address is used instead of
// lumping every client into one empty-key bucket.
func forwardedIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
			return ip.String()
		}
		return ""
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	return ""
}

func Middleware(next http.Handler) http.Handler {
	rl := New()
	trustProxy := getEnvBool("RATE_LIMIT_TRUST_PROXY", false)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		// Only honour forwarding headers when the operator says a trusted
		// proxy sits in front; otherwise any client could spoof its budget.
		if trustProxy {
			if ip := forwardedIP(r); ip != "" {
				host = ip
			}
		}

		limiter := rl.getVisitor(host)
		setRateLimitHeaders := func() {
			remaining := limiter.Tokens()
			if remaining < 0 {
				remaining = 0
			}
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.burst))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(int(remaining)))
		}

		if !limiter.Allow() {
			setRateLimitHeaders()

			reserve := limiter.Reserve()
			retryAfter := reserve.Delay()
			reserve.Cancel()

			slog.Warn("rate limit exceeded", "ip", host, "path", r.URL.Path)
			w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
			http.Error(w, "429 Too Many Requests", http.StatusTooManyRequests)
			return
		}

		setRateLimitHeaders()
		next.ServeHTTP(w, r)
	})
}

func getEnvFloat(key string, defaultVal float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
		slog.Warn("invalid env var, using default", "key", key, "value", v, "default", defaultVal)
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
		slog.Warn("invalid env var, using default", "key", key, "value", v, "default", defaultVal)
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
		slog.Warn("invalid env var, using default", "key", key, "value", v, "default", defaultVal)
	}
	return defaultVal
}
