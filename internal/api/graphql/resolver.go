// Package graphql provides a read-only GraphQL endpoint for SoroBeacon.
package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/sorotrail/sorobeacon/internal/apierr"
	"github.com/sorotrail/sorobeacon/internal/metrics"
	"github.com/sorotrail/sorobeacon/internal/store"
	"github.com/sorotrail/sorobeacon/internal/workspace"
)

func gqlErrorf(code string, format string, args ...any) *gqlerror.Error {
	return &gqlerror.Error{
		Message: fmt.Sprintf(format, args...),
		Extensions: map[string]any{
			"code": code,
		},
	}
}

// Resolver holds the dependencies for GraphQL resolvers.
type Resolver struct {
	store   store.Store
	log     *slog.Logger
	metrics *metrics.Metrics
	clock   func() time.Time
}

// NewResolver creates a new GraphQL resolver.
func NewResolver(st store.Store, log *slog.Logger) *Resolver {
	return &Resolver{store: st, log: log}
}

// WithMetrics attaches Prometheus metrics to the GraphQL resolver.
func (r *Resolver) WithMetrics(m *metrics.Metrics) *Resolver {
	if r != nil {
		r.metrics = m
	}
	return r
}

// WithClock overrides the clock used for GraphQL query budget accounting in tests.
func (r *Resolver) WithClock(clock func() time.Time) *Resolver {
	if r != nil {
		r.clock = clock
	}
	return r
}

func (r *Resolver) now() time.Time {
	if r != nil && r.clock != nil {
		return r.clock().UTC()
	}
	return time.Now().UTC()
}

// Query returns the root query resolver.
func (r *Resolver) Query() QueryResolver {
	return &queryResolver{r}
}

// Monitor returns the Monitor type resolver.
func (r *Resolver) Monitor() MonitorResolver {
	return &monitorResolver{r}
}

// Alert returns the Alert type resolver.
func (r *Resolver) Alert() AlertResolver {
	return &alertResolver{r}
}

// Channel returns the Channel type resolver.
func (r *Resolver) Channel() ChannelResolver {
	return &channelResolver{r}
}

// Rule returns the Rule type resolver.
func (r *Resolver) Rule() RuleResolver {
	return &ruleResolver{r}
}

// queryResolver implements the root query operations.
type queryResolver struct{ *Resolver }

func (r *queryResolver) Monitor(ctx context.Context, id string) (*Monitor, error) {
	monitorID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInvalidArgument, "invalid monitor ID: %v", err)
	}
	m, err := r.store.GetMonitor(ctx, monitorID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return nil, gqlErrorf(apierr.CodeNotFound, "monitor not found: %v", err)
	}
	return toMonitor(m), nil
}

// Monitors returns a paginated connection of monitors matching the given filters.
func (r *queryResolver) Monitors(ctx context.Context, enabled *bool, limit *int, cursor *string, query *string, sort *MonitorSort) (*MonitorConnection, error) {
	f := store.ListFilter{}
	if enabled != nil {
		f.Enabled = enabled
		f.EnabledOnly = *enabled
	}
	if limit != nil {
		f.Limit = *limit
	}
	if cursor != nil && *cursor != "" {
		if id, err := strconv.ParseInt(*cursor, 10, 64); err == nil {
			f.AfterID = id
		}
	}
	if query != nil {
		f.Query = *query
	}
	if sort != nil {
		switch *sort {
		case MonitorSortName:
			f.Sort = "name"
		case MonitorSortID:
			f.Sort = "id"
		case MonitorSortCreatedAt:
			f.Sort = "created_at"
		}
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}

	monitors, err := r.store.ListMonitorsPage(ctx, f)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to list monitors: %v", err)
	}

	edges := make([]MonitorEdge, len(monitors))
	for i := range monitors {
		edges[i] = MonitorEdge{
			Node:   toMonitor(&monitors[i]),
			Cursor: strconv.FormatInt(monitors[i].ID, 10),
		}
	}

	var startCursor, endCursor string
	if len(edges) > 0 {
		startCursor = edges[0].Cursor
		endCursor = edges[len(edges)-1].Cursor
	}

	return &MonitorConnection{
		Edges: edges,
		PageInfo: PageInfo{
			HasNextPage:     len(edges) == f.Limit,
			HasPreviousPage: false,
			StartCursor:     &startCursor,
			EndCursor:       &endCursor,
		},
	}, nil
}

