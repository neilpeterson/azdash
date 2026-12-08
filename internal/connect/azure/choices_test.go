package azure

import (
	"context"
	"errors"
	"testing"

	az "github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/connect"
)

// TestChoices (#39): subscription and resource-group parameters list their
// choices through the connection. IDs are placeholders.
func TestChoices(t *testing.T) {
	const sub = "00000000-0000-0000-0000-000000000000"
	fd := &az.FakeDiscovery{
		Subs:   []az.Named{{ID: sub, Name: "prod"}},
		Groups: map[string][]az.Named{sub: {{ID: "rg-app", Name: "rg-app"}}},
	}
	c := &Connection{name: "azure", c: az.Clients{Discovery: fd}}
	ctx := context.Background()
	subs, err := c.Choices(ctx, connect.ChoiceQuery{Type: "subscription"})
	if err != nil || len(subs) != 1 || subs[0].Value != sub || subs[0].Label != "prod" {
		t.Fatalf("subscriptions %+v %v", subs, err)
	}
	gs, err := c.Choices(ctx, connect.ChoiceQuery{Type: "resource-group", Subscription: sub})
	if err != nil || len(gs) != 1 || gs[0].Value != "rg-app" || gs[0].Label != "" {
		t.Fatalf("groups %+v %v", gs, err)
	}
	if _, err := c.Choices(ctx, connect.ChoiceQuery{Type: "resource-group"}); err == nil {
		t.Error("a resource-group list needs a subscription")
	}
	if _, err := c.Choices(ctx, connect.ChoiceQuery{Type: "choice"}); err == nil {
		t.Error("only discovered types are listed")
	}
	fd.Err = errors.New("denied")
	if _, err := c.Choices(ctx, connect.ChoiceQuery{Type: "subscription"}); err == nil {
		t.Error("a failed list fails")
	}
	if _, err := Offline().Choices(ctx, connect.ChoiceQuery{Type: "subscription"}); err == nil {
		t.Error("offline lists nothing")
	}
}
