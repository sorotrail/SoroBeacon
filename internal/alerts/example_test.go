package alerts

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/sorotrail/sorobeacon/internal/store"
)

// exampleAlertStore is a minimal store that serves one alert to the lifecycle
// helpers without needing a database.
type exampleAlertStore struct {
	store.Store
	alert store.Alert
}

func (s *exampleAlertStore) GetAlert(context.Context, int64) (*store.Alert, error) {
	return &s.alert, nil
}

func (s *exampleAlertStore) AcknowledgeAlert(context.Context, int64, string) error {
	return nil
}

// ExampleIsResolved resolves an alert and checks its resolution state. The
// state is false before ResolveAt and true afterwards.
func ExampleIsResolved() {
	const alertID = int64(900043)
	st := &exampleAlertStore{alert: store.Alert{ID: alertID}}

	fmt.Println(IsResolved(alertID))
	if _, err := ResolveAt(context.Background(), st, alertID, "alice", time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)); err != nil {
		log.Fatal(err)
	}
	fmt.Println(IsResolved(alertID))
	// Output:
	// false
	// true
}

// ExampleResolvedAt resolves an alert at a fixed timestamp and reads the
// recorded time back. An unknown alert has no resolved-at time.
func ExampleResolvedAt() {
	const alertID = int64(900044)
	at := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	st := &exampleAlertStore{alert: store.Alert{ID: alertID}}

	if _, err := ResolveAt(context.Background(), st, alertID, "alice", at); err != nil {
		log.Fatal(err)
	}
	fmt.Println(ResolvedAt(alertID).Format(time.RFC3339))
	fmt.Println(ResolvedAt(900045))
	// Output:
	// 2026-11-19T09:00:00Z
	// <nil>
}

// ExampleNewEnricher shows both outcomes of constructing an enricher: an empty
// endpoint disables enrichment and yields a nil *Enricher, while a configured
// endpoint yields a ready enricher whose cache starts empty.
func ExampleNewEnricher() {
	disabled, err := NewEnricher("", 0, 0)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(disabled == nil)

	enricher, err := NewEnricher("https://enrich.example.com/context", 2*time.Second, 5*time.Minute)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(enricher.Len())
	// Output:
	// true
	// 0
}

// ExampleDetectFlapping groups six alerts into three short bursts, each
// separated by more than the quiet-after gap and all inside the detection
// window. With the default configuration (three episodes), that counts as
// flapping.
func ExampleDetectFlapping() {
	at := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	alertTimes := []time.Time{
		at.Add(-14 * time.Minute),
		at.Add(-13 * time.Minute),
		at.Add(-9 * time.Minute),
		at.Add(-8 * time.Minute),
		at.Add(-4 * time.Minute),
		at.Add(-3 * time.Minute),
	}
	state := DetectFlapping(alertTimes, at, FlappingConfig{})
	fmt.Printf("flapping=%t episodes=%d alerts=%d\n", state.Flapping, state.Episodes, state.AlertCount)
	// Output: flapping=true episodes=3 alerts=6
}
