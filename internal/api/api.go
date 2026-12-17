// Package api exposes SoroBeacon's JSON HTTP API (chi router).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/sorotrail/sorobeacon/internal/apierr"
	"github.com/sorotrail/sorobeacon/internal/auth"
	"github.com/sorotrail/sorobeacon/internal/broadcast"
	"github.com/sorotrail/sorobeacon/internal/buildinfo"
	"github.com/sorotrail/sorobeacon/internal/lease"
	"github.com/sorotrail/sorobeacon/internal/metrics"
	"github.com/sorotrail/sorobeacon/internal/notify"
	"github.com/sorotrail/sorobeacon/internal/poller"
	"github.com/sorotrail/sorobeacon/internal/reqid"
	"github.com/sorotrail/sorobeacon/internal/rules"
	"github.com/sorotrail/sorobeacon/internal/stellar"
	"github.com/sorotrail/sorobeacon/internal/store"
	"github.com/sorotrail/sorobeacon/internal/usage"
)

// Server holds the API's dependencies.
// HealthChecker is the dependency the health/readyz probes consult. The
// stellar RPC client satisfies it directly; the SoroTrail source provides
// its own adapter in upstream mode, so probes work in both modes.
type HealthChecker interface {
	GetHealth(ctx context.Context) (*stellar.Health, error)
}

// PositionReader is the poller's race-free snapshot of ingest progress.
// Optional: health/readyz omit poller fields when it is nil or not Ready.
type PositionReader interface {
	Position() poller.Position
}

// NetworkStatusReader is the multi-network supervisor's per-chain view.
// Optional, and supplied by the same object as PositionReader: an instance
// that polls one network has nothing to break out.
type NetworkStatusReader interface {
	Statuses(ctx context.Context) []poller.NetworkStatus
}

// LeaderReader reports this instance's leader-election status. Only the
// instance holding the lease polls, so /health exposes it: that is how an
// operator tells a standby replica from one that has stopped working.
type LeaderReader interface {
	Status() lease.Status
}

// DefaultMaxBodyBytes is 1 MiB, matching config.DefaultHTTPMaxBodyBytes.
// Used when New is not followed by WithMaxBodyBytes.
const DefaultMaxBodyBytes int64 = 1 << 20

// DefaultBulkMaxBodyBytes is 10 MiB, allowed for bulk writes.
const DefaultBulkMaxBodyBytes int64 = 10 << 20

// MaxChannelConfigBytes is the upper bound on a channel's config payload (64 KiB).
const MaxChannelConfigBytes int = 64 << 10

// MaxTemplateBytes is the upper bound on a notification template or template body (32 KiB).
const MaxTemplateBytes int = 32 << 10

// Server is the HTTP API server that exposes alert monitoring, rule management,
// and notification channel configuration for the SoroBeacon service.
type Server struct {
	// paging propagates local acknowledgements to external paging providers;
	// nil-safe.
	paging *notify.PagingSync
	store  store.Store
	// archiveReader serves opt-in archived alert history; nil disables it.
	archiveReader store.ArchiveReader
	registry      *rules.Registry
	factory       *notify.Factory
	rpc           HealthChecker
	log           *slog.Logger
	poller        PositionReader
	leader        LeaderReader
	networkState  NetworkStatusReader
	// networkNames are the chains this instance polls, primary first, from
	// NETWORKS/NETWORK. Empty (the New default, and every test that never
	// calls WithNetworks) means no network may be named on a monitor, so
	// monitors stay in the pre-multi-network '' state that single-poller
	// deployments already use.
	networkNames       []string
	readyzLagThreshold uint32
	rateLimit          RateLimitConfig
	maxBodyBytes       int64
	bulkMaxBodyBytes   int64
	endpointBodyLimits map[string]int64
	metrics            *metrics.Metrics
	// broadcaster fans newly created alerts out to live SSE subscribers on
	// GET /alerts/stream. main hands it the same instance the poller
	// publishes into; the New default is an empty one so the endpoint works
	// (and simply stays quiet) even when nothing drives it.
	broadcaster *broadcast.Broadcaster
	// streamHeartbeat is the SSE keep-alive interval, see stream.go.
	streamHeartbeat time.Duration
	// auth verifies bearer tokens and dashboard sessions. Nil (the New
	// default until WithAuth is called, or when no API_TOKEN is set) means
	// every request is allowed.
	a    *auth.Authenticator
	auth *auth.Authenticator
	// tokens mints and resolves scoped API tokens. Nil leaves the /tokens
	// endpoints off and only static credentials authenticating.
	tokens *auth.Manager
	// breaker fast-fails requests when the database is unavailable.
	breaker *store.StoreBreaker
	// usageMeter buffers per-workspace API request counts in memory and
	// flushes them to durable rollups.
	usageMeter *usage.Meter
	// dispatcher is the shared notification dispatcher, used to cancel
	// in-flight deliveries and purge per-workspace queues on workspace deletion.
	dispatcher *notify.Dispatcher

	subMu               sync.Mutex
	activeSubscriptions map[string]int64
	quotaClock          func() time.Time
	alertRetention      time.Duration

	idempotencyTTL    time.Duration
	idempotencyClock  func() time.Time
	idempotencyMu     sync.Mutex
	idempotencyFlight map[string]*inFlightIdempotency
	idempotencyMem    map[string]*store.IdempotencyRecord
}

