package httpapi

import (
	"context"
	"net/http"

	"artifactrepo/internal/artifact"
	"artifactrepo/internal/metrics"
	"artifactrepo/internal/resolve"
	"artifactrepo/internal/store"
)

// Pinger is the minimal DB health surface used by the health handler.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Auditor records a resolve audit entry.
type Auditor interface {
	InsertAudit(ctx context.Context, entityType string, entityID int64, action, operator string, payload any) error
}

// auditStore is the subset of store.Store used by the audit listing handler.
type auditStore interface {
	ListAudit(ctx context.Context, q store.ListAuditQuery) ([]*store.AuditEntry, error)
	CountAudit(ctx context.Context, q store.ListAuditQuery) (int64, error)
}

// Server holds handler dependencies.
type Server struct {
	artifact       *artifact.Service
	resolver       *resolve.Resolver
	store          Pinger
	auditor        Auditor
	auditStore     auditStore
	metrics        *metrics.Registry
	maxUploadBytes int64
}

// New builds a Server. maxUploadMB is the multipart body size limit in MiB.
// The store argument doubles as the audit-listing source when it implements the
// auditStore interface (the concrete *store.Store does).
func New(a *artifact.Service, r *resolve.Resolver, s Pinger, auditor Auditor, maxUploadMB int64) *Server {
	var as auditStore
	if impl, ok := s.(auditStore); ok {
		as = impl
	}
	return &Server{
		artifact:       a,
		resolver:       r,
		store:          s,
		auditor:        auditor,
		auditStore:     as,
		metrics:        metrics.New(),
		maxUploadBytes: maxUploadMB << 20,
	}
}

// Metrics exposes the registry for external use (e.g. wiring tests).
func (s *Server) Metrics() *metrics.Registry { return s.metrics }

// Handler returns the fully-routed http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /healthz/details", s.handleHealthDetails)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("POST /artifacts", s.handleUpload)
	mux.HandleFunc("POST /artifacts/{name}/{version}/chunks", s.handleChunkStart)
	mux.HandleFunc("PUT /artifacts/{name}/{version}/chunks/{index}", s.handleChunkPut)
	mux.HandleFunc("POST /artifacts/{name}/{version}/complete", s.handleChunkComplete)
	mux.HandleFunc("GET /artifacts", s.handleIndex)
	mux.HandleFunc("GET /artifacts/{name}/versions", s.handleVersions)
	mux.HandleFunc("GET /artifacts/{name}", s.handleMetadata)
	mux.HandleFunc("GET /artifacts/{name}/{version}/download", s.handleDownload)
	mux.HandleFunc("HEAD /artifacts/{name}/{version}/download", s.handleHeadDownload)
	mux.HandleFunc("POST /resolve", s.handleResolve)
	mux.HandleFunc("POST /resolve/plan", s.handleResolvePlan)
	mux.HandleFunc("GET /audit", s.handleAuditList)
	return recoverMiddleware(logMiddleware(mux))
}
