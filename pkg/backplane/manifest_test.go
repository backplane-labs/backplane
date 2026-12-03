package backplane_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/xlog"

	backplanev1 "github.com/backplane-labs/backplane/backplanepb/v1"
	"github.com/backplane-labs/backplane/pkg/backplane"
	"github.com/backplane-labs/backplane/pkg/backplane/build"
)

func TestManifestMode(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		args    []string
		want    bool
		wantErr bool
	}{
		{"no arguments", []string{"svc"}, false, false},
		{"another command", []string{"svc", "probe"}, false, false},
		{"manifest", []string{"svc", "manifest"}, true, false},
		{"manifest with more", []string{"svc", "manifest", "x"}, true, true},
		{"empty", nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := backplane.ManifestMode(tc.args)
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("ManifestMode(%v) = %v, %v", tc.args, got, err)
			}
		})
	}
}

// "<binary> manifest" prints the declared manifest on stdout, reaches no
// Consul (an unreachable address is configured) and starts nothing.
func TestManifestCommand(t *testing.T) {
	t.Setenv("BACKPLANE_CONSUL_ADDR", "127.0.0.1:1")

	var stdout bytes.Buffer

	svc, err := backplane.Open(t.Context(), func(root backplane.Root[testConfig]) (*testState, error) {
		if !root.Describing() {
			t.Error("the manifest command is not describing")
		}

		return &testState{}, nil
	}, baseOptions("svc-manifest", backplane.Process([]string{"svc", backplane.ManifestCommand}, &stdout))...)
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	var m backplanev1.Manifest
	if err := protojson.Unmarshal(stdout.Bytes(), &m); err != nil {
		t.Fatalf("stdout is not a manifest: %v\n%s", err, stdout.String())
	}

	if m.GetService() != "svc-manifest" || m.GetConfig() == nil {
		t.Fatalf("manifest = %v", &m)
	}
}

func TestUnversionedBuildKeepsCommitSeparate(t *testing.T) {
	t.Setenv("BACKPLANE_CONSUL_ADDR", "")
	t.Setenv("BACKPLANE_MESH_PLATFORM", "plain")

	previousCommit, previousVersion := build.Commit, build.Version
	t.Cleanup(func() { build.Commit, build.Version = previousCommit, previousVersion })

	keys := make(map[string]string)

	for _, tc := range []struct {
		name, commit, version string
	}{
		{"first preview", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ""},
		{"same preview", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ""},
		{"another preview", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ""},
		{"candidate", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "2026.12.3-rc.1"},
		{"explicit zero", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "0.0.0"},
	} {
		build.Commit, build.Version = tc.commit, tc.version

		var logs, stdout bytes.Buffer

		svc, err := backplane.Open(t.Context(), func(root backplane.Root[testConfig]) (*testState, error) {
			root.Log().Info("build identity")
			return &testState{}, nil
		}, baseOptions("version-test", backplane.Process([]string{"test", backplane.ManifestCommand}, &stdout),
			backplane.Logger(xlog.NewJSON(xlog.WithWriter(&logs))))...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if got := svc.Identity().Version; got != tc.version {
			t.Errorf("%s: identity version = %q, want %q", tc.name, got, tc.version)
		}

		if err := svc.Run(t.Context()); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if !strings.Contains(logs.String(), `"commit":"`+tc.commit+`"`) {
			t.Errorf("%s: log lacks the commit", tc.name)
		}

		if tc.version == "" && strings.Contains(logs.String(), `"version":`) {
			t.Errorf("%s: log contains an invented version", tc.name)
		}

		var m backplanev1.Manifest
		if err := protojson.Unmarshal(stdout.Bytes(), &m); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		key := m.GetVersion()
		if tc.version != "" {
			if key != tc.version || !strings.Contains(logs.String(), `"version":"`+tc.version+`"`) {
				t.Errorf("%s: explicit version %q not preserved: manifest %q", tc.name, tc.version, key)
			}

			continue
		}

		if !strings.HasPrefix(key, "0.0.0+dev.") {
			t.Errorf("%s: preview manifest key = %q", tc.name, key)
		}

		keys[tc.name] = key
	}

	if keys["first preview"] != keys["same preview"] || keys["first preview"] == keys["another preview"] {
		t.Errorf("preview manifest keys must be stable and include the commit: %v", keys)
	}
}

// A normal open is not describing.
func TestNotDescribing(t *testing.T) {
	t.Parallel()

	svc, err := backplane.Open(t.Context(), func(root backplane.Root[testConfig]) (*testState, error) {
		if root.Describing() {
			t.Error("a run is describing")
		}

		return &testState{}, nil
	}, baseOptions("svc-run", backplane.Process([]string{"svc"}, nil))...)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = svc.Close() })
}
