package azure

import (
	"context"
)

// DiscoveryAPI lists what a dashboard parameter can choose (#39): ARM GET
// /subscriptions and GET /subscriptions/{id}/resourcegroups, both reads
// through the guard.
type DiscoveryAPI interface {
	Subscriptions(ctx context.Context) ([]Named, error)
	ResourceGroups(ctx context.Context, subscription string) ([]Named, error)
}
