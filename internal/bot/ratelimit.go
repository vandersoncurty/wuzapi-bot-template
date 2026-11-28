package bot

import (
	"sync"
	"time"
)

type tokenBucket struct {
	tokens float64
	last   time.Time
}

type rateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*tokenBucket
	lastCleanup time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: make(map[string]*tokenBucket), lastCleanup: time.Now()}
}

// Allow consumes one token from key. perMinute <= 0 disables the limit.
func (l *rateLimiter) Allow(key string, perMinute, burst int) bool {
	if perMinute <= 0 {
		return true
	}
	if burst <= 0 {
		burst = perMinute
	}
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		b = &tokenBucket{tokens: float64(burst), last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Minutes()
	if elapsed > 0 {
		b.tokens += elapsed * float64(perMinute)
		if b.tokens > float64(burst) {
			b.tokens = float64(burst)
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	l.maybeCleanup(now)
	return true
}

func (l *rateLimiter) maybeCleanup(now time.Time) {
	if now.Sub(l.lastCleanup) < 10*time.Minute {
		return
	}
	for key, b := range l.buckets {
		if now.Sub(b.last) > 30*time.Minute {
			delete(l.buckets, key)
		}
	}
	l.lastCleanup = now
}

type cooldown struct {
	mu          sync.Mutex
	last        map[string]time.Time
	duration    time.Duration
	lastCleanup time.Time
}

func newCooldown(d time.Duration) *cooldown {
	return &cooldown{last: make(map[string]time.Time), duration: d, lastCleanup: time.Now()}
}

// Allow reports whether key is outside its cooldown window.
func (c *cooldown) Allow(key string) bool {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	if last, ok := c.last[key]; ok && now.Sub(last) < c.duration {
		return false
	}
	c.last[key] = now

	if now.Sub(c.lastCleanup) > 10*time.Minute || len(c.last) > 5000 {
		for k, t := range c.last {
			if now.Sub(t) > c.duration*2 {
				delete(c.last, k)
			}
		}
		c.lastCleanup = now
	}
	return true
}