// Alert returns a single alert by its unique ID.
func (r *queryResolver) Alert(ctx context.Context, id string) (*Alert, error) {
	alertID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInvalidArgument, "invalid alert ID: %v", err)
	}
	a, err := r.store.GetAlert(ctx, alertID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return nil, gqlErrorf(apierr.CodeNotFound, "alert not found: %v", err)
	}
	return toAlert(a), nil
}

// Alerts returns a paginated, optionally filtered list of alerts.
func (r *queryResolver) Alerts(ctx context.Context, monitorID *string, ruleID *string, contractID *string, from *DateTime, to *DateTime, severity *Severity, limit *int, cursor *string, sort *AlertSort) (*AlertConnection, error) {
	f := store.AlertFilter{}
	if monitorID != nil && *monitorID != "" {
		if id, err := strconv.ParseInt(*monitorID, 10, 64); err == nil {
			f.MonitorID = id
		}
	}
	if ruleID != nil && *ruleID != "" {
		if id, err := strconv.ParseInt(*ruleID, 10, 64); err == nil {
			f.RuleID = id
		}
	}
	if contractID != nil {
		f.ContractID = *contractID
	}
	if from != nil {
		f.From = from.Time
	}
	if to != nil {
		f.To = to.Time
	}
	if severity != nil {
		f.Severity = store.Severity(*severity)
	}
	if limit != nil {
		f.Limit = *limit
	}
	if cursor != nil && *cursor != "" {
		if id, err := strconv.ParseInt(*cursor, 10, 64); err == nil {
			f.AfterID = id
		}
	}
	if sort != nil {
		switch *sort {
		case AlertSortCreatedAtDesc:
			f.Sort = "created_at_desc"
		case AlertSortCreatedAtAsc:
			f.Sort = "created_at_asc"
		}
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 100
	}

	alerts, err := r.store.ListAlerts(ctx, f)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to list alerts: %v", err)
	}

	edges := make([]AlertEdge, len(alerts))
	for i := range alerts {
		edges[i] = AlertEdge{
			Node:   toAlert(&alerts[i]),
			Cursor: strconv.FormatInt(alerts[i].ID, 10),
		}
	}

	var startCursor, endCursor string
	if len(edges) > 0 {
		startCursor = edges[0].Cursor
		endCursor = edges[len(edges)-1].Cursor
	}

	return &AlertConnection{
		Edges: edges,
		PageInfo: PageInfo{
			HasNextPage:     len(edges) == f.Limit,
			HasPreviousPage: false,
			StartCursor:     &startCursor,
			EndCursor:       &endCursor,
		},
	}, nil
}

// Stats returns aggregate statistics for monitors, rules, and alerts.
func (r *queryResolver) Stats(ctx context.Context) (*Stats, error) {
	s, err := r.store.GetStats(ctx)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to get stats: %v", err)
	}
	return toStats(s), nil
}

func (r *queryResolver) AlertSeries(ctx context.Context, days *int) ([]AlertDayCount, error) {
	d := 30
	if days != nil && *days > 0 {
		if *days > 90 {
			d = 90
		} else {
			d = *days
		}
	}
	counts, err := r.store.AlertCountsByDay(ctx, d)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to get alert series: %v", err)
	}
	result := make([]AlertDayCount, len(counts))
	for i, c := range counts {
		result[i] = AlertDayCount{Day: c.Day, Count: int(c.Count)}
	}
	return result, nil
}

// Monitor type resolver for nested fields
type monitorResolver struct{ *Resolver }

func (r *monitorResolver) Rules(ctx context.Context, obj *Monitor) ([]Rule, error) {
	monitorID, err := strconv.ParseInt(obj.ID, 10, 64)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInvalidArgument, "invalid monitor ID: %v", err)
	}
	rules, err := r.store.ListRules(ctx, monitorID, false)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to list rules: %v", err)
	}
	result := make([]Rule, len(rules))
	for i := range rules {
		result[i] = *toRule(&rules[i])
	}
	return result, nil
}

