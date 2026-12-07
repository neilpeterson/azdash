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

func (f failing) FindResources(context.Context, azure.ResourceQuery) ([]azure.Resource, error) {
	return nil, f.err
}

func (f failing) MetricDefinitions(context.Context, string) ([]azure.MetricDefinition, error) {
	return nil, f.err
}

// clientsOrFailing builds the Azure clients, or stand-ins that return err.
func clientsOrFailing() *azure.Clients {
	c, err := azure.New()
	if err != nil {
		return &azure.Clients{Metrics: failing{err}, Logs: failing{err}, Discovery: failing{err}}
	}
	return c
}