// New wires an API server. Rate limiting stays off until WithRateLimit, and
// live alerts stay quiet until WithBroadcaster shares the poller's fan-out.
func New(st store.Store, reg *rules.Registry, f *notify.Factory, rpc HealthChecker, log *slog.Logger) *Server {
	var b *store.StoreBreaker
	if bp, ok := st.(interface{ Breaker() *store.StoreBreaker }); ok {
		b = bp.Breaker()
	}
	if b == nil {
		b = store.NewStoreBreaker(3, 5*time.Second)
	}
	return &Server{
		store: st, registry: reg, factory: f, rpc: rpc, log: log,
		maxBodyBytes:       DefaultMaxBodyBytes,
		bulkMaxBodyBytes:   DefaultBulkMaxBodyBytes,
		endpointBodyLimits: make(map[string]int64),
		broadcaster:        broadcast.New(broadcast.DefaultBuffer),
		streamHeartbeat:    defaultStreamHeartbeat,
		breaker:            b,
		usageMeter:         usage.NewMeter(st, nil, log),
	}
}

// WithBreaker sets the circuit breaker protecting the server against database outages.
func (s *Server) WithBreaker(b *store.StoreBreaker) *Server {
	s.breaker = b
	return s
}

// WithMaxBodyBytes sets the write-endpoint body limit applied by
// MaxBodyMiddleware. Non-positive values are ignored so a miswired
// caller cannot disable the cap.
func (s *Server) WithMaxBodyBytes(n int64) *Server {
	if n > 0 {
		s.maxBodyBytes = n
	}
	return s
}

// WithBulkMaxBodyBytes sets the body limit for bulk write endpoints
// (such as /monitors/bulk or /alerts/import).
func (s *Server) WithBulkMaxBodyBytes(n int64) *Server {
	if n > 0 {
		s.bulkMaxBodyBytes = n
	}
	return s
}

// WithEndpointMaxBodyBytes sets a custom body limit override for a specific endpoint path.
func (s *Server) WithEndpointMaxBodyBytes(path string, n int64) *Server {
	if s.endpointBodyLimits == nil {
		s.endpointBodyLimits = make(map[string]int64)
	}
	if n > 0 {
		s.endpointBodyLimits[path] = n
	}
	return s
}

// WithMetrics attaches Prometheus instrumentation so request body rejections are tracked.
func (s *Server) WithMetrics(m *metrics.Metrics) *Server {
	s.metrics = m
	if s.usageMeter != nil {
		s.usageMeter.WithMetrics(m)
	}
	return s
}

// WithUsageMeter attaches a shared workspace usage meter.
func (s *Server) WithUsageMeter(um *usage.Meter) *Server {
	if um != nil {
		if s.metrics != nil {
			um.WithMetrics(s.metrics)
		}
		s.usageMeter = um
	}
	return s
}

// UsageMeter returns the server's workspace usage meter.
func (s *Server) UsageMeter() *usage.Meter {
	return s.usageMeter
}

// WithDispatcher attaches the notification dispatcher so workspace deletion can
// immediately cancel in-flight deliveries and purge per-workspace queues.
func (s *Server) WithDispatcher(d *notify.Dispatcher) *Server {
	s.dispatcher = d
	return s
}