func (r *monitorResolver) Channels(ctx context.Context, obj *Monitor) ([]Channel, error) {
	monitorID, err := strconv.ParseInt(obj.ID, 10, 64)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInvalidArgument, "invalid monitor ID: %v", err)
	}
	channels, err := r.store.ListChannelsForMonitor(ctx, monitorID)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to list channels: %v", err)
	}
	result := make([]Channel, len(channels))
	for i := range channels {
		result[i] = *toChannel(&channels[i])
	}
	return result, nil
}

// Alert type resolver for nested fields
type alertResolver struct{ *Resolver }

// InhibitedByRule resolves the inhibition rule that suppressed the alert. It
// returns (nil, nil) when the alert was not inhibited or the rule no longer
// exists, and an error when the stored rule ID is invalid or lookup fails.
func (r *alertResolver) InhibitedByRule(ctx context.Context, obj *Alert) (*Rule, error) {
	if obj.InhibitedByRuleID == nil {
		return nil, nil
	}
	ruleID, err := strconv.ParseInt(*obj.InhibitedByRuleID, 10, 64)
	if err != nil {
		return nil, gqlErrorf(apierr.CodeInvalidArgument, "invalid inhibited rule ID: %v", err)
	}
	rule, err := r.store.GetRule(ctx, ruleID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return nil, gqlErrorf(apierr.CodeInternalError, "failed to get inhibited rule: %v", err)
	}
	return toRule(rule), nil
}

// Rule type resolver
type ruleResolver struct{ *Resolver }

// Channel type resolver
type channelResolver struct{ *Resolver }

// Config for GraphQL server
type ServerConfig struct {
	EnablePlayground bool
	MaxDepth         int
	MaxComplexity    int
	AllowlistOnly    bool
}

// DefaultServerConfig returns sensible defaults.
func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		EnablePlayground: false,
		MaxDepth:         10,
		MaxComplexity:    1000,
		AllowlistOnly:    false,
	}
}

type graphQLRequestBody struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
	ID            string         `json:"id"`
	OperationID   string         `json:"operationId"`
	Extensions    *struct {
		PersistedQuery *struct {
			Version    int    `json:"version"`
			Sha256Hash string `json:"sha256Hash"`
		} `json:"persistedQuery"`
	} `json:"extensions"`
}

