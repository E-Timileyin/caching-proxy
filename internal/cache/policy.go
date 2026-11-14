package cache

import (
	"net/http"
	"strings"
)

// Policy determines cacheability of requests and responses
type Policy interface {
	// ShouldCache determines if a request should check the cache
	ShouldCache(req *http.Request) bool

	// ShouldStore determines if a response should be stored
	ShouldStore(req *http.Request, resp *http.Response) bool

	// MaxBodySize returns the largest response body the policy will cache, in bytes
	MaxBodySize() int64
}

// SimplePolicy implements basic caching rules
type SimplePolicy struct {
	// @info - Bytes, not megabytes
	maxBodySize int64
}

// NewSimplePolicy creates a new simple policy
func NewSimplePolicy(maxBodySize int64) *SimplePolicy {
	return &SimplePolicy{
		maxBodySize: maxBodySize,
	}
}

// ShouldCache determines if a request should check the cache
func (p *SimplePolicy) ShouldCache(req *http.Request) bool {
	if req.Method != http.MethodGet {
		return false
	}

	if req.Header.Get("Authorization") != "" {
		return false
	}

	if hasSensitiveCookies(req) {
		return false
	}

	return true
}

// ShouldStore determines if a response should be stored
func (p *SimplePolicy) ShouldStore(req *http.Request, resp *http.Response) bool {
	if resp.StatusCode != http.StatusOK {
		return false
	}

	if resp.ContentLength > 0 && resp.ContentLength > p.maxBodySize {
		return false
	}

	if resp.Header.Get("Set-Cookie") != "" {
		return false
	}

	cacheControl := resp.Header.Get("Cache-Control")
	if strings.Contains(strings.ToLower(cacheControl), "no-store") {
		return false
	}

	return true
}

// MaxBodySize returns the maximum cacheable body size in bytes
func (p *SimplePolicy) MaxBodySize() int64 {
	return p.maxBodySize
}

// hasSensitiveCookies checks if the request has sensitive cookies
func hasSensitiveCookies(req *http.Request) bool {
	cookies := req.Cookies()
	for _, cookie := range cookies {
		// @info - Skip cookie names that look session-scoped
		name := strings.ToLower(cookie.Name)
		if strings.Contains(name, "session") ||
			strings.Contains(name, "auth") ||
			strings.Contains(name, "token") {
			return true
		}
	}
	return false
}
