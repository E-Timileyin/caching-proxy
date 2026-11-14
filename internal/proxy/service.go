package proxy

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/craftbytimi/caching-proxy/internal/cache"
	"github.com/craftbytimi/caching-proxy/internal/model"
	"github.com/craftbytimi/caching-proxy/internal/store"
	"github.com/craftbytimi/caching-proxy/internal/upstream"
)

// Service orchestrates the caching proxy logic
type Service struct {
	store    store.Store
	upstream upstream.Client
	policy   cache.Policy
	keyGen   cache.KeyGenerator
	ttl      time.Duration
	logger   *slog.Logger
}

// NewService creates a new proxy service
func NewService(
	store store.Store,
	upstream upstream.Client,
	policy cache.Policy,
	keyGen cache.KeyGenerator,
	ttl time.Duration,
	logger *slog.Logger,
) *Service {
	return &Service{
		store:    store,
		upstream: upstream,
		policy:   policy,
		keyGen:   keyGen,
		ttl:      ttl,
		logger:   logger,
	}
}

// ServeHTTP handles incoming proxy requests
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if !s.policy.ShouldCache(r) {
		s.logger.Debug("bypassing cache",
			"method", r.Method,
			"path", r.URL.Path,
		)
		s.forwardRequest(ctx, w, r, model.CacheBypass)
		return
	}

	cacheKey := s.keyGen.Generate(r.Method, r.URL.String(), r.Header)

	cached, err := s.store.Get(ctx, cacheKey)
	if err == nil {
		s.logger.Info("cache hit",
			"method", r.Method,
			"path", r.URL.Path,
			"key", cacheKey,
		)
		s.serveCachedResponse(w, cached, model.CacheHit)
		return
	}

	if err != store.ErrNotFound {
		s.logger.Error("cache read error",
			"error", err,
			"key", cacheKey,
		)
	}

	s.logger.Info("cache miss",
		"method", r.Method,
		"path", r.URL.Path,
		"key", cacheKey,
	)

	s.forwardAndCache(ctx, w, r, cacheKey, model.CacheMiss)
}

// forwardRequest forwards the request without caching
func (s *Service) forwardRequest(ctx context.Context, w http.ResponseWriter, r *http.Request, status model.CacheStatus) {
	resp, err := s.upstream.Forward(ctx, r)
	if err != nil {
		s.logger.Error("upstream request failed", "error", err)
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	upstream.CleanResponseHeaders(resp.Header)
	s.streamResponse(w, resp, status)
}

// forwardAndCache forwards request and caches the response if appropriate
func (s *Service) forwardAndCache(ctx context.Context, w http.ResponseWriter, r *http.Request, cacheKey string, status model.CacheStatus) {
	resp, err := s.upstream.Forward(ctx, r)
	if err != nil {
		s.logger.Error("upstream request failed", "error", err)
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	upstream.CleanResponseHeaders(resp.Header)

	// @info - ShouldStore reads only status and headers, so decide before buffering
	if !s.policy.ShouldStore(r, resp) {
		s.streamResponse(w, resp, status)
		return
	}

	// @info - Cap the read so an oversized body is never fully buffered
	limit := s.policy.MaxBodySize()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		s.logger.Error("failed to read response body", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	// @info - Content-Length was absent, so the cap only surfaced mid-read
	if int64(len(body)) > limit {
		s.logger.Debug("response exceeds max body size, not cached",
			"key", cacheKey,
			"max_bytes", limit,
		)
		writeResponse(w, resp.StatusCode, resp.Header, -1, status)
		if _, err := w.Write(body); err != nil {
			s.logger.Error("failed to write response body", "error", err)
			return
		}
		if _, err := io.Copy(w, resp.Body); err != nil {
			s.logger.Error("failed to stream response body", "error", err)
		}
		return
	}

	cached := &model.CachedResponse{
		StatusCode: resp.StatusCode,
		Headers:    resp.Header,
		Body:       body,
		CachedAt:   time.Now(),
	}

	if err := s.store.Set(ctx, cacheKey, cached, s.ttl); err != nil {
		s.logger.Error("failed to cache response", "error", err, "key", cacheKey)
	} else {
		s.logger.Debug("response cached", "key", cacheKey, "ttl", s.ttl)
	}

	writeResponse(w, resp.StatusCode, resp.Header, int64(len(body)), status)
	if _, err := w.Write(body); err != nil {
		s.logger.Error("failed to write response body", "error", err)
	}
}

// streamResponse writes the upstream response without buffering its body
func (s *Service) streamResponse(w http.ResponseWriter, resp *http.Response, status model.CacheStatus) {
	writeResponse(w, resp.StatusCode, resp.Header, resp.ContentLength, status)

	if _, err := io.Copy(w, resp.Body); err != nil {
		s.logger.Error("failed to stream response body", "error", err)
	}
}

// serveCachedResponse writes a cached response to the client
func (s *Service) serveCachedResponse(w http.ResponseWriter, cached *model.CachedResponse, status model.CacheStatus) {
	writeResponse(w, cached.StatusCode, cached.Headers, int64(len(cached.Body)), status)

	if _, err := w.Write(cached.Body); err != nil {
		s.logger.Error("failed to write cached body", "error", err)
	}
}

// writeResponse copies headers and stamps X-Cache last so upstream cannot shadow it
func writeResponse(w http.ResponseWriter, statusCode int, header http.Header, bodyLen int64, cacheStatus model.CacheStatus) {
	upstream.CopyHeaders(w.Header(), header)
	if bodyLen < 0 {
		w.Header().Del("Content-Length")
	}
	w.Header().Set("X-Cache", string(cacheStatus))
	w.WriteHeader(statusCode)
}