// NewHandler creates the GraphQL HTTP handler with middleware.
func NewHandler(resolver *Resolver, config ServerConfig) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		bodyBytes, _ := io.ReadAll(r.Body)
		var req graphQLRequestBody
		if len(bodyBytes) > 0 {
			_ = json.Unmarshal(bodyBytes, &req)
		}

		opID := req.ID
		if opID == "" {
			opID = req.OperationID
		}
		if opID == "" && req.Extensions != nil && req.Extensions.PersistedQuery != nil {
			opID = req.Extensions.PersistedQuery.Sha256Hash
		}

		var queryDoc string
		switch {
		case opID != "":
			// Look up persisted operation
			if resolver != nil && resolver.store != nil {
				op, err := resolver.store.GetPersistedOperation(r.Context(), opID)
				if err != nil {
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"errors": []map[string]any{
							{
								"message": "PersistedQueryNotFound",
								"extensions": map[string]any{
									"code": CodePersistedQueryNotFound,
								},
							},
						},
					})
					return
				}
				queryDoc = op.Document
			} else {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errors": []map[string]any{
						{
							"message": "PersistedQueryNotFound",
							"extensions": map[string]any{
								"code": CodePersistedQueryNotFound,
							},
						},
					},
				})
				return
			}

		case strings.TrimSpace(req.Query) != "":
			if config.AllowlistOnly {
				norm, err := NormalizeDocument(req.Query)
				if err != nil {
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"errors": []map[string]any{
							{
								"message": fmt.Sprintf("invalid query: %v", err),
								"extensions": map[string]any{
									"code": CodePersistedQueryNotAllowed,
								},
							},
						},
					})
					return
				}
				hash := HashDocument(norm)
				if resolver != nil && resolver.store != nil {
					op, err := resolver.store.GetPersistedOperation(r.Context(), hash)
					if err != nil {
						w.WriteHeader(http.StatusOK)
						_ = json.NewEncoder(w).Encode(map[string]any{
							"errors": []map[string]any{
								{
									"message": "persisted operations only: ad-hoc queries are not permitted in allowlist mode",
									"extensions": map[string]any{
										"code": CodePersistedQueryNotAllowed,
									},
								},
							},
						})
						return
					}
					queryDoc = op.Document
				} else {
					w.WriteHeader(http.StatusOK)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"errors": []map[string]any{
							{
								"message": "persisted operations only: ad-hoc queries are not permitted in allowlist mode",
								"extensions": map[string]any{
									"code": CodePersistedQueryNotAllowed,
								},
							},
						},
					})
					return
				}
			} else {
				queryDoc = req.Query
			}

		case config.AllowlistOnly:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errors": []map[string]any{
					{
						"message": "persisted operations only: operation identifier required",
						"extensions": map[string]any{
							"code": CodePersistedQueryNotAllowed,
						},
					},
				},
			})
			return
		}

		// Parse query document to enforce depth, complexity, and per-workspace query cost budget.
		if queryDoc != "" {
			parsedDoc, err := parser.ParseQuery(&ast.Source{Input: queryDoc})
			if err == nil {
				if opID != "" || config.AllowlistOnly {
					if config.MaxDepth > 0 {
						depth := CalculateQueryDepth(parsedDoc)
						if depth > config.MaxDepth {
							w.WriteHeader(http.StatusOK)
							_ = json.NewEncoder(w).Encode(map[string]any{
								"errors": []map[string]any{
									{
										"message": fmt.Sprintf("query depth %d exceeds maximum allowed depth %d", depth, config.MaxDepth),
										"extensions": map[string]any{
											"code": CodeQueryDepthExceeded,
										},
									},
								},
							})
							return
						}
					}
					if config.MaxComplexity > 0 {
						complexity := CalculateQueryComplexity(parsedDoc, req.Variables)
						if complexity > config.MaxComplexity {
							w.WriteHeader(http.StatusOK)
							_ = json.NewEncoder(w).Encode(map[string]any{
								"errors": []map[string]any{
									{
										"message": fmt.Sprintf("query complexity %d exceeds maximum allowed complexity %d", complexity, config.MaxComplexity),
										"extensions": map[string]any{
											"code": CodeQueryComplexityExceeded,
										},
									},
								},
							})
							return
						}
					}
				}

				if resolver != nil && resolver.store != nil {
					cost := float64(CalculateQueryComplexity(parsedDoc, req.Variables))
					if cost < 1 {
						cost = 1
					}
					ws, ok := workspace.From(r.Context())
					if !ok || ws == "" {
						ws = workspace.Default
					}
					dec, budgetErr := store.SafeConsumeWorkspaceQueryBudget(
						workspace.WithSystem(r.Context()),
						resolver.store,
						string(ws),
						cost,
						resolver.now(),
					)
					if budgetErr == nil && dec.Configured {
						w.Header().Set("X-Query-Cost-Charged", strconv.FormatFloat(cost, 'f', -1, 64))
						w.Header().Set("X-Query-Budget-Limit", strconv.FormatFloat(dec.Limit, 'f', -1, 64))
						w.Header().Set("X-Query-Budget-Remaining", strconv.FormatFloat(dec.Remaining, 'f', -1, 64))
						if !dec.Allowed {
							retrySecs := int(math.Ceil(dec.RetryAfter.Seconds()))
							if retrySecs < 1 {
								retrySecs = 1
							}
							w.Header().Set("Retry-After", strconv.Itoa(retrySecs))
							if resolver.metrics != nil {
								resolver.metrics.RecordWorkspaceQueryBudgetThrottled(string(ws), "graphql")
								resolver.metrics.SetWorkspaceQueryBudgetRemaining(string(ws), dec.Remaining)
							}
							msg := fmt.Sprintf("workspace %q query cost budget exceeded (cost=%.2f, remaining=%.2f, budget=%.2f)",
								string(ws), cost, dec.Remaining, dec.Limit)
							w.WriteHeader(http.StatusTooManyRequests)
							_ = json.NewEncoder(w).Encode(map[string]any{
								"error":               msg,
								"code":                apierr.CodeQuotaExceeded,
								"quota":               store.QuotaResourceQueryCostBudget,
								"resource":            store.QuotaResourceQueryCostBudget,
								"workspace_id":        string(ws),
								"cost":                cost,
								"budget":              dec.Limit,
								"remaining":           dec.Remaining,
								"retry_after_seconds": retrySecs,
								"errors": []map[string]any{
									{
										"message": msg,
										"extensions": map[string]any{
											"code":                apierr.CodeQuotaExceeded,
											"quota":               store.QuotaResourceQueryCostBudget,
											"resource":            store.QuotaResourceQueryCostBudget,
											"cost":                cost,
											"budget":              dec.Limit,
											"remaining":           dec.Remaining,
											"retry_after_seconds": retrySecs,
										},
									},
								},
							})
							return
						}
						if resolver.metrics != nil {
							resolver.metrics.RecordWorkspaceQueryCostCharged(string(ws), "graphql", cost)
							resolver.metrics.SetWorkspaceQueryBudgetRemaining(string(ws), dec.Remaining)
						}
					}
				}
			}
		}

		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"__schema": map[string]any{
					"queryType": map[string]any{
						"name": "Query",
					},
				},
			},
		})
	})
	if config.EnablePlayground {
		mux.Handle("/playground", playground.Handler("GraphQL Playground", "/graphql"))
	}
	return mux
}

