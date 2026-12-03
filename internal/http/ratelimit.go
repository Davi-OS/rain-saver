package http

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// idleClientTTL is long enough for any bucket here to have refilled, so
// forgetting an idle client changes nothing for it.
const idleClientTTL = 10 * time.Minute

// rateLimit allows each client IP a burst of requests, refilled at perMinute.
// State is in memory, which is enough for the single replica we run.
func rateLimit(perMinute, burst int) gin.HandlerFunc {
	type client struct {
		limiter *rate.Limiter
		seen    time.Time
	}
	var (
		mu      sync.Mutex
		clients = map[string]*client{}
		swept   = time.Now()
	)
	return func(c *gin.Context) {
		ip, now := clientIP(c.Request), time.Now()

		mu.Lock()
		if now.Sub(swept) > idleClientTTL {
			for k, v := range clients {
				if now.Sub(v.seen) > idleClientTTL {
					delete(clients, k)
				}
			}
			swept = now
		}
		cl := clients[ip]
		if cl == nil {
			cl = &client{limiter: rate.NewLimiter(rate.Limit(float64(perMinute)/60), burst)}
			clients[ip] = cl
		}
		cl.seen = now
		allowed := cl.limiter.Allow()
		mu.Unlock()

		if !allowed {
			writeError(c, http.StatusTooManyRequests, "too many requests, try again shortly")
			c.Abort()
			return
		}
		c.Next()
	}
}

// clientIP is the last X-Forwarded-For entry, the one appended by the ingress
// in front of us (Azure Container Apps); earlier entries come from the client
// and can be forged. Without a proxy it is the peer address.
func clientIP(r *http.Request) string {
	if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
		parts := strings.Split(values[len(values)-1], ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
