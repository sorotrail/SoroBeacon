package rules_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sorotrail/sorobeacon/internal/rules"
	"github.com/stretchr/testify/require"
)

func TestParseGuidanceHappyPath(t *testing.T) {
	params := json.RawMessage(`{
		"runbook_url": "https://runbooks.example.com/token/transfer",
		"response_guidance": "Confirm whether the sender is a known treasury account."
	}`)

	runbookURL, responseGuidance, err := rules.ParseGuidance(params)
	require.NoError(t, err)
	require.Equal(t, "https://runbooks.example.com/token/transfer", runbookURL)
	require.Equal(t, "Confirm whether the sender is a known treasury account.", responseGuidance)
}

func TestParseGuidanceErrorPath(t *testing.T) {
	// Invalid runbook URL scheme
	params := json.RawMessage(`{
		"runbook_url": "javascript:alert(1)",
		"response_guidance": "some guidance"
	}`)

	_, _, err := rules.ParseGuidance(params)
	require.Error(t, err)
}

func TestParseResponseGuidanceHappyPath(t *testing.T) {
	params := json.RawMessage(`{
		"response_guidance": "Confirm whether the sender is a known treasury account."
	}`)

	responseGuidance, err := rules.ParseResponseGuidance(params)
	require.NoError(t, err)
	require.Equal(t, "Confirm whether the sender is a known treasury account.", responseGuidance)
}

func TestParseResponseGuidanceErrorPath(t *testing.T) {
	// Non-string value for response_guidance should return an error
	params := json.RawMessage(`{
		"response_guidance": 12345
	}`)

	_, err := rules.ParseResponseGuidance(params)
	require.Error(t, err)
}

func TestParseGuidanceEmptyParams(t *testing.T) {
	// Empty params should return empty strings with no error
	runbookURL, responseGuidance, err := rules.ParseGuidance(json.RawMessage(""))
	require.NoError(t, err)
	require.Equal(t, "", runbookURL)
	require.Equal(t, "", responseGuidance)
}

func TestParseResponseGuidanceEmptyParams(t *testing.T) {
	// Empty params should return empty string with no error
	responseGuidance, err := rules.ParseResponseGuidance(json.RawMessage(""))
	require.NoError(t, err)
	require.Equal(t, "", responseGuidance)
}

func TestValidateRunbookURL(t *testing.T) {
	const prefix = "https://example.com/"
	atMaxLen := prefix + strings.Repeat("a", rules.MaxRunbookURLLen-len(prefix))

	tests := []struct {
		name        string
		raw         string
		want        string
		wantErr     bool
		errContains string
	}{
		{
			name: "valid https URL is trimmed",
			raw:  "  https://runbooks.example.com/token/transfer#step-1  ",
			want: "https://runbooks.example.com/token/transfer#step-1",
		},
		{
			name: "valid http URL",
			raw:  "http://runbooks.example.com/token/transfer",
			want: "http://runbooks.example.com/token/transfer",
		},
		{
			name: "uppercase scheme is normalized",
			raw:  "HTTPS://runbooks.example.com/token/transfer",
			want: "https://runbooks.example.com/token/transfer",
		},
		{
			name: "empty string is valid",
			raw:  "",
			want: "",
		},
		{
			name: "whitespace only is valid",
			raw:  "   ",
			want: "",
		},
		{
			name: "URL exactly at max length is valid",
			raw:  atMaxLen,
			want: atMaxLen,
		},
		{
			name:        "non-http scheme is rejected",
			raw:         "javascript:alert(1)",
			wantErr:     true,
			errContains: "must use http or https scheme",
		},
		{
			name:        "ftp scheme is rejected",
			raw:         "ftp://example.com/runbook",
			wantErr:     true,
			errContains: "must use http or https scheme",
		},
		{
			name:        "relative path without host is rejected",
			raw:         "/relative/path",
			wantErr:     true,
			errContains: "must use http or https scheme",
		},
		{
			name:        "https URL without host is rejected",
			raw:         "https://",
			wantErr:     true,
			errContains: "must include a valid host",
		},
		{
			name:        "URL with whitespace is rejected",
			raw:         "https://example.com/a b",
			wantErr:     true,
			errContains: "must not contain whitespace or control characters",
		},
		{
			name:        "URL over max length is rejected",
			raw:         "https://example.com/" + strings.Repeat("a", rules.MaxRunbookURLLen),
			wantErr:     true,
			errContains: "exceeds maximum length",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rules.ValidateRunbookURL(tt.raw)
			if tt.wantErr {
				require.Error(t, err)
				require.Empty(t, got)
				if tt.errContains != "" {
					require.Contains(t, err.Error(), tt.errContains)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestValidateResponseGuidance(t *testing.T) {
	atMaxLen := strings.Repeat("a", rules.MaxResponseGuidanceLen)

	tests := []struct {
		name        string
		raw         string
		want        string
		wantErr     bool
		errContains string
	}{
		{
			name: "empty string is valid",
			raw:  "",
			want: "",
		},
		{
			name: "whitespace only is valid",
			raw:  "   ",
			want: "",
		},
		{
			name: "valid note is trimmed",
			raw:  "  Confirm the sender is known.  ",
			want: "Confirm the sender is known.",
		},
		{
			name: "CRLF line endings are normalized",
			raw:  "line one\r\nline two\r\n",
			want: "line one\nline two",
		},
		{
			name: "bare CR is normalized to LF",
			raw:  "one\rtwo",
			want: "one\ntwo",
		},
		{
			name: "newlines and tabs are preserved",
			raw:  "step 1:\n\tdo the thing",
			want: "step 1:\n\tdo the thing",
		},
		{
			name: "note exactly at max length is valid",
			raw:  atMaxLen,
			want: atMaxLen,
		},
		{
			name:        "note over max length is rejected",
			raw:         atMaxLen + "x",
			wantErr:     true,
			errContains: "exceeds maximum length",
		},
		{
			name:        "invalid UTF-8 is rejected",
			raw:         "guidance \xff\xfe",
			wantErr:     true,
			errContains: "must be valid UTF-8",
		},
		{
			name:        "control character other than newline/tab is rejected",
			raw:         "good\x07bad",
			wantErr:     true,
			errContains: "must not contain control characters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rules.ValidateResponseGuidance(tt.raw)
			if tt.wantErr {
				require.Error(t, err)
				require.Empty(t, got)
				if tt.errContains != "" {
					require.Contains(t, err.Error(), tt.errContains)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseGuidanceNullValue(t *testing.T) {
	// Null runbook_url value should be treated as absent
	params := json.RawMessage(`{
		"runbook_url": null,
		"response_guidance": "some guidance"
	}`)

	runbookURL, responseGuidance, err := rules.ParseGuidance(params)
	require.NoError(t, err)
	require.Equal(t, "", runbookURL)
	require.Equal(t, "some guidance", responseGuidance)
}