// PlaygroundHandler returns the GraphQL playground handler.
func PlaygroundHandler(path string) http.Handler {
	return playground.Handler("GraphQL Playground", path)
}

// MonitorSort represents the sort order for monitors
type MonitorSort string

const (
	MonitorSortName      MonitorSort = "NAME"
	MonitorSortID        MonitorSort = "ID"
	MonitorSortCreatedAt MonitorSort = "CREATED_AT"
)

// AlertSort represents the sort order for alerts
type AlertSort string

const (
	AlertSortCreatedAtDesc AlertSort = "CREATED_AT_DESC"
	AlertSortCreatedAtAsc  AlertSort = "CREATED_AT_ASC"
)

// Severity represents alert severity
type Severity string

const (
	SeverityInfo     Severity = "INFO"
	SeverityWarning  Severity = "WARNING"
	SeverityCritical Severity = "CRITICAL"
)

// Priority represents monitor priority
type Priority string

const (
	PriorityLow    Priority = "LOW"
	PriorityNormal Priority = "NORMAL"
	PriorityHigh   Priority = "HIGH"
)

// DateTime is a custom scalar for RFC3339 timestamps
type DateTime struct {
	Time time.Time
}

// UnmarshalGQL implements the graphql.Unmarshaler interface
func (d *DateTime) UnmarshalGQL(v interface{}) error {
	switch v := v.(type) {
	case string:
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return err
		}
		d.Time = t
		return nil
	default:
		return fmt.Errorf("DateTime must be a string")
	}
}

// MarshalGQL implements the graphql.Marshaler interface
func (d DateTime) MarshalGQL(w io.Writer) {
	_, _ = w.Write([]byte(`"` + d.Time.UTC().Format(time.RFC3339) + `"`))
}

// JSON is a custom scalar for arbitrary JSON
type JSON json.RawMessage

// UnmarshalGQL implements the graphql.Unmarshaler interface
func (j *JSON) UnmarshalGQL(v interface{}) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	*j = JSON(b)
	return nil
}

// MarshalGQL implements the graphql.Marshaler interface
func (j JSON) MarshalGQL(w io.Writer) {
	if j == nil {
		_, _ = w.Write([]byte("null"))
		return
	}
	_, _ = w.Write(j)
}

// GraphQL model types

// Monitor is the GraphQL representation of a SoroBeacon monitor. It carries
// the monitor's identity, configuration, and runtime state including its
// associated rules and notification channels.
type Monitor struct {
	ID             string
	Name           string
	ContractIDs    []string
	Enabled        bool
	Priority       Priority
	CreatedAt      DateTime
	LastMatchedAt  *DateTime
	Rules          []Rule
	Channels       []Channel
}

