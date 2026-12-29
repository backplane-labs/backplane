package config_test

import (
	"strings"
	"testing"

	"github.com/backplane-labs/backplane/pkg/backplane/config"
	"github.com/backplane-labs/backplane/pkg/backplane/internal/link"
)

type boundGateway struct {
	Address string        `json:"address,omitempty"`
	Region  string        `json:"region,omitempty"`
	Key     config.Secret `bound:"address, region"  json:"key,omitempty"`
}

type boundUnknown struct {
	Key config.Secret `bound:"missing" json:"key,omitempty"`
}

type boundPlain struct {
	Address string `json:"address,omitempty"`
	Key     string `bound:"address"          json:"key,omitempty"`
}

type boundConfig[T any] struct {
	config.Backplane `json:"backplane"`

	Gateway config.Live[T] `json:"gateway,omitempty"`
}

func TestBoundTag(t *testing.T) {
	t.Parallel()

	rt, err := config.Open[boundConfig[boundGateway]](t.Context(), config.WithoutFile())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = rt.Close() })

	f, err := link.ConfigState(rt).Schema().LookupPath("gateway.key")
	if err != nil {
		t.Fatal(err)
	}

	got := f.GetAnnotations()["backplane.bound"].GetListValue().GetItems()
	if len(got) != 2 || got[0].GetStringValue() != "address" || got[1].GetStringValue() != "region" {
		t.Fatalf("bound to %v", got)
	}
}

// A binding that protects nothing fails the start.
func TestBoundTagRejected(t *testing.T) {
	t.Parallel()

	_, unknown := config.Open[boundConfig[boundUnknown]](t.Context(), config.WithoutFile())
	if unknown == nil || !strings.Contains(unknown.Error(), `gateway: key: bound: no such field next to the secret: "missing"`) {
		t.Errorf("unknown field: %v", unknown)
	}

	_, plain := config.Open[boundConfig[boundPlain]](t.Context(), config.WithoutFile())
	if plain == nil || !strings.Contains(plain.Error(), "gateway: key: bound: only a secret field is bound to others") {
		t.Errorf("plain field: %v", plain)
	}
}