// WithPoller attaches the ingest-position source used by /health and /readyz.
// A poller that also reports per-network status — the multi-network
// supervisor, which is the only thing that can — is wired for that in the
// same call, so main does not have to know which shape it is holding.
func (s *Server) WithPoller(p PositionReader) *Server {
	s.poller = p
	if ns, ok := p.(NetworkStatusReader); ok {
		s.networkState = ns
	}
	return s
}

// WithNetworks declares the chains this instance polls, primary first, so
// monitor writes can validate a requested network instead of accepting a name
// nothing will ever ingest. Passing config.NetworkNames(cfg.Networks) is the
// wire-up; an instance that polls one network still passes it, because "is
// mainnet a legal network here?" is a question with a per-instance answer.
func (s *Server) WithNetworks(names []string) *Server {
	s.networkNames = names
	return s
}

// defaultNetwork is the chain a monitor lands on when the request does not
// name one: the primary, which is the only chain a single-network instance
// polls. Empty when the server has no configured list, which leaves a monitor
// unlabelled exactly as it was before networks existed.
func (s *Server) defaultNetwork() string {
	if len(s.networkNames) == 0 {
		return ""
	}
	return s.networkNames[0]
}

// WithLeadership attaches the leader-election status reported by /health. Not
// wiring it leaves the leadership fields out, exactly as an older deployment
// behaved.
func (s *Server) WithLeadership(r LeaderReader) *Server {
	s.leader = r
	return s
}

// WithPaging enables outbound acknowledgement sync to external paging
// providers. Optional.
func (s *Server) WithPaging(p *notify.PagingSync) *Server {
	s.paging = p
	return s
}

// WithReadyzLagThreshold fails /readyz when ledger lag exceeds n.
// Zero (the default) leaves the probe unaffected so existing deployments
// cannot start failing without opting in.
func (s *Server) WithReadyzLagThreshold(n uint32) *Server {
	s.readyzLagThreshold = n
	return s
}

// WithRateLimit installs the per-client API limiter. Passing RPS <= 0
// leaves the limiter disabled (the zero-value default).
func (s *Server) WithRateLimit(cfg RateLimitConfig) *Server {
	s.rateLimit = cfg
	return s
}

// WithAuth requires the configured credentials on every API route except
// the probes. A nil authenticator, or one with no tokens, leaves the API
// open — the behaviour an unconfigured deployment had before authentication
// existed. main builds one authenticator and shares it with the dashboard,
// so a session minted at /login also satisfies this middleware.
//
// It also carries over a manager set earlier, because an authenticator that
// does not know about the token table rejects every scoped token it is
// offered: /tokens would mint credentials that cannot authenticate.
func (s *Server) WithAuth(a *auth.Authenticator) *Server {
	s.a = a
	s.auth = a
	if a != nil && s.tokens != nil {
		a.WithTokens(s.tokens)
	}
	return s
}

// WithTokens enables scoped API tokens: the /tokens endpoints, and with them
// the ability to hand out a credential that can create a monitor and nothing
// else. The same *auth.Manager the dashboard is given, so both mint through
// one set of rules about what a token may hold.
//
// The authenticator is told as well, in whichever order the two setters are
// called: minting a token and then refusing to authenticate it is a broken
// feature that looks like a wrong scope list.
func (s *Server) WithTokens(m *auth.Manager) *Server {
	s.tokens = m
	if s.auth != nil {
		s.auth.WithTokens(m)
	}
	return s
}

// WithRoles attached role enforcement to the API router.
//
// It is gone: the roles are enforced by the router itself, from the table in
// internal/api/roles.go, and there is one enforcement path rather than three
// that have to be kept in step.

