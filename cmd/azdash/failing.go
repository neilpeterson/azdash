package main

import (
	"context"
	"time"

	"github.com/neilpeterson/azdash/internal/azure"
)

// failing stands in for the Azure clients when they can't be built (for
// example no Azure CLI): every pane shows the error instead of crashing.
type failing struct{ err error }

func (f failing) List(context.Context, string, azure.MetricQuery) (azure.MetricResponse, error) {
	return azure.MetricResponse{}, f.err
}

func (f failing) QueryResource(context.Context, string, string, time.Time, time.Time) (azure.LogResponse, error) {
	return azure.LogResponse{}, f.err
}
