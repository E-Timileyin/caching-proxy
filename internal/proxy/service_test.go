package proxy

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/craftbytimi/caching-proxy/internal/cache"
	"github.com/craftbytimi/caching-proxy/internal/observability"
	"github.com/craftbytimi/caching-proxy/internal/store/memory"
	"github.com/craftbytimi/caching-proxy/internal/upstream"
)

func TestService_CacheHitMiss(t *testing.T) {
	t.Skip("Integration test not implemented yet")
}

func TestService_NonCacheableRequest(t *testing.T) {
	t.Skip("Non-cacheable request test not implemented yet")
}

func TestService_UpstreamError(t *testing.T) {
	t.Skip("Upstream error test not implemented yet")
}

func TestService_OversizedResponseIsStreamedNotCached(t *testing.T) {
	const maxBody = 8

	payload := bytes.Repeat([]byte("a"), 64)

	tests := []struct {
		name  string
		flush bool
	}{
		{name: "declared content length", flush: false},
		{name: "chunked unknown length", flush: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.flush {
					// @info - Flushing mid-write forces chunked encoding, so ContentLength is -1
					w.Write(payload[:32])
					w.(http.Flusher).Flush()
					w.Write(payload[32:])
					return
				}
				w.Write(payload)
			}))
			defer upstreamServer.Close()

			upstreamClient, err := upstream.NewHTTPClient(upstreamServer.URL, 5*time.Second)
			if err != nil {
				t.Fatalf("NewHTTPClient failed: %v", err)
			}
			defer upstreamClient.Close()

			service := NewService(
				memory.New(),
				upstreamClient,
				cache.NewSimplePolicy(maxBody),
				cache.NewSimpleKeyGenerator(true),
				time.Minute,
				observability.NewLogger("error"),
			)

			rec := httptest.NewRecorder()
			service.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://proxy.local/big", nil))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}

			if !bytes.Equal(rec.Body.Bytes(), payload) {
				t.Fatalf("body length = %d, want %d (body must be forwarded intact)", rec.Body.Len(), len(payload))
			}

			if got := rec.Header().Get("X-Cache"); got != "MISS" {
				t.Fatalf("X-Cache = %q, want %q", got, "MISS")
			}

			// @info - Nothing was stored, so a repeat request must miss again
			rec = httptest.NewRecorder()
			service.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://proxy.local/big", nil))

			if got := rec.Header().Get("X-Cache"); got != "MISS" {
				t.Fatalf("second X-Cache = %q, want %q (oversized response must not be cached)", got, "MISS")
			}
		})
	}
}