// Routes returns the API router. Mounted under /api/v1 by cmd/sorobeacon.
//
// Middleware order: auth before the role check, so a request's credential is
// resolved once and the role check reads it from there. The role check comes
// before the rate limiter, so a flood of requests from a credential that is
// not allowed here costs one role comparison and returns 403 without
// allocating a limiter bucket. The limiter then only has to protect the
// served (authenticated and authorised) traffic.
func (s *Server) Routes() chi.Router {
	mux := chi.NewRouter()
	mux.Use(middleware.Recoverer)
	mux.Use(s.metricsContextMiddleware)
	mux.Use(MaxBodyMiddlewareWithResolver(s.limitForRequest, s.metrics))
	mux.Use(s.auditRejectedAuthMiddleware)
	mux.Use(AuthMiddleware(s.auth, s.log))
	mux.Use(auth.RoleCheck{
		Authenticator: s.auth,
		Table:         routeRoles,
		RoutePath:     routePath,
		RouteExists: func(method, path string) bool {
			// The router is the authority on which routes exist, so a
			// request for a path that does not exist is left to the 404
			// handler instead of being answered 403.
			return mux.Match(chi.NewRouteContext(), method, path)
		},
		Deny: s.denyRole,
	}.Middleware())
	mux.Use(RateLimitMiddleware(s.rateLimit))
	mux.Use(s.usageMiddleware)
	mux.Use(s.queryBudgetMiddleware)
	mux.Use(s.degradedMiddleware)
	mux.Use(s.idempotencyMiddleware)
	// Innermost, so only authenticated, rate-limited requests are audited
	// and an audit failure never blocks the request.
	mux.Use(AuditMiddlewareWithOptions(s.store, s.rateLimit.TrustForwarded, s.log))
	// JSON clients hitting a typo'd path or the wrong method should get
	// the same envelope as every other API error, not chi's plain-text
	// 404/405. The dashboard mux is a different router and is untouched.
	mux.NotFound(s.notFound)
	mux.MethodNotAllowed(s.methodNotAllowed)

	mux.Route("/monitors", func(r chi.Router) {
		r.Post("/", s.createMonitor)
		r.With(conditionalGET).Get("/", s.listMonitors)
		r.Post("/bulk", s.bulkMonitors)
		r.Get("/trash", s.listDeletedMonitors)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", s.getMonitor)
			r.Get("/stats", s.monitorStats)
			r.Patch("/", s.updateMonitor)
			r.Delete("/", s.deleteMonitor)
			r.Post("/soft-delete", s.softDeleteMonitor)
			r.Post("/restore", s.restoreMonitor)
			r.Post("/duplicate", s.duplicateMonitor)
			r.Post("/rules/dry-run", s.dryRun)
			r.Post("/rules", s.createRule)
			r.Get("/rules", s.listRules)
			r.Post("/rules/bulk", s.createRulesBulk)
			r.Patch("/rules/{ruleID}", s.updateRule)
			r.Delete("/rules/{ruleID}", s.deleteRule)
			r.Get("/escalation", s.getMonitorEscalation)
			r.Put("/escalation", s.putMonitorEscalation)
			r.Delete("/escalation", s.deleteMonitorEscalation)
			r.Get("/delivery-budget", s.getDeliveryBudget)
			r.Put("/delivery-budget", s.putDeliveryBudget)
			r.Post("/delivery-budget/reset", s.resetDeliveryBudget)
		})
	})

	mux.Route("/channels", func(r chi.Router) {
		r.Post("/", s.createChannel)
		r.With(conditionalGET).Get("/", s.listChannels)
		r.Post("/bulk", s.bulkChannels)
		r.Post("/{id}/duplicate", s.duplicateChannel)
		r.Get("/{id}", s.getChannel)
		// Registered under the channel's own id rather than under /stats:
		// the statistics are one channel's, not the instance's.
		r.Get("/{id}/stats", s.withConditionalETag(s.channelStatsChangeKey, s.channelStats))
		r.Patch("/{id}", s.updateChannel)
		r.Delete("/{id}", s.deleteChannel)
		r.Post("/{id}/test", s.testChannel)
		r.Get("/{id}/keys", s.listChannelSigningKeys)
		r.Get("/{id}/devices", s.listPushDevices)
		r.Put("/{id}/devices/{deviceID}", s.registerPushDevice)
		r.Delete("/{id}/devices/{deviceID}", s.deletePushDevice)
		r.Post("/{id}/keys/rotate", s.rotateChannelSigningKey)
		r.Post("/{id}/keys/{keyID}/retire", s.retireChannelSigningKey)
		r.Post("/{id}/keys/{keyID}/revoke", s.revokeChannelSigningKey)
	})

	mux.Route("/maintenance-windows", func(r chi.Router) {
		r.Post("/", s.createMaintenanceWindow)
		r.Get("/", s.listMaintenanceWindows)
		r.Get("/{id}", s.getMaintenanceWindow)
		r.Patch("/{id}", s.updateMaintenanceWindow)
		r.Delete("/{id}", s.deleteMaintenanceWindow)
	})

	mux.Route("/inhibitions", func(r chi.Router) {
		r.Post("/", s.createInhibition)
		r.Get("/", s.listInhibitions)
		r.Delete("/{sourceID}/{targetID}", s.deleteInhibition)
	})

	mux.Route("/templates", func(r chi.Router) {
		r.Post("/", s.createTemplate)
		r.Get("/", s.listTemplates)
		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", s.getTemplate)
			r.Patch("/", s.updateTemplate)
			r.Delete("/", s.deleteTemplate)
			r.Post("/instantiate", s.instantiateTemplate)
			r.Post("/instantiate/bulk", s.bulkInstantiateTemplate)
		})
	})

	mux.Post("/monitors/import", s.importContracts)
	mux.Post("/ingest", s.ingest)
	// Trigger endpoint: accept external events and create alerts via rule
	// evaluation.
	mux.Post("/triggers", s.triggerHandler)

	mux.Route("/tokens", func(r chi.Router) {
		r.Post("/", s.createToken)
		r.Get("/", s.listTokens)
		r.Get("/{id}", s.getToken)
		r.Post("/{id}/rotate", s.rotateToken)
		r.Post("/{id}/abandon", s.abandonTokenRotation)
		r.Post("/{id}/revoke", s.revokeToken)
	})

	mux.Route("/graphql/operations", func(r chi.Router) {
		r.Post("/", s.registerPersistedOperation)
		r.Get("/", s.listPersistedOperations)
		r.Get("/{id}", s.getPersistedOperation)
		r.Delete("/{id}", s.deletePersistedOperation)
	})

	mux.Get("/alerts", s.withConditionalETag(s.alertChangeKey, s.listAlerts))
	// Registered before /alerts.csv and the /alerts/{id}/... routes for
	// readability; chi matches the static segment either way.
	mux.Get("/alerts/stream", s.streamAlerts)
	mux.Get("/alerts.csv", s.exportAlertsCSV)
	mux.Get("/alerts/export", s.exportAlertsNDJSON)
	mux.Get("/alerts/{id}/deliveries", s.listDeliveries)
	mux.Post("/alerts/{id}/deliveries/{channelID}/retry", s.retryDelivery)
	mux.Get("/dead-letters/groups", s.listDeadLetterGroups)
	mux.Post("/dead-letters/bulk/redrive", s.bulkRedriveDeadLetters)
	mux.Post("/dead-letters/bulk/discard", s.bulkDiscardDeadLetters)
	mux.Get("/dead-letters", s.listDeadLetters)
	mux.Post("/dead-letters/{id}/redrive", s.redriveDeadLetter)
	mux.Post("/dead-letters/{id}/discard", s.discardDeadLetter)
	mux.Post("/alerts/{id}/acknowledge", s.acknowledgeAlert)
	mux.Get("/health", s.health)
	mux.Get("/livez", s.livez)
	mux.Get("/readyz", s.readyz)
	mux.Get("/poller", s.pollerStatus)
	mux.Get("/version", s.version)
	mux.Get("/rule-types", s.listRuleTypes)
	mux.Get("/stats", s.stats)
	mux.Get("/stats/alerts-daily", s.withConditionalETag(s.alertsDailyChangeKey, s.alertsDaily))
	mux.Get("/usage", s.usage)
	mux.Get("/quotas", s.getQuotas)
	mux.Put("/quotas", s.putQuotas)
	mux.Get("/retention", s.getRetention)
	mux.Put("/retention", s.putRetention)
	mux.Delete("/retention", s.deleteRetention)
	mux.Get("/workspace/export", s.exportWorkspace)
	mux.Get("/audit", s.listAudit)

	mux.Route("/workspaces/{id}", func(r chi.Router) {
		r.Get("/export", s.exportWorkspace)
		r.Delete("/", s.deleteWorkspace)
		r.Post("/delete", s.deleteWorkspace)
		r.Get("/delete", s.getWorkspaceDeletion)
	})

	return mux
}