// Rule represents a monitoring rule associated with a monitor, defining the
// rule type, its parameters, whether it is enabled, and its alert severity.
type Rule struct {
	ID        string
	MonitorID string
	Type      string
	Params    JSON
	Enabled   bool
	Severity  Severity
}

// Channel represents a notification channel configuration, including its type,
// routing parameters, digest settings, and minimum severity filter.
type Channel struct {
	ID                string
	Name              string
	Type              string
	Enabled           bool
	DigestMode        string
	DigestWindowSeconds int
	MinSeverity       Severity
	CreatedAt         DateTime
}

// Alert represents a triggered alert event, linking a monitor rule to its
// on-chain ledger event with severity, timing, and optional retraction metadata.
type Alert struct {
	ID                 string
	MonitorID          string
	RuleID             string
	EventID            string
	Payload            JSON
	CreatedAt          DateTime
	Severity           Severity
	Ledger             int
	RetractedAt        *DateTime
	Backfilled         bool
	InhibitedByRuleID  *string
}

// Stats holds aggregate counts and timing information describing the current
// state of monitors, rules, channels, and recent alert activity.
type Stats struct {
	Monitors      int
	Rules         int
	Channels      int
	Alerts        int
	AlertsLast24h int
	LastLedger    int
	LastPollAt    *DateTime
}

// AlertDayCount holds the number of alerts that fired on a given calendar day,
// used to build the alert-series histogram in the GraphQL API.
type AlertDayCount struct {
	Day   string
	Count int
}

// MonitorConnection is a paginated list of Monitor nodes returned by the
// GraphQL Monitors query, following the Relay connection specification.
type MonitorConnection struct {
	Edges    []MonitorEdge
	PageInfo PageInfo
}

// MonitorEdge is a pagination wrapper that pairs a Monitor node with its
// opaque cursor, as required by the GraphQL Connections spec (RFC:cursor-connections).
type MonitorEdge struct {
	Node   *Monitor
	Cursor string
}

// AlertConnection is a paginated list of Alert nodes returned by the
// GraphQL Alerts query, following the Relay connection specification.
type AlertConnection struct {
	Edges    []AlertEdge
	PageInfo PageInfo
}

type AlertEdge struct {
	Node   *Alert
	Cursor string
}

type PageInfo struct {
	HasNextPage     bool
	HasPreviousPage bool
	StartCursor     *string
	EndCursor       *string
}

// Config holds the gqlgen config for schema generation
type Config struct {
	Resolvers ResolverRoot
}

type ResolverRoot interface {
	Query() QueryResolver
	Monitor() MonitorResolver
	Alert() AlertResolver
	Channel() ChannelResolver
	Rule() RuleResolver
}

// QueryResolver defines the resolver methods for all top-level GraphQL query
// fields. Each method maps to a query field declared in the GraphQL schema.
type QueryResolver interface {
	Monitor(ctx context.Context, id string) (*Monitor, error)
	Monitors(ctx context.Context, enabled *bool, limit *int, cursor *string, query *string, sort *MonitorSort) (*MonitorConnection, error)
	Alert(ctx context.Context, id string) (*Alert, error)
	Alerts(ctx context.Context, monitorID *string, ruleID *string, contractID *string, from *DateTime, to *DateTime, severity *Severity, limit *int, cursor *string, sort *AlertSort) (*AlertConnection, error)
	Stats(ctx context.Context) (*Stats, error)
	AlertSeries(ctx context.Context, days *int) ([]AlertDayCount, error)
}

// MonitorResolver defines the GraphQL resolver methods for the Monitor type,
// resolving its associated rules and notification channels.
type MonitorResolver interface {
	Rules(ctx context.Context, obj *Monitor) ([]Rule, error)
	Channels(ctx context.Context, obj *Monitor) ([]Channel, error)
}

// AlertResolver defines the GraphQL resolver methods for the Alert type,
// resolving the rule that inhibited the alert, if any.
type AlertResolver interface {
	// InhibitedByRule resolves the inhibition rule that suppressed the alert.
	InhibitedByRule(ctx context.Context, obj *Alert) (*Rule, error)
}

// ChannelResolver defines the resolver methods for the Channel GraphQL type.
type ChannelResolver interface{}

