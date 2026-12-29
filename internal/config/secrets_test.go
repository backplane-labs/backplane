package config_test

import (
	"encoding/json"
	"testing"

	backplanev1 "github.com/backplane-labs/backplane/backplanepb/v1"
	"github.com/backplane-labs/backplane/internal/config"
	"github.com/backplane-labs/backplane/internal/registry"
)

func saved(t *testing.T, text string) map[string]json.RawMessage {
	t.Helper()

	if text == "" {
		return nil
	}

	return map[string]json.RawMessage{"gateway": json.RawMessage(text)}
}

func TestConceal(t *testing.T) {
	t.Parallel()

	sec := testManifest(t, "svc", "1.0.0").GetConfig()

	for name, tc := range map[string]struct {
		section        *backplanev1.ConfigSection
		path, in, want string
	}{
		"plain":           {sec, "suffix", `"!"`, `"!"`},
		"open list":       {sec, "tags", `["a"]`, `["a"]`},
		"nested secret":   {sec, "gateway", `{"address":"a","key":"k"}`, `{"address":"a","key":"***"}`},
		"map of secrets":  {sec, "gateway", `{"headers":{"x":"k"}}`, `{"headers":{"x":"***"}}`},
		"list of objects": {sec, "gateway", `{"peers":[{"name":"n","token":"k"}]}`, `{"peers":[{"name":"n","token":"***"}]}`},
		"unknown key":     {sec, "gateway", `{"old_password":"k"}`, `{"old_password":"***"}`},
		"other shape":     {sec, "suffix", `{"password":"k"}`, `"***"`},
		"unknown path":    {sec, "gone", `"k"`, `"***"`},
		"no manifest":     {nil, "suffix", `"k"`, `"***"`},
		"malformed":       {sec, "suffix", `{`, `"***"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := config.Conceal(tc.section, map[string]json.RawMessage{tc.path: json.RawMessage(tc.in)})
			if got[tc.path] != tc.want {
				t.Fatalf("got %s, want %s", got[tc.path], tc.want)
			}
		})
	}
}

// A masked secret sent back keeps the value in force, and a secret does not
// follow a change of the field it is bound to.
func TestSecretsOnSave(t *testing.T) {
	t.Parallel()

	const (
		pair     = `{"address":"a","key":"k"}`
		required = "SECRET_REQUIRED"
	)

	peers := `{"peers":[{"name":"a","token":"1"},{"name":"b","token":"2"}]}`

	for name, tc := range map[string]struct {
		live    map[string]any // the instance's gateway; nil: no instance
		current string
		in      string
		want    string // stored; empty: rejected
		path    string // of the violation
	}{
		"kept":                    {current: pair, in: `{"address":"a","dry_run":true,"key":"***"}`, want: `{"address":"a","dry_run":true,"key":"k"}`},
		"entered":                 {current: pair, in: `{"address":"b","key":"n"}`, want: `{"address":"b","key":"n"}`},
		"same key entered":        {current: pair, in: `{"address":"b","key":"k"}`, want: `{"address":"b","key":"k"}`},
		"cleared":                 {current: pair, in: `{"address":"b","key":""}`, want: `{"address":"b","key":""}`},
		"kept empty":              {current: `{"address":"a","key":""}`, in: `{"address":"b","key":"***"}`, want: `{"address":"b","key":""}`},
		"kept, address changed":   {current: pair, in: `{"address":"b","key":"***"}`, path: "gateway.key"},
		"kept, address dropped":   {current: pair, in: `{"key":"***"}`, path: "gateway.key"},
		"dropped, address stays":  {current: pair, in: `{"address":"a"}`, path: "gateway.key"},
		"nothing to keep":         {in: `{"key":"***"}`, path: "gateway.key"},
		"unknown instance secret": {in: `{"address":"b"}`, path: "gateway.key"},
		"inherited": {
			live: map[string]any{"address": "a", "key": "deployed"},
			in:   `{"address":"a","dry_run":true,"key":"***"}`, want: `{"address":"a","dry_run":true}`,
		},
		"inherited, address changed": {
			live: map[string]any{"address": "a", "key": "deployed"}, in: `{"address":"b"}`, path: "gateway.key",
		},
		"inherited mask, address changed": {
			live: map[string]any{"address": "a", "key": "deployed"}, in: `{"address":"b","key":"***"}`, path: "gateway.key",
		},
		"no secret anywhere": {live: map[string]any{"address": "a"}, in: `{"address":"b"}`, want: `{"address":"b"}`},
		"map":                {current: `{"headers":{"x":"1"}}`, in: `{"headers":{"x":"***","y":"2"}}`, want: `{"headers":{"x":"1","y":"2"}}`},
		"map, new entry":     {current: `{"headers":{"x":"1"}}`, in: `{"headers":{"y":"***"}}`, path: "gateway.headers.y"},
		"list, first removed": {
			current: peers, in: `{"peers":[{"name":"b","token":"***"}]}`, want: `{"peers":[{"name":"b","token":"2"}]}`,
		},
		"list, renamed": {
			current: peers, in: `{"peers":[{"name":"c","token":"***"}]}`, path: "gateway.peers[0].token",
		},
		"list, ambiguous": {
			current: `{"peers":[{"name":"a","token":"1"},{"name":"a","token":"2"}]}`,
			in:      `{"peers":[{"name":"a","token":"***"}]}`, path: "gateway.peers[0].token",
		},
		"list, unchanged": {
			current: `{"peers":[{"name":"a","token":"1"},{"name":"a","token":"2"}]}`,
			in:      `{"peers":[{"name":"a","token":"***"},{"name":"a","token":"***"}]}`,
			want:    `{"peers":[{"name":"a","token":"1"},{"name":"a","token":"2"}]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			m := testManifest(t, "svc", "1.0.0")
			svc := registry.Service{Name: "svc", Manifests: map[string]*backplanev1.Manifest{"1.0.0": m}}

			if tc.live != nil {
				svc.Instances = []registry.Instance{
					instance(t, m, "svc-a", map[string]any{"password": "secret-password", "gateway": tc.live}),
				}
			}

			got, violations, err := config.CheckOver(svc, map[string]string{"gateway": tc.in}, saved(t, tc.current))
			if err != nil {
				t.Fatal(err)
			}

			if tc.want == "" {
				if !has(violations, "", tc.path, required) {
					t.Fatalf("violations: %v, stored %s", violations, got["gateway"])
				}

				return
			}

			if len(withCode(violations, required)) > 0 || string(got["gateway"]) != tc.want {
				t.Fatalf("got %s %v, want %s", got["gateway"], violations, tc.want)
			}
		})
	}
}

func withCode(in []config.Violation, code string) []config.Violation {
	var out []config.Violation

	for _, v := range in {
		if v.Code == code {
			out = append(out, v)
		}
	}

	return out
}