// --- helpers ---

// parseListFilter reads the shared listing query params (enabled, limit,
// cursor, plus monitors-only q/sort) used by GET /monitors and GET
// /channels so they stay on the same dialect as GET /alerts.
func parseListFilter(w http.ResponseWriter, r *http.Request) (store.ListFilter, bool) {
	q := r.URL.Query()
	f := store.ListFilter{EnabledOnly: q.Get("enabled") == "true"}
	switch q.Get("enabled") {
	case "true":
		t := true
		f.Enabled = &t
	case "false":
		t := false
		f.Enabled = &t
	}
	f.Query = strings.TrimSpace(q.Get("q"))
	f.Type = strings.TrimSpace(q.Get("type"))
	// Network narrows a list to one chain. Unset means every network an
	// instance polls, which is what a caller that predates multi-network sees.
	f.Network = strings.ToLower(strings.TrimSpace(q.Get("network")))
	// A repeated ?tag= ANDs: the caller gets monitors carrying every named
	// tag. Normalisation drops blanks, so ?tag= with no value is no filter.
	f.Tags = store.NormalizeTags(q["tag"])
	if v := q.Get("sort"); v != "" {
		switch v {
		case "name", "id", "created_at":
			f.Sort = v
		default:
			writeErr(w, r, http.StatusBadRequest, "invalid sort")
			return f, false
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeErr(w, r, http.StatusBadRequest, "invalid limit")
			return f, false
		}
		f.Limit = n
	}
	if v := q.Get("cursor"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeErr(w, r, http.StatusBadRequest, "invalid cursor")
			return f, false
		}
		f.AfterID = id
	}
	return f, true
}

