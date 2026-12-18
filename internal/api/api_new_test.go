package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sorotrail/sorobeacon/internal/notify"
	"github.com/sorotrail/sorobeacon/internal/rules"
	"github.com/sorotrail/sorobeacon/internal/store"
)

type breakerStore struct {
	*fakeStore
	breaker *store.StoreBreaker
}

func (b *breakerStore) Breaker() *store.StoreBreaker { return b.breaker }

func TestNewDefaults(t *testing.T) {
	customBreaker := store.NewStoreBreaker(7, time.Minute)
	tests := []struct {
		name        string
		st          store.Store
		reg         *rules.Registry
		f           *notify.Factory
		rpc         HealthChecker
		wantSame    *store.StoreBreaker
		wantNonNilB bool
	}{
		{
			name:        "all nil dependencies still build a safe server",
			wantNonNilB: true,
		},
		{
			name:     "store-supplied breaker is reused",
			st:       &breakerStore{fakeStore: &fakeStore{}, breaker: customBreaker},
			wantSame: customBreaker,
		},
		{
			name:        "store with nil breaker falls back to a default breaker",
			st:          &breakerStore{fakeStore: &fakeStore{}, breaker: nil},
			wantNonNilB: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := New(tt.st, tt.reg, tt.f, tt.rpc, nil)
			require.NotNil(t, srv)

			assert.Equal(t, tt.st, srv.store)
			assert.Equal(t, tt.reg, srv.registry)
			assert.Equal(t, tt.f, srv.factory)
			assert.Equal(t, tt.rpc, srv.rpc)
			assert.Equal(t, DefaultMaxBodyBytes, srv.maxBodyBytes)
			assert.Equal(t, DefaultBulkMaxBodyBytes, srv.bulkMaxBodyBytes)
			assert.NotNil(t, srv.endpointBodyLimits)
			assert.Empty(t, srv.endpointBodyLimits)
			assert.NotNil(t, srv.broadcaster)
			assert.Equal(t, defaultStreamHeartbeat, srv.streamHeartbeat)
			assert.NotNil(t, srv.usageMeter)
			assert.Empty(t, srv.networkNames)
			assert.Equal(t, "", srv.defaultNetwork())

			if tt.wantSame != nil {
				assert.Same(t, tt.wantSame, srv.breaker)
			} else if tt.wantNonNilB {
				assert.NotNil(t, srv.breaker)
			}
		})
	}
}
