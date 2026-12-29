// Package configrt is what the SDK core needs from a live configuration and
// authors do not: the effective values for instance state, schema walks for
// the manifest and provenance. Backend clients belong to optional drivers.
package configrt

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	sp "github.com/gopherex/schemapb/go/schemapb"
	"github.com/gopherex/xlog"

	backplanev1 "github.com/backplane-labs/backplane/backplanepb/v1"
)

// RevisionKey, under config/<service>/, holds the console's revision of the
// values next to it; written in one transaction with them.
const RevisionKey = "_revision"

// LiveAnnotation marks a Live field in the configuration schema: the console
// may change it and Consul KV overrides apply only to such fields.
const LiveAnnotation = "backplane.live"

// BoundAnnotation lists the sibling fields a secret is bound to: the server
// refuses to change one of them unless the secret is entered again.
const BoundAnnotation = "backplane.bound"

// Source names carry their kind as a prefix; provenance maps back from it.
const (
	SourceFile   = "file:"
	SourceEnv    = "env:"
	SourceConsul = "consul:"
	// SourceDefaults: the service's own defaults, reported as defaults.
	SourceDefaults = "defaults:"
)

// State is the SDK's view of a live configuration.
type State interface {
	// Schema of the configuration; Live fields carry LiveAnnotation.
	Schema() *sp.Schema
	// LivePaths are dot-separated paths of Live fields.
	LivePaths() []string
	Effective() Effective
	// OnChange calls fn whenever Effective or Degraded may have changed.
	OnChange(fn func())
	Degraded() error
	// SetLog routes the configuration's own logging (rejected updates,
	// Consul layer transitions) to the service logger; until then it goes
	// to log/slog.
	SetLog(log *xlog.Logger)
	Close() error
}

// Effective is what the instance runs with: masked values, the layer each
// path came from, the console revision they came from, and the last
// rejected update.
type Effective struct {
	Values  []byte
	Sources map[string]backplanev1.ConfigSource
	// Revision of config/<service>/_revision read together with the applied
	// values; 0 when absent.
	Revision uint64
	// Err: why the last update was not applied; nil once a later one is.
	Err error
	// RejectedRevision of the update Err refers to; 0 when none.
	RejectedRevision uint64
}

// SourceOf maps a source name to its kind.
func SourceOf(name string) backplanev1.ConfigSource {
	switch {
	case strings.HasPrefix(name, SourceConsul):
		return backplanev1.ConfigSource_CONFIG_SOURCE_KV
	case strings.HasPrefix(name, SourceEnv):
		return backplanev1.ConfigSource_CONFIG_SOURCE_ENV
	case strings.HasPrefix(name, SourceFile):
		return backplanev1.ConfigSource_CONFIG_SOURCE_FILE
	}

	return backplanev1.ConfigSource_CONFIG_SOURCE_DEFAULT
}

// LivePaths lists the paths of Live fields in schema.
func LivePaths(schema *sp.Schema) [][]string {
	var paths [][]string

	walk(schema, nil, func(f *sp.Schema_Field, path []string) bool {
		if isLive(f) {
			paths = append(paths, path)

			return false
		}

		return true
	})

	return paths
}

// WithoutLiveRequired copies schema with every Live field optional: the
// layers below Consul need not supply what only Consul may.
func WithoutLiveRequired(schema *sp.Schema) *sp.Schema {
	out, _ := proto.Clone(schema).(*sp.Schema)

	walk(out, nil, func(f *sp.Schema_Field, _ []string) bool {
		if isLive(f) {
			f.Required = false

			return false
		}

		return true
	})

	return out
}

// WithoutSecretRequired is schema with every secret field optional: a
// configuration loaded only to describe the service (its manifest) needs
// no credential.
func WithoutSecretRequired(schema *sp.Schema) *sp.Schema {
	out, _ := proto.Clone(schema).(*sp.Schema)

	walk(out, nil, func(f *sp.Schema_Field, _ []string) bool {
		if f.GetSecret() {
			f.Required = false
		}

		return true
	})

	return out
}

// Errors of the `bound` tag.
var (
	errBoundPlain   = errors.New("bound: only a secret field is bound to others")
	errBoundUnknown = errors.New("bound: no such field next to the secret")
)

// BoundTag reads the `bound` tag of a secret field: the names of the fields
// next to it that say where the secret goes, comma-separated.
func BoundTag(sf reflect.StructField, f *sp.Schema_Field) error {
	raw, ok := sf.Tag.Lookup("bound")
	if !ok {
		return nil
	}

	var names []*sp.Value
	for name := range strings.SplitSeq(raw, ",") {
		names = append(names, sp.StrV(strings.TrimSpace(name)))
	}

	if f.Annotations == nil {
		f.Annotations = map[string]*sp.Value{}
	}

	f.Annotations[BoundAnnotation] = sp.ListV(names...)

	return nil
}

// CheckBound rejects bindings that would protect nothing: of a field that is
// not secret, or to a field that does not exist.
func CheckBound(schema *sp.Schema) error {
	for _, f := range schema.GetFields() {
		for _, name := range f.GetAnnotations()[BoundAnnotation].GetListValue().GetItems() {
			if !f.GetSecret() {
				return fmt.Errorf("%s: %w", f.GetName(), errBoundPlain)
			}

			target := name.GetStringValue()
			if target == f.GetName() || !slices.ContainsFunc(schema.GetFields(), func(o *sp.Schema_Field) bool {
				return o.GetName() == target
			}) {
				return fmt.Errorf("%s: %w: %q", f.GetName(), errBoundUnknown, target)
			}
		}

		for _, nested := range nestedSchemas(f) {
			if err := CheckBound(nested); err != nil {
				return fmt.Errorf("%s: %w", f.GetName(), err)
			}
		}
	}

	return nil
}

func nestedSchemas(f *sp.Schema_Field) []*sp.Schema {
	out := []*sp.Schema{f.GetObject().GetSchema(), f.GetMap().GetValueSchema()}

	if v := f.GetMap().GetValueField(); v != nil {
		out = append(out, nestedSchemas(v)...)
	}

	for _, item := range f.GetList().GetItems() {
		out = append(out, nestedSchemas(item)...)
	}

	return out
}

func isLive(f *sp.Schema_Field) bool { return f.GetAnnotations()[LiveAnnotation].GetBoolValue() }

// walk visits fields depth-first; visit returns whether to descend.
func walk(s *sp.Schema, prefix []string, visit func(f *sp.Schema_Field, path []string) bool) {
	for _, f := range s.GetFields() {
		path := append(append([]string{}, prefix...), f.GetName())
		if visit(f, path) {
			if obj := f.GetObject(); obj != nil {
				walk(obj.GetSchema(), path, visit)
			}
		}
	}
}
