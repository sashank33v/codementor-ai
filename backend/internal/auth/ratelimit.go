package auth

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"sync"
	"time"
)

// Bounded, process-local fixed-window limiter; no background goroutines.
type fixedLimiter struct {
	mu       sync.Mutex
	window   time.Time
	counts   map[string]int
	limit    int
	capacity int
}

func newFixedLimiter(limit, capacity int) *fixedLimiter {
	return &fixedLimiter{limit: limit, capacity: capacity, counts: make(map[string]int)}
}

func (l *fixedLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	window := now.Truncate(time.Minute)
	if !window.Equal(l.window) {
		l.window = window
		l.counts = make(map[string]int)
	}
	count, exists := l.counts[key]
	if !exists && len(l.counts) >= l.capacity {
		return false
	}
	if count >= l.limit {
		return false
	}
	l.counts[key] = count + 1
	return true
}

func rejectRateLimit(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Retry-After", "60")
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests, retry later"})
}

// Install only with trusted proxy configuration appropriate to the deployment.
func AuthRateLimit() gin.HandlerFunc {
	return authRateLimitAt(time.Now)
}

func authRateLimitAt(now func() time.Time) gin.HandlerFunc {
	limits := map[string]*fixedLimiter{
		"/api/v1/auth/register": newFixedLimiter(5, 10000),
		"/api/v1/auth/login":    newFixedLimiter(10, 10000),
		"/api/v1/auth/refresh":  newFixedLimiter(30, 10000),
		"/api/v1/auth/logout":   newFixedLimiter(30, 10000),
	}
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodPost {
			if limiter := limits[c.Request.URL.Path]; limiter != nil && !limiter.allow(c.ClientIP(), now()) {
				rejectRateLimit(c)
				return
			}
		}
		c.Next()
	}
}