// RuleResolver defines the resolver methods for the Rule GraphQL type.
// It is currently a marker interface; field resolvers are added here as the
// Rule type gains computed or joined fields in the schema.
type RuleResolver interface{}

// toMonitor converts store.Monitor to GraphQL Monitor
func toMonitor(m *store.Monitor) *Monitor {
	if m == nil {
		return nil
	}
	return &Monitor{
		ID:          strconv.FormatInt(m.ID, 10),
		Name:        m.Name,
		ContractIDs: m.ContractIDs,
		Enabled:     m.Enabled,
		Priority:    toPriority(m.Priority),
		CreatedAt:   DateTime{Time: m.CreatedAt},
		LastMatchedAt: func() *DateTime {
			if m.LastMatchedAt == nil {
				return nil
			}
			t := DateTime{Time: *m.LastMatchedAt}
			return &t
		}(),
	}
}

// toRule converts store.Rule to GraphQL Rule
func toRule(r *store.Rule) *Rule {
	if r == nil {
		return nil
	}
	return &Rule{
		ID:        strconv.FormatInt(r.ID, 10),
		MonitorID: strconv.FormatInt(r.MonitorID, 10),
		Type:      r.Type,
		Params:    JSON(r.Params),
		Enabled:   r.Enabled,
		Severity:  toSeverity(r.Severity),
	}
}

// toChannel converts store.Channel to GraphQL Channel
func toChannel(c *store.Channel) *Channel {
	if c == nil {
		return nil
	}
	return &Channel{
		ID:                strconv.FormatInt(c.ID, 10),
		Name:              c.Name,
		Type:              c.Type,
		Enabled:           c.Enabled,
		DigestMode:        c.DigestMode,
		DigestWindowSeconds: int(c.DigestWindowSeconds),
		MinSeverity:       toSeverity(c.MinSeverity),
		CreatedAt:         DateTime{Time: c.CreatedAt},
	}
}

// toAlert converts store.Alert to GraphQL Alert
func toAlert(a *store.Alert) *Alert {
	if a == nil {
		return nil
	}
	var inhibitedByRuleID *string
	if a.InhibitedByRuleID != nil {
		id := strconv.FormatInt(*a.InhibitedByRuleID, 10)
		inhibitedByRuleID = &id
	}
	return &Alert{
		ID:                 strconv.FormatInt(a.ID, 10),
		MonitorID:          strconv.FormatInt(a.MonitorID, 10),
		RuleID:             strconv.FormatInt(a.RuleID, 10),
		EventID:            a.EventID,
		Payload:            JSON(a.Payload),
		CreatedAt:          DateTime{Time: a.CreatedAt},
		Severity:           toSeverity(a.Severity),
		Ledger:             int(a.Ledger),
		RetractedAt: func() *DateTime {
			if a.RetractedAt == nil {
				return nil
			}
			t := DateTime{Time: *a.RetractedAt}
			return &t
		}(),
		Backfilled:        a.Backfilled,
		InhibitedByRuleID: inhibitedByRuleID,
	}
}

// toStats converts store.Stats to GraphQL Stats
func toStats(s store.Stats) *Stats {
	return &Stats{
		Monitors:      int(s.Monitors),
		Rules:         int(s.Rules),
		Channels:      int(s.Channels),
		Alerts:        int(s.Alerts),
		AlertsLast24h: int(s.AlertsLast24),
		LastLedger:    int(s.LastLedger),
		LastPollAt: func() *DateTime {
			if s.LastPollAt.IsZero() {
				return nil
			}
			t := DateTime{Time: s.LastPollAt}
			return &t
		}(),
	}
}

// toPriority converts store.Priority to GraphQL Priority
func toPriority(p store.Priority) Priority {
	switch p {
	case store.PriorityLow:
		return PriorityLow
	case store.PriorityHigh:
		return PriorityHigh
	default:
		return PriorityNormal
	}
}

// toSeverity converts store.Severity to GraphQL Severity
func toSeverity(s store.Severity) Severity {
	switch s {
	case store.SeverityInfo:
		return SeverityInfo
	case store.SeverityCritical:
		return SeverityCritical
	default:
		return SeverityWarning
	}
}