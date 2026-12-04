package build_test

import (
	"runtime/debug"
	"testing"

	"github.com/backplane-labs/backplane/pkg/backplane/build"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	built := &debug.BuildInfo{
		Path: "example.com/svc/cmd/hello",
		Main: debug.Module{Version: "v0.3.0"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "vcs-commit"},
			{Key: "vcs.time", Value: "2026-12-04T00:00:00Z"},
		},
	}
	env := map[string]string{build.EnvVersion: "1.2.0", build.EnvCommit: "env-commit"}

	cases := map[string]struct {
		stamped build.Info
		env     map[string]string
		bi      *debug.BuildInfo
		want    build.Info
	}{
		"stamp wins over the environment": {
			stamped: build.Info{Service: "s", Version: "9.9.9", Commit: "stamped", Date: "d"},
			env:     env, bi: built,
			want: build.Info{Service: "s", Version: "9.9.9", Commit: "stamped", Date: "d"},
		},
		"environment fills an unstamped build": {
			env: env, bi: built,
			want: build.Info{Service: "hello", Version: "1.2.0", Commit: "env-commit", Date: "2026-12-04T00:00:00Z"},
		},
		"environment without build info": {
			env:  env,
			want: build.Info{Version: "1.2.0", Commit: "env-commit"},
		},
		"build info is the last resort": {
			bi:   built,
			want: build.Info{Service: "hello", Version: "v0.3.0", Commit: "vcs-commit", Date: "2026-12-04T00:00:00Z"},
		},
		"devel version stays empty": {
			bi:   &debug.BuildInfo{Path: "x/cmd/a", Main: debug.Module{Version: "(devel)"}},
			want: build.Info{Service: "a"},
		},
		"nothing known": {},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := build.Resolve(tc.stamped, func(key string) string { return tc.env[key] }, tc.bi)
			if got != tc.want {
				t.Fatalf("resolve = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func BenchmarkGet(b *testing.B) {
	for b.Loop() {
		_ = build.Get()
	}
}
