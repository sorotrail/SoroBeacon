package graphql_test

import (
	"fmt"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleDefaultPersistedOperations lists the canonical first-party dashboard
// operations used to seed the persisted-query allowlist. Each entry also carries
// a content-addressed ID and its normalized document, omitted here for brevity.
func ExampleDefaultPersistedOperations() {
	for _, op := range graphql.DefaultPersistedOperations() {
		fmt.Println(op.Name)
	}
	// Output:
	// DashboardStats
	// DashboardMonitors
	// DashboardAlerts
	// DashboardAlertSeries
}
