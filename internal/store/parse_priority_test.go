package store_test

import (
	"testing"

	"github.com/sorotrail/sorobeacon/internal/store"
	"github.com/stretchr/testify/assert"
)

func TestParsePriority(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		want   store.Priority
		wantOK bool
	}{
		{"empty defaults to normal", "", store.PriorityNormal, true},
		{"low", "low", store.PriorityLow, true},
		{"normal", "normal", store.PriorityNormal, true},
		{"high", "high", store.PriorityHigh, true},

		{"unknown value", "urgent", "", false},
		{"wrong case", "High", "", false},
		{"padded", " low ", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := store.ParsePriority(tt.in)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}
