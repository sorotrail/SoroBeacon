package store_test

import (
	"testing"
	"time"

	"github.com/sorotrail/sorobeacon/internal/store"
	"github.com/stretchr/testify/require"
)

func TestParseRetentionDuration(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{name: "hours", raw: "24h", want: 24 * time.Hour},
		{name: "days", raw: "7d", want: 7 * 24 * time.Hour},
		{name: "fractional days", raw: "1.5d", want: 36 * time.Hour},
		{name: "trims whitespace", raw: " 30d ", want: 30 * 24 * time.Hour},
		{name: "empty", raw: "", wantErr: true},
		{name: "invalid syntax", raw: "not-a-duration", wantErr: true},
		{name: "zero days", raw: "0d", wantErr: true},
		{name: "negative days", raw: "-1d", wantErr: true},
		{name: "shorter than one second", raw: "500ms", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.ParseRetentionDuration(tc.raw)
			if tc.wantErr {
				require.ErrorIs(t, err, store.ErrInvalidRetention)
				require.Zero(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestFormatRetentionSummaryHappyPath(t *testing.T) {
	policy := store.WorkspaceRetentionPolicy{
		WorkspaceID:               "ws123",
		PolicySource:              "workspace",
		EffectiveRetention:        "24h",
		EffectiveRetentionSeconds: 86400,
	}

	summary := store.FormatRetentionSummary(policy)
	require.Contains(t, summary, "workspace=ws123")
	require.Contains(t, summary, "policy_source=workspace")
	require.Contains(t, summary, "retention=24h")
}

func TestFormatRetentionSummaryErrorPath(t *testing.T) {
	policy := store.WorkspaceRetentionPolicy{
		WorkspaceID:               "ws456",
		PolicySource:              "unset",
		EffectiveRetentionSeconds: 0,
	}

	summary := store.FormatRetentionSummary(policy)
	require.Contains(t, summary, "workspace=ws456")
	require.Contains(t, summary, "policy_source=unset")
	require.Contains(t, summary, "retention=unset")
}

func TestFormatRetentionSummaryInstanceSource(t *testing.T) {
	policy := store.WorkspaceRetentionPolicy{
		WorkspaceID:               "ws789",
		PolicySource:              "instance",
		EffectiveRetention:        "7d",
		EffectiveRetentionSeconds: 604800,
	}

	summary := store.FormatRetentionSummary(policy)
	require.Contains(t, summary, "workspace=ws789")
	require.Contains(t, summary, "policy_source=instance")
	require.Contains(t, summary, "retention=7d")
}
