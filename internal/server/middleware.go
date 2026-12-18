package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const csrfCookieName = "jf_csrf"
const csrfHeaderName = "X-CSRF-Token"

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// Flush forwards http.Flusher for SSE endpoints.
func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// RequestLogger logs minimal structured request metadata without ever logging
// request bodies, document contents, or secrets.
func RequestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			logger.Info("http_request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote_ip", clientIP(r),
			)
		})
	}
}

// SecurityHeaders applies strict CSP and browser hardening headers.
func SecurityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self' 'unsafe-eval'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data: https:; " +
		"font-src 'self'; " +
		"connect-src 'self'; " +
		"object-src 'none'; " +
		"base-uri 'self'; " +
		"frame-ancestors 'none'"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// BodyLimit enforces a hard cap on incoming request body sizes.
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CSRFProtect sets a double-submit CSRF cookie on safe requests and verifies
// the matching X-CSRF-Token header (or form field) on state-changing requests.
func CSRFProtect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			if _, err := r.Cookie(csrfCookieName); err != nil {
				token := generateToken(32)
				http.SetCookie(w, &http.Cookie{
					Name:     csrfCookieName,
					Value:    token,
					Path:     "/",
					HttpOnly: false, // Read by frontend JS to attach X-CSRF-Token
					SameSite: http.SameSiteLaxMode,
					Secure:   r.TLS != nil,
				})
			}
			next.ServeHTTP(w, r)
			return
		}

		// Verify Sec-Fetch-Site if present (modern browsers).
		if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
			http.Error(w, `{"valid":false,"message":"Cross-site request blocked by CSRF protection.","hint":"Reload the page and retry from the JSONForge UI."}`, http.StatusForbidden)
			return
		}

		cookie, err := r.Cookie(csrfCookieName)
		if err != nil || cookie.Value == "" {
			http.Error(w, `{"valid":false,"message":"Missing CSRF cookie.","hint":"Reload the page to obtain a fresh CSRF token and retry."}`, http.StatusForbidden)
			return
		}

		provided := r.Header.Get(csrfHeaderName)
		if provided == "" {
			provided = r.FormValue("csrf_token")
		}
		if subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(provided)) != 1 {
			http.Error(w, `{"valid":false,"message":"Invalid CSRF token.","hint":"Reload the page to refresh your session token and retry."}`, http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func generateToken(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "fallback-token"
	}
	return hex.EncodeToString(b)
}

type ipBucket struct {
	tokens   float64
	lastSeen time.Time
}

// RateLimiter enforces a per-IP token-bucket rate limit (requests per minute).
func RateLimiter(perMinute int) func(http.Handler) http.Handler {
	if perMinute <= 0 {
		perMinute = 120
	}
	ratePerSec := float64(perMinute) / 60.0
	burst := float64(perMinute)
	if burst < 10 {
		burst = 10
	}

	var mu sync.Mutex
	buckets := make(map[string]*ipBucket)
	lastCleanup := time.Now()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip rate limiting for static assets.
			if strings.HasPrefix(r.URL.Path, "/static/") {
				next.ServeHTTP(w, r)
				return
			}

			ip := clientIP(r)
			now := time.Now()

			mu.Lock()
			if now.Sub(lastCleanup) > 5*time.Minute {
				for k, b := range buckets {
					if now.Sub(b.lastSeen) > 10*time.Minute {
						delete(buckets, k)
					}
				}
				lastCleanup = now
			}

			b, ok := buckets[ip]
			if !ok {
				b = &ipBucket{tokens: burst, lastSeen: now}
				buckets[ip] = b
			} else {
				elapsed := now.Sub(b.lastSeen).Seconds()
				b.tokens += elapsed * ratePerSec
				if b.tokens > burst {
					b.tokens = burst
				}
				b.lastSeen = now
			}

			allowed := b.tokens >= 1.0
			if allowed {
				b.tokens -= 1.0
			}
			mu.Unlock()

			if !allowed {
				w.Header().Set("Retry-After", "5")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"valid":false,"message":"Rate limit exceeded.","hint":"Wait a few seconds before sending more requests."}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx != -1 {
			return strings.TrimSpace(xff[:idx])
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
