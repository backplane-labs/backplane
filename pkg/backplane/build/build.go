// Package build carries what identifies the running build. Set with -ldflags:
//
//	-X github.com/backplane-labs/backplane/pkg/backplane/build.Service=hello
//	-X github.com/backplane-labs/backplane/pkg/backplane/build.Version=1.2.0
//	-X github.com/backplane-labs/backplane/pkg/backplane/build.Commit=$(git rev-parse HEAD)
//	-X github.com/backplane-labs/backplane/pkg/backplane/build.Date=$(date -u +%FT%TZ)
//
// Version and Commit may instead come from BACKPLANE_BUILD_VERSION and
// BACKPLANE_BUILD_COMMIT in the process environment, so an image sets them in
// its last layer and the binary stays byte-identical across commits that do
// not change its code: the build cache holds and unchanged images are kept.
// A linker stamp wins over the environment.
//
// Everything else falls back to debug.ReadBuildInfo: Service to the last
// element of the main package path (".../cmd/hello" -> "hello"), so `go run`
// works; stamp it for anything deployed.
package build

import (
	"errors"
	"os"
	"path"
	"runtime/debug"
)

// ErrUnnamed: no name was stamped, given, or derivable from build info.
var ErrUnnamed = errors.New("service name unknown: stamp build.Service with -ldflags -X")

// Environment variables that carry Version and Commit when they are not stamped.
const (
	EnvVersion = "BACKPLANE_BUILD_VERSION"
	EnvCommit  = "BACKPLANE_BUILD_COMMIT"
)

// Set by the linker.
//
//nolint:gochecknoglobals // -ldflags -X can only set package variables
var (
	Service string
	Version string
	Commit  string
	Date    string
)

// Info is the resolved build information.
type Info struct {
	Service string
	Version string
	Commit  string
	Date    string
}

// Get returns the stamped values, then the environment's, filling the rest
// from the Go build info. A commit identifies the build but does not
// substitute for a missing version.
func Get() Info {
	bi, _ := debug.ReadBuildInfo()

	return resolve(Info{Service: Service, Version: Version, Commit: Commit, Date: Date}, os.Getenv, bi)
}

func resolve(info Info, env func(string) string, bi *debug.BuildInfo) Info {
	if info.Version == "" {
		info.Version = env(EnvVersion)
	}

	if info.Commit == "" {
		info.Commit = env(EnvCommit)
	}

	if bi == nil {
		return info
	}

	if info.Service == "" && bi.Path != "" {
		info.Service = path.Base(bi.Path)
	}

	if info.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		info.Version = bi.Main.Version
	}

	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			if info.Commit == "" {
				info.Commit = s.Value
			}
		case "vcs.time":
			if info.Date == "" {
				info.Date = s.Value
			}
		}
	}

	return info
}
