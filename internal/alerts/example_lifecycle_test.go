package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/sorotrail/sorobeacon/internal/store"
	"github.com/sorotrail/sorobeacon/internal/workspace"
)

// ExampleNewFlappingDetector builds a detector and evaluates three alerts that
// are each separated by more than the quiet-after gap inside the window.
func ExampleNewFlappingDetector() {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	detector := NewFlappingDetector(FlappingConfig{
		Episodes:   3,
		Window:     15 * time.Minute,
		QuietAfter: 2 * time.Minute,
	}).WithClock(func() time.Time { return now })

	state := detector.Evaluate([]time.Time{
		now.Add(-10 * time.Minute),
		now.Add(-5 * time.Minute),
		now.Add(-1 * time.Minute),
	})
	fmt.Printf("flapping=%t episodes=%d\n", state.Flapping, state.Episodes)
	// Output: flapping=true episodes=3
}

// ExampleAcknowledge acknowledges an open alert and records who acknowledged it.
func ExampleAcknowledge() {
	ctx := context.Background()
	st, cleanup := openExampleStore()
	defer cleanup()

	alertID := seedExampleAlert(ctx, st, "demo")
	wsCtx := workspace.With(ctx, "demo")

	alert, err := Acknowledge(wsCtx, st, alertID, "alice")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("acknowledged_by=%s acknowledged=%t\n", alert.AcknowledgedBy, alert.AcknowledgedAt != nil)
	// Output: acknowledged_by=alice acknowledged=true
}

// ExampleResolve resolves an open alert and reports that it is now resolved.
func ExampleResolve() {
	ctx := context.Background()
	st, cleanup := openExampleStore()
	defer cleanup()

	alertID := seedExampleAlert(ctx, st, "demo")
	wsCtx := workspace.With(ctx, "demo")

	alert, err := Resolve(wsCtx, st, alertID, "bob")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("acknowledged_by=%s resolved=%t\n", alert.AcknowledgedBy, ResolvedAt(alert.ID) != nil)
	// Output: acknowledged_by=bob resolved=true
}

// ExampleResolveAt resolves an alert with an explicit clock timestamp so the
// recorded resolution time is deterministic.
func ExampleResolveAt() {
	ctx := context.Background()
	st, cleanup := openExampleStore()
	defer cleanup()

	alertID := seedExampleAlert(ctx, st, "demo")
	wsCtx := workspace.With(ctx, "demo")
	resolvedAt := time.Date(2026, 11, 5, 13, 0, 0, 0, time.UTC)

	alert, err := ResolveAt(wsCtx, st, alertID, "oncall-1", resolvedAt)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("resolved_by=%s resolved_at=%s\n", alert.AcknowledgedBy, ResolvedAt(alert.ID).Format(time.RFC3339))
	// Output: resolved_by=oncall-1 resolved_at=2026-11-05T13:00:00Z
}

func openExampleStore() (*store.SQLite, func()) {
	resolutionMu.Lock()
	resolvedAlertMap = map[int64]resolutionRecord{}
	resolutionMu.Unlock()

	dir, err := os.MkdirTemp("", "alerts-example-")
	if err != nil {
		log.Fatal(err)
	}
	dbURL := "sqlite://" + filepath.Join(dir, "example.db")
	if err := store.Migrate(dbURL); err != nil {
		_ = os.RemoveAll(dir)
		log.Fatal(err)
	}
	st, err := store.NewSQLite(context.Background(), dbURL)
	if err != nil {
		_ = os.RemoveAll(dir)
		log.Fatal(err)
	}
	return st, func() {
		st.Close()
		_ = os.RemoveAll(dir)
	}
}

func seedExampleAlert(ctx context.Context, st store.Store, ws workspace.ID) int64 {
	sysCtx := workspace.WithSystem(ctx)
	wsCtx := workspace.With(ctx, ws)

	if err := st.EnsureWorkspace(sysCtx, ws); err != nil {
		log.Fatal(err)
	}
	ch := &store.Channel{
		Name:    "demo-webhook",
		Type:    "webhook",
		Config:  json.RawMessage(`{"url":"https://example.com/hook"}`),
		Enabled: true,
	}
	if err := st.CreateChannel(wsCtx, ch); err != nil {
		log.Fatal(err)
	}
	mon := &store.Monitor{
		Name:        "demo-monitor",
		ContractIDs: []string{"CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		Enabled:     true,
		ChannelIDs:  []int64{ch.ID},
	}
	if err := st.CreateMonitor(wsCtx, mon); err != nil {
		log.Fatal(err)
	}
	rule := &store.Rule{
		MonitorID: mon.ID,
		Type:      "event_emitted",
		Params:    json.RawMessage(`{}`),
		Enabled:   true,
	}
	if err := st.CreateRule(wsCtx, rule); err != nil {
		log.Fatal(err)
	}
	alert := &store.Alert{
		MonitorID: mon.ID,
		RuleID:    rule.ID,
		EventID:   "evt-example",
		Payload:   json.RawMessage(`{}`),
	}
	if _, err := st.CreateAlert(wsCtx, alert); err != nil {
		log.Fatal(err)
	}
	return alert.ID
}