// effectivePageLimit is the size ListMonitorsPage / ListChannelsPage will
// actually return: a missing or >500 limit becomes 50, matching the store.
func effectivePageLimit(limit int) int {
	if limit <= 0 || limit > 500 {
		return 50
	}
	return limit
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// FieldError is one entry in the optional "details" array on the error
// envelope. Field is a dotted JSON path (rules[0].params.min_amount);
// Reason is the human-readable failure for that field.
type FieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// writeNoContent ends a successful DELETE (and similar) with 204 and the
// same no-store directive as JSON bodies, so a proxy cannot reuse the
// pre-delete listing that used to live at this URL.
func writeNoContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// writeErr emits the structured error envelope using the default taxonomy code for the status.
func writeErr(w http.ResponseWriter, r *http.Request, status int, msg string, details ...FieldError) {
	writeErrCode(w, r, status, apierr.CodeFromStatus(status), msg, details...)
}

// writeErrCode emits the structured error envelope with an explicit machine-readable taxonomy code.
func writeErrCode(w http.ResponseWriter, r *http.Request, status int, code string, msg string, details ...FieldError) {
	if code == "" {
		code = apierr.CodeFromStatus(status)
	}
	body := map[string]any{
		"error":      msg,
		"code":       code,
		"request_id": reqid.From(r),
	}
	if len(details) > 0 {
		body["details"] = details
	}
	writeJSON(w, status, body)
}

// writeValidation reports one or more field-level problems as a 400.
// A single detail keeps that field's reason as the top-level error so
// existing clients still see "name is required"; several details share
// the summary "validation failed" and list every field in details.
func writeValidation(w http.ResponseWriter, r *http.Request, details []FieldError) {
	if len(details) == 0 {
		return
	}
	msg := details[0].Reason
	if len(details) > 1 {
		msg = "validation failed"
	}
	writeErrCode(w, r, http.StatusBadRequest, apierr.CodeInvalidArgument, msg, details...)
}

// writeUnprocessable reports problems that make a well-formed request
// impossible to satisfy: the request was understood, and what it carries
// cannot be turned into a valid result. The details list every problem,
// keyed by the field, rule index or parameter it belongs to, so a caller can
// see all of them at once instead of fixing one per round trip.
func writeUnprocessable(w http.ResponseWriter, r *http.Request, details []FieldError) {
	if len(details) == 0 {
		return
	}
	writeErrCode(w, r, http.StatusUnprocessableEntity, apierr.CodeInvalidArgument, "validation failed", details...)
}

// detailsFromErr turns a Validate / constructor error into envelope
// details. FieldErrors from the rules registry keep their paths, prefixed
// so nested params show up as params.min_amount rather than a flattened
// string. Anything else is a single detail on prefix.
func detailsFromErr(prefix string, err error) []FieldError {
	if err == nil {
		return nil
	}
	var fields rules.FieldErrors
	if errors.As(err, &fields) && len(fields) > 0 {
		out := make([]FieldError, 0, len(fields))
		for _, d := range fields {
			out = append(out, FieldError{Field: joinPath(prefix, d.Field), Reason: d.Reason})
		}
		return out
	}
	var one rules.FieldError
	if errors.As(err, &one) && (one.Field != "" || one.Reason != "") {
		return []FieldError{{Field: joinPath(prefix, one.Field), Reason: one.Reason}}
	}
	return []FieldError{{Field: prefix, Reason: err.Error()}}
}

func joinPath(prefix, field string) string {
	switch {
	case prefix == "":
		return field
	case field == "":
		return prefix
	default:
		return prefix + "." + field
	}
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	writeErrCode(w, r, http.StatusNotFound, apierr.CodeNotFound, "not found")
}

func (s *Server) methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	// Chi's custom MethodNotAllowed handler replaces the default, which
	// is what would have set Allow. Ask the router which methods this
	// path actually accepts instead of hardcoding a list.
	if allow := allowHeader(r); allow != "" {
		w.Header().Set("Allow", allow)
	}
	writeErrCode(w, r, http.StatusMethodNotAllowed, apierr.CodeMethodNotAllowed, "method not allowed")
}

func allowHeader(r *http.Request) string {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil || rctx.Routes == nil {
		return ""
	}
	path := rctx.RoutePath
	if path == "" {
		if r.URL.RawPath != "" {
			path = r.URL.RawPath
		} else {
			path = r.URL.Path
		}
	}
	candidates := []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions,
	}
	var allow []string
	for _, m := range candidates {
		if rctx.Routes.Match(chi.NewRouteContext(), m, path) {
			allow = append(allow, m)
		}
	}
	return strings.Join(allow, ", ")
}

// fail maps store errors to HTTP responses using the error taxonomy.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var quotaErr *store.QuotaExceededError
	if errors.As(err, &quotaErr) {
		s.writeQuotaExceeded(w, r, quotaErr)
		return
	}
	c := apierr.Classify(err)
	if c.Code == apierr.CodeQuotaExceeded {
		s.writeQuotaExceeded(w, r, nil)
		return
	}
	if c.Code == apierr.CodeInternalError {
		s.log.Error("api error", "request_id", reqid.From(r), "err", err)
	}
	if c.Status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
		if s.breaker != nil {
			s.breaker.RecordFailure(err)
		}
		if s.metrics != nil {
			s.metrics.RecordDatabaseUnavailable()
		}
	}
	writeErrCode(w, r, c.Status, c.Code, c.Message)
}

func (s *Server) isDegraded() bool {
	if rep, ok := s.store.(store.DegradationReporter); ok && rep.Degraded() {
		return true
	}
	if s.breaker != nil && s.breaker.Degraded() {
		return true
	}
	return false
}

// isExemptFromDegraded reports whether a path is allowed to answer during degraded mode.
func isExemptFromDegraded(path string) bool {
	p := strings.TrimPrefix(path, "/api/v1")
	switch p {
	case "/livez", "/readyz", "/health", "/version", "/poller":
		return true
	}
	return false
}

