package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sorotrail/sorobeacon/internal/store"
)

// A request naming an unknown channel must change nothing: the monitor used to
// be saved before the channel was found to be missing.
func TestMonitorUnknownChannelChangesNothing(t *testing.T) {
	srv, st, cleanup := newTestAPIServerWithSQLite(t)
	defer cleanup()
	ctx := context.Background()
	const contract = "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC"

	send := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}

	rec := send(http.MethodPost, "/monitors", `{"name":"new","contract_ids":["`+contract+`"],"channel_ids":[99]}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "channel_ids[0]")
	monitors, err := st.ListMonitors(ctx, false)
	require.NoError(t, err)
	require.Empty(t, monitors)

	m := store.Monitor{Name: "before", ContractIDs: []string{contract}, Enabled: true}
	require.NoError(t, st.CreateMonitor(ctx, &m))
	rec = send(http.MethodPatch, "/monitors/1", `{"name":"after","channel_ids":[99]}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	got, err := st.GetMonitor(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, "before", got.Name)
}
