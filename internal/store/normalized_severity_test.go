package store_test

import (
	"testing"

	"github.com/sorotrail/sorobeacon/internal/store"
	"github.com/stretchr/testify/assert"
)

func TestNormalizedSeverity(t *testing.T) {
	tests := []struct {
		name string
		in   store.Severity
		want store.Severity
	}{
		{"empty defaults to warning", "", store.SeverityWarning},
		{"info is preserved", store.SeverityInfo, store.SeverityInfo},
		{"warning is preserved", store.SeverityWarning, store.SeverityWarning},
		{"critical is preserved", store.SeverityCritical, store.SeverityCritical},
		{"unknown value is passed through unchanged", store.Severity("fatal"), store.Severity("fatal")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, store.NormalizedSeverity(tt.in))
		})
	}
}