// degradedMiddleware fails fast with 503 Service Unavailable when the store is degraded,
// protecting the recovering database from request stampedes.
func (s *Server) degradedMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isExemptFromDegraded(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if s.isDegraded() {
			w.Header().Set("Retry-After", "5")
			writeErrCode(w, r, http.StatusServiceUnavailable, apierr.CodeServiceUnavailable, "database unavailable: service operating in degraded mode")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// constraintMessage describes a constraint violation in the caller's terms.
// It never quotes the statement that failed or the constraint's name: the
// caller needs to know what to change, not what the database said about it.
func constraintMessage(err error) string {
	kind, ok := store.ConstraintKindOf(err)
	if !ok {
		return "the request violates a database constraint"
	}
	switch kind {
	case store.ConstraintForeignKey:
		return "the request references a record that does not exist"
	case store.ConstraintCheck:
		return "the request contains a value the database refuses"
	case store.ConstraintUnique:
		return "the request conflicts with an existing record"
	default:
		return "the request violates a database constraint"
	}
}

type metricsCtxKey struct{}

func (s *Server) metricsContextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.metrics != nil {
			r = r.WithContext(context.WithValue(r.Context(), metricsCtxKey{}, s.metrics))
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) limitForRequest(r *http.Request) int64 {
	path := r.URL.Path
	trimmed := strings.TrimPrefix(path, "/api/v1")
	if s.endpointBodyLimits != nil {
		if limit, ok := s.endpointBodyLimits[trimmed]; ok && limit > 0 {
			return limit
		}
		if limit, ok := s.endpointBodyLimits[path]; ok && limit > 0 {
			return limit
		}
	}
	if strings.HasSuffix(trimmed, "/bulk") || strings.HasSuffix(trimmed, "/import") {
		if s.bulkMaxBodyBytes > 0 {
			return s.bulkMaxBodyBytes
		}
		return DefaultBulkMaxBodyBytes
	}
	if s.maxBodyBytes > 0 {
		return s.maxBodyBytes
	}
	return DefaultMaxBodyBytes
}

func metricsFrom(ctx context.Context) *metrics.Metrics {
	if ctx == nil {
		return nil
	}
	if m, ok := ctx.Value(metricsCtxKey{}).(*metrics.Metrics); ok {
		return m
	}
	return nil
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			if m := metricsFrom(r.Context()); m != nil {
				m.RecordBodyRejection(rejectionLimitType(r))
			}
			writeErr(w, r, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeErr(w, r, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	if err := json.Unmarshal(data, v); err != nil {
		writeErr(w, r, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func pathID(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, name), 10, 64)
}

// --- health & stats ---

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	status := http.StatusOK
	out := map[string]any{"status": "ok", "db": "ok", "rpc": "ok"}
	if err := s.store.Ping(ctx); err != nil {
		out["status"], out["db"] = "degraded", err.Error()
		status = http.StatusServiceUnavailable
	}
	if h, err := s.rpc.GetHealth(ctx); err != nil {
		out["status"], out["rpc"] = "degraded", err.Error()
		status = http.StatusServiceUnavailable
	} else {
		out["rpc_latest_ledger"] = h.LatestLedger
	}
	// Per-network detail. `rpc` above is the primary chain's source only, so
	// without this an instance polling mainnet and testnet would report
	// itself healthy while one of the two is unreachable and silently
	// missing alerts. A single-network instance has no supervisor and adds
	// nothing — the `rpc` field already answers the question.
	if s.networkState != nil {
		statuses := s.networkState.Statuses(ctx)
		out["networks"] = statuses
		for _, ns := range statuses {
			if ns.Source != "ok" {
				out["status"], status = "degraded", http.StatusServiceUnavailable
			}
		}
	}
	s.attachPoller(out)
	s.attachLeadership(out)
	writeJSON(w, status, out)
}

// attachLeadership adds whether this instance holds the poller lease. A
// follower is healthy — it serves the API and the dashboard normally — so this
// only reports the role; it never changes the status code. Absent when no
// lease is wired.
func (s *Server) attachLeadership(out map[string]any) {
	if s.leader == nil {
		return
	}
	st := s.leader.Status()
	out["leader"] = st.Leader
	out["leader_election"] = st.Enabled
	if st.Leader && !st.Since.IsZero() {
		out["leader_since"] = st.Since.UTC().Format(time.RFC3339)
	}
}

// attachPoller adds last processed / chain ledger / lag / last poll time
// when a successful poll has completed. Absent before then — zeros would
// read as "perfectly in sync".
func (s *Server) attachPoller(out map[string]any) {
	if s.poller == nil {
		return
	}
	pos := s.poller.Position()
	if !pos.Ready() {
		return
	}
	out["last_processed_ledger"] = pos.LastProcessedLedger
	out["latest_chain_ledger"] = pos.LatestChainLedger
	out["ledger_lag"] = pos.Lag()
	out["last_successful_poll"] = pos.LastSuccessfulPoll.UTC().Format(time.RFC3339)
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, buildinfo.Current())
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetStats(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setRetentionHorizonHeaders(w, st.PrunedBefore, st.RetentionPolicySource)
	writeJSON(w, http.StatusOK, st)
}

type alertsDailyResponse struct {
	Timezone              string                `json:"timezone"`
	Days                  []store.AlertDayCount `json:"days"`
	PrunedBefore          *time.Time            `json:"pruned_before,omitempty"`
	RetentionPolicySource string                `json:"retention_policy_source,omitempty"`
}

func (s *Server) alertsDaily(w http.ResponseWriter, r *http.Request) {
	days, err := s.store.AlertCountsByDay(r.Context(), store.AlertSeriesDays)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if days == nil {
		days = []store.AlertDayCount{}
	}
	prunedBefore, policySource := s.workspaceRetentionHorizon(r.Context())
	setRetentionHorizonHeaders(w, prunedBefore, policySource)
	writeJSON(w, http.StatusOK, alertsDailyResponse{
		Timezone:              "UTC",
		Days:                  days,
		PrunedBefore:          prunedBefore,
		RetentionPolicySource: policySource,
	})
}
