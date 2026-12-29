package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	sp "github.com/gopherex/schemapb/go/schemapb"

	backplanev1 "github.com/backplane-labs/backplane/backplanepb/v1"
	"github.com/backplane-labs/backplane/internal/registry"
)

// Mask is what a secret reads as outside the server; at a secret of an
// override it means "keep the value in force".
const Mask = "***"

// BoundAnnotation lists the sibling fields a secret is bound to, as the SDK
// writes the `bound` tag: when one changes, the secret must be entered again.
const BoundAnnotation = "backplane.bound"

// conceal is a revision's values as they may leave the server: JSON texts
// with every secret masked. What the schema does not describe is masked too:
// a service without a manifest, a field a later version dropped.
func conceal(section *backplanev1.ConfigSection, values map[string]json.RawMessage) map[string]string {
	out := make(map[string]string, len(values))
	s := secrets{root: section.GetSchema()}

	for path, raw := range values {
		var shown any = Mask
		if v, err := decodeJSON(raw); err == nil {
			shown = s.mask(fieldAt(s.root, strings.Split(path, ".")), v)
		}

		text, err := json.Marshal(shown)
		if err != nil {
			text = []byte(`"` + Mask + `"`)
		}

		out[path] = string(text)
	}

	return out
}

// secrets walks values by their schema.
type secrets struct{ root *sp.Schema }

// mask copies v with every secret under f masked; f nil: undescribed.
func (s secrets) mask(f *sp.Schema_Field, v any) any {
	if v == nil {
		return nil
	}

	if f == nil || f.GetSecret() {
		return Mask
	}

	switch x := v.(type) {
	case map[string]any:
		member, ok := s.members(f, x)
		if !ok {
			return Mask
		}

		out := make(map[string]any, len(x))
		for name, item := range x {
			out[name] = s.mask(member(name), item)
		}

		return out
	case []any:
		if f.GetList() == nil && f.GetJson() == nil {
			return Mask
		}

		out := make([]any, len(x))
		for i, item := range x {
			out[i] = s.mask(itemField(f, i), item)
		}

		return out
	default:
		return v
	}
}

// members gives the field of every key of the object v of kind f; ok is
// false when f does not hold objects.
func (s secrets) members(f *sp.Schema_Field, v map[string]any) (func(name string) *sp.Schema_Field, bool) {
	open := &sp.Schema_Field{}

	switch {
	case f.GetJson() != nil || f.GetKind() == nil:
		return func(string) *sp.Schema_Field { return open }, true
	case f.GetMap() != nil:
		field := f.GetMap().GetValueField()
		if schema := f.GetMap().GetValueSchema(); field == nil && schema != nil {
			field = objectField(schema)
		}

		if field == nil {
			field = open
		}

		return func(string) *sp.Schema_Field { return field }, true
	}

	schema := s.object(f, v)
	if schema == nil {
		return nil, false
	}

	return func(name string) *sp.Schema_Field {
		if name == f.GetOneOf().GetDiscriminator() && name != "" {
			return open
		}

		return fieldAt(schema, []string{name})
	}, true
}

// object is the schema of the object v of kind f: inline, by reference or
// the variant v selects; nil when there is none.
func (s secrets) object(f *sp.Schema_Field, v map[string]any) *sp.Schema {
	if union := f.GetOneOf(); union != nil {
		variant, _ := v[union.GetDiscriminator()].(string)

		return union.GetVariants()[variant]
	}

	return subSchema(s.root, f)
}

func objectField(schema *sp.Schema) *sp.Schema_Field {
	return &sp.Schema_Field{Kind: &sp.Schema_Field_Object_{Object: &sp.Schema_Field_Object{Schema: schema}}}
}

// itemField is the field of item i of a list; undescribed JSON is open.
func itemField(f *sp.Schema_Field, i int) *sp.Schema_Field {
	if f.GetList() == nil {
		return &sp.Schema_Field{}
	}

	items := f.GetList().GetItems()

	switch {
	case len(items) == 1:
		return items[0]
	case i < len(items):
		return items[i]
	default:
		return nil
	}
}

// slot is a value that may be absent.
type slot struct {
	value any
	ok    bool
}

func (s slot) child(name string) slot {
	m, _ := s.value.(map[string]any)
	v, ok := m[name]

	return slot{value: v, ok: ok}
}

