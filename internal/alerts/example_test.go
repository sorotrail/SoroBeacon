package alerts

import (
	"fmt"
	"log"
	"time"
)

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
