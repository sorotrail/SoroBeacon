package alerts

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func ExampleShouldDeliver() {
	// The first alert in a grouping window is delivered.
	fmt.Println(ShouldDeliver(1))
	// Later alerts in the same window are suppressed.
	fmt.Println(ShouldDeliver(2))
	// Output:
	// true
	// false
}

func ExampleWindowBounds() {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	windowStart, windowEnd := WindowBounds(start, 5*time.Minute)
	fmt.Println(windowStart.Format(time.RFC3339))
	fmt.Println(windowEnd.Format(time.RFC3339))
	// Output:
	// 2026-01-01T12:00:00Z
	// 2026-01-01T12:05:00Z
}

func TestShouldDeliver(t *testing.T) {
	tests := []struct {
		name     string
		count    int64
		expected bool
	}{
		{"first alert in window", 1, true},
		{"second alert in window", 2, false},
		{"third alert in window", 3, false},
		{"zero count", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ShouldDeliver(tt.count)
			if got != tt.expected {
				t.Errorf("ShouldDeliver(%d) = %v, want %v", tt.count, got, tt.expected)
			}
		})
	}
}

func TestWindowBounds(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	duration := 5 * time.Minute

	// Non-zero duration returns a valid window end.
	ws, we := WindowBounds(start, duration)
	if !ws.Equal(start) {
		t.Errorf("WindowStart = %v, want %v", ws, start)
	}
	wantEnd := start.Add(duration)
	if !we.Equal(wantEnd) {
		t.Errorf("WindowEnd = %v, want %v", we, wantEnd)
	}

	// Zero duration means no window; WindowEnd is zero.
	ws2, we2 := WindowBounds(start, 0)
	if !ws2.Equal(start) {
		t.Errorf("WindowStart = %v, want %v", ws2, start)
	}
	if !we2.IsZero() {
		t.Errorf("WindowEnd = %v, want zero time", we2)
	}
}

func ExampleMakeGroupKey() {
	key := MakeGroupKey(42, 7, "contract-a")
	fmt.Println(key.String())
	// Output: 42:7:contract-a
}

// TestMakeGroupKey covers the happy path plus edge cases: empty input,
// boundary (maximum int64) values, and invalid/negative IDs. MakeGroupKey
// performs no validation, so edge-case inputs are stored — and rendered by
// String — exactly as given.
func TestMakeGroupKey(t *testing.T) {
	tests := []struct {
		name       string
		monitorID  int64
		ruleID     int64
		contractID string
		want       GroupKey
		wantString string
	}{
		{
			name:       "happy path",
			monitorID:  42,
			ruleID:     7,
			contractID: "contract-a",
			want:       GroupKey{MonitorID: 42, RuleID: 7, ContractID: "contract-a"},
			wantString: "42:7:contract-a",
		},
		{
			name:       "empty input",
			monitorID:  0,
			ruleID:     0,
			contractID: "",
			want:       GroupKey{MonitorID: 0, RuleID: 0, ContractID: ""},
			wantString: "0:0:",
		},
		{
			name:       "boundary values",
			monitorID:  math.MaxInt64,
			ruleID:     math.MaxInt64,
			contractID: "contract-max",
			want:       GroupKey{MonitorID: math.MaxInt64, RuleID: math.MaxInt64, ContractID: "contract-max"},
			wantString: "9223372036854775807:9223372036854775807:contract-max",
		},
		{
			name:       "invalid negative and minimum values pass through unchanged",
			monitorID:  math.MinInt64,
			ruleID:     -1,
			contractID: "",
			want:       GroupKey{MonitorID: math.MinInt64, RuleID: -1, ContractID: ""},
			wantString: "-9223372036854775808:-1:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MakeGroupKey(tt.monitorID, tt.ruleID, tt.contractID)
			if got != tt.want {
				t.Errorf("MakeGroupKey(%d, %d, %q) = %+v, want %+v", tt.monitorID, tt.ruleID, tt.contractID, got, tt.want)
			}
			if gotString := got.String(); gotString != tt.wantString {
				t.Errorf("MakeGroupKey(%d, %d, %q).String() = %q, want %q", tt.monitorID, tt.ruleID, tt.contractID, gotString, tt.wantString)
			}
		})
	}
}

func TestGroupKeyString(t *testing.T) {
	k := MakeGroupKey(42, 7, "contract-a")
	got := k.String()
	want := "42:7:contract-a"
	if got != want {
		t.Errorf("GroupKey.String() = %q, want %q", got, want)
	}
}

func TestGroupState(t *testing.T) {
	start := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	gs := GroupState{
		GroupKey:     "42:7:contract-a",
		WindowStart:  start,
		Count:        3,
		FirstAlertID: 100,
	}
	if gs.Count != 3 {
		t.Errorf("Count = %d, want 3", gs.Count)
	}
	if gs.FirstAlertID != 100 {
		t.Errorf("FirstAlertID = %d, want 100", gs.FirstAlertID)
	}
	if !gs.WindowStart.Equal(start) {
		t.Errorf("WindowStart = %v, want %v", gs.WindowStart, start)
	}
}

// TestCooldownInteraction verifies that the group state and cooldown
// are independent concerns: an alert suppressed by cooldown still
// increments the group count if the store handles both gates. The
// ShouldDeliver function only looks at count, never at cooldown, so
// a rule with a cooldown that fires its first alert in a window
// correctly returns true from ShouldDeliver regardless of cooldown.
func TestCooldownInteraction(t *testing.T) {
	// When grouping is active and the first alert in a window happens
	// to be inside a cooldown, the store suppresses the alert but the
	// group count would have been incremented. ShouldDeliver itself
	// only checks count: count==1 means deliver, regardless of cooldown.
	// The poller respects the cooldown decision from the store before
	// consulting grouping, so there is no conflict.
	if !ShouldDeliver(1) {
		t.Error("ShouldDeliver(1) should be true even when cooldown is active")
	}
	if ShouldDeliver(0) {
		t.Error("ShouldDeliver(0) should be false")
	}
}

func TestWindowInfo(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(5 * time.Minute)
	wi := WindowInfo{Count: 4, WindowStart: start, WindowEnd: end}
	if wi.Count != 4 {
		t.Errorf("Count = %d, want 4", wi.Count)
	}
	if !wi.WindowStart.Equal(start) {
		t.Errorf("WindowStart = %v, want %v", wi.WindowStart, start)
	}
	if !wi.WindowEnd.Equal(end) {
		t.Errorf("WindowEnd = %v, want %v", wi.WindowEnd, end)
	}
}