// site is what is in force where an override is laid: the current
// revision's value, and what every live instance runs with (secrets masked).
type site struct {
	saved slot
	live  []slot
	// whole: inside a list, replaced as a whole. Nothing below is inherited.
	whole bool
}

func (s site) child(name string) site {
	out := site{saved: s.saved.child(name), whole: s.whole}
	for _, l := range s.live {
		out.live = append(out.live, l.child(name))
	}

	return out
}

// everywhere reports whether every live instance satisfies ok; false with
// no instance to ask.
func (s site) everywhere(ok func(slot) bool) bool {
	return len(s.live) > 0 && !slices.ContainsFunc(s.live, func(l slot) bool { return !ok(l) })
}

// restorer puts kept secrets back into an override and refuses those that
// must be entered.
type restorer struct {
	secrets

	violations []Violation
}

// restore replaces the masks of an override (Live path -> JSON text) by the
// values in force, given the current revision's values. Paths and texts
// parse rejects pass through untouched.
func restore(
	svc registry.Service, in map[string]string, current map[string]json.RawMessage,
) (map[string]string, []Violation) {
	section := svc.Latest().GetConfig()
	if section.GetSchema() == nil {
		return restoreWhole(in, current)
	}

	submitted := make(map[string]json.RawMessage, len(in))
	for path, text := range in {
		submitted[path] = json.RawMessage(text)
	}

	tree, planted := nest(section.GetLive(), submitted)
	saved, _ := nest(section.GetLive(), current)

	place := site{saved: slot{value: saved, ok: true}}

	for _, instance := range svc.Instances {
		if v, err := decodeJSON(instance.State.GetConfig()); err == nil {
			place.live = append(place.live, slot{value: v, ok: true})
		}
	}

	r := restorer{secrets: secrets{root: section.GetSchema()}}
	out := slot{value: r.object(objectField(section.GetSchema()), tree, place, "")}

	texts := maps.Clone(in)

	for _, path := range planted {
		v := out
		for _, name := range strings.Split(path, ".") {
			v = v.child(name)
		}

		if raw, err := json.Marshal(v.value); v.ok && err == nil {
			texts[path] = string(raw)
		} else {
			delete(texts, path)
		}
	}

	return texts, r.violations
}

// restoreWhole restores without a schema: conceal masks whole values then.
func restoreWhole(in map[string]string, current map[string]json.RawMessage) (map[string]string, []Violation) {
	out := maps.Clone(in)

	var violations []Violation

	for _, path := range slices.Sorted(maps.Keys(in)) {
		if v, err := decodeJSON([]byte(in[path])); err != nil || v != Mask {
			continue
		}

		if raw, ok := current[path]; ok {
			out[path] = string(raw)
		} else {
			violations = append(violations, nothingToKeep(path))
		}
	}

	return out, violations
}

// nest is the values as one object, and the paths it holds: Live ones with
// a value.
func nest(live []string, values map[string]json.RawMessage) (map[string]any, []string) {
	tree := map[string]any{}

	var paths []string

	for path, raw := range values {
		if v, err := decodeJSON(raw); err == nil && v != nil && slices.Contains(live, path) {
			plant(tree, strings.Split(path, "."), v)
			paths = append(paths, path)
		}
	}

	return tree, paths
}

func plant(tree map[string]any, path []string, v any) {
	for _, name := range path[:len(path)-1] {
		next, ok := tree[name].(map[string]any)
		if !ok {
			next = map[string]any{}
			tree[name] = next
		}

		tree = next
	}

	tree[path[len(path)-1]] = v
}

func nothingToKeep(path string) Violation {
	return Violation{Path: path, Code: CodeSecretRequired, Message: "enter the secret: there is no saved value to keep"}
}

// value is v with its masks replaced; ok is false when the value in force
// comes from the instances' own layers and v is to be left out.
func (r *restorer) value(f *sp.Schema_Field, v any, place site, path string) (any, bool) {
	if v == Mask && (f == nil || f.GetSecret()) {
		switch {
		case place.saved.ok:
			return place.saved.value, true
		case !place.whole && place.everywhere(func(l slot) bool { return l.ok }):
			return nil, false
		}

		r.violations = append(r.violations, nothingToKeep(path))

		return v, true
	}

	if f == nil || f.GetSecret() {
		return v, true
	}

	switch x := v.(type) {
	case map[string]any:
		return r.object(f, x, place, path), true
	case []any:
		return r.list(f, x, place, path), true
	default:
		return v, true
	}
}

func (r *restorer) object(f *sp.Schema_Field, v map[string]any, place site, path string) map[string]any {
	member, ok := r.members(f, v)
	if !ok {
		return v
	}

	if union := f.GetOneOf(); union != nil {
		place = place.sameVariant(union.GetDiscriminator(), v)
	}

	out := make(map[string]any, len(v))

	for _, name := range slices.Sorted(maps.Keys(v)) {
		if item, keep := r.value(member(name), v[name], place.child(name), joinPath(path, name)); keep {
			out[name] = item
		}
	}

	for _, secret := range r.secrets.object(f, v).GetFields() {
		r.bound(secret, v, out, place, path)
	}

	return out
}

// sameVariant drops what is in force under another variant of a union.
func (s site) sameVariant(discriminator string, v map[string]any) site {
	same := func(in slot) bool { return reflect.DeepEqual(in.child(discriminator).value, v[discriminator]) }

	if !same(s.saved) {
		s.saved = slot{}
	}

	if !s.everywhere(same) {
		s.live = nil
	}

	return s
}

// bound refuses a secret that is not entered again while a field it is
// bound to changes: it would go where nobody sent it. in is the object as
// submitted, out with its masks replaced.
func (r *restorer) bound(secret *sp.Schema_Field, in, out map[string]any, place site, path string) {
	targets := secret.GetAnnotations()[BoundAnnotation].GetListValue().GetItems()
	name := secret.GetName()

	if v, entered := in[name]; len(targets) == 0 || (entered && v != Mask) {
		return
	}

	held := place.child(name)
	_, kept := out[name]

	switch {
	case kept && (!held.saved.ok || held.saved.value == ""):
		return // refused already, or no secret
	case !kept && !held.saved.ok && (place.whole || held.everywhere(func(l slot) bool { return !l.ok })):
		return // there is no secret
	}

	for _, target := range targets {
		field := target.GetStringValue()
		if place.child(field).holds(slot{value: out[field], ok: has(out, field)}, kept, held.saved.ok) {
			continue
		}

		r.violations = append(r.violations, Violation{
			Path: joinPath(path, name), Code: CodeSecretRequired,
			Message: field + " changes: enter the secret again, or clear it",
		})

		return
	}
}

// holds reports whether next leaves the bound field as the secret knows it.
// kept: the secret is the saved one, otherwise it comes from the instances'
// own layers; saved: the current revision has the secret.
func (s site) holds(next slot, kept, saved bool) bool {
	switch {
	case !next.ok:
		// The field falls back to the instances' own layers.
		return !kept || !s.saved.ok
	case !kept && saved:
		// The saved secret is dropped: the layers' one was never sent here.
		return false
	case s.saved.ok:
		return reflect.DeepEqual(s.saved.value, next.value)
	default:
		return s.everywhere(func(l slot) bool { return l.ok && reflect.DeepEqual(l.value, next.value) })
	}
}

func has(m map[string]any, key string) bool {
	_, ok := m[key]

	return ok
}

// list restores the items of a list. Items have no identity but their
// content: a mask is kept in a list sent back as it was, or in an item
// that is the only one to read so.
func (r *restorer) list(f *sp.Schema_Field, v []any, place site, path string) []any {
	saved, _ := place.saved.value.([]any)

	shown := make([]any, len(saved))
	for i, item := range saved {
		shown[i] = r.mask(itemField(f, i), item)
	}

	if len(saved) > 0 && reflect.DeepEqual(shown, v) {
		return saved
	}

	out := make([]any, len(v))

	for i, item := range v {
		in := site{whole: true}

		if n := indexes(shown, item); len(n) == 1 {
			in.saved = slot{value: saved[n[0]], ok: true}
		}

		out[i], _ = r.value(itemField(f, i), item, in, fmt.Sprintf("%s[%d]", path, i))
	}

	return out
}

func indexes(items []any, v any) []int {
	var out []int

	for i, item := range items {
		if reflect.DeepEqual(item, v) {
			out = append(out, i)
		}
	}

	return out
}

func joinPath(path, name string) string {
	if path == "" {
		return name
	}

	return path + "." + name
}
