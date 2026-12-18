package cfg

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
)

// Builder describes how a config of type T is put together: its defaults and its
// layers, lowest first. Every method returns a new Builder and leaves its receiver
// unchanged, so a stored Builder can be branched.
type Builder[T any] struct {
	defaults *T
	defs     []Def
	convs    converters
	specs    []spec
	cache    *schemaCache
}

type spec struct {
	name  string
	layer Layer
	opts  options
}

type schemaCache struct {
	once   sync.Once
	schema *Schema
	err    error
}

// New returns a Builder for T, which must be a struct, with no layers yet.
func New[T any]() Builder[T] {
	return Builder[T]{nil, nil, nil, nil, new(schemaCache)}
}

// Defaults sets the bottom layer: every non-zero field of def. They are also the
// defaults the schema reports, so help text shows them.
func (b Builder[T]) Defaults(def T) Builder[T] {
	b.defaults = &def
	b.cache = new(schemaCache)
	return b
}

// Define adds field definitions made with [Field]. They win over the tags, and a
// later one over an earlier one. A definition made on a handle of a nested type
// applies wherever that type occurs, so a shared base config can export its
// definitions for every program that embeds it. Each is copied, so changing a
// FieldDef afterwards does not change the Builder.
func (b Builder[T]) Define(defs ...Def) Builder[T] {
	b.defs = slices.Clip(b.defs)
	for _, d := range defs {
		b.defs = append(b.defs, d.base().snapshot())
	}
	b.cache = new(schemaCache)
	return b
}

// Layer adds a layer over the ones before it. The name identifies it in
// [Result.Origin], errors and writes; it must be unique and not [DefaultsLayer].
// See [Writable].
//
//	b.Layer("user", cfgfile.New(path, cfgyaml.Parser), cfg.Writable())
func (b Builder[T]) Layer(name string, l Layer, opts ...Option) Builder[T] {
	b.specs = append(slices.Clip(b.specs), spec{name, l, newOptions(opts)})
	return b
}

// Schema resolves the fields of T without reading any layer, so flags can be defined
// before the command line is parsed. The result is computed once per Builder.
func (b Builder[T]) Schema() (*Schema, error) {
	if b.cache == nil {
		return b.buildSchema()
	}
	b.cache.once.Do(func() { b.cache.schema, b.cache.err = b.buildSchema() })
	return b.cache.schema, b.cache.err
}

func (b Builder[T]) buildSchema() (*Schema, error) {
	var def reflect.Value
	if b.defaults != nil {
		def = reflect.ValueOf(b.defaults).Elem()
	}
	return buildSchema(reflect.TypeFor[T](), def, b.defs, b.convs)
}

// DefaultsLayer is the name of the layer holding the defaults.
const DefaultsLayer = "defaults"

// Load reads every layer and merges them, each over the ones before it, then runs
// the checks. Every problem goes into the joined error and the result is still
// returned, with everything else applied:
//   - a layer that fails to load, a value no write could store, or one that does
//     not fit its field, as a [LayerError], keeping the lower layer's value
//   - a required field no layer set, wrapping [ErrRequired]
//   - what the config's [Validator] returns
//
// Only a bad schema or layer setup returns a nil result, before any layer is read:
// an empty or repeated name, or a [Writable] layer that is no [Saver].
func (b Builder[T]) Load(ctx context.Context) (*Result[T], error) {
	s, err := b.setup()
	if err != nil {
		return nil, err
	}
	defaults := map[string]any{}
	for _, k := range s.keys {
		if k.Default != nil {
			defaults[k.Path] = k.Default
		}
	}
	r := &Result[T]{schema: s}
	r.layers = append(r.layers, &layer{DefaultsLayer, nil, options{}, defaults, nil, newChanges()})
	var errs []error
	for _, sp := range b.specs {
		d, bad, err := readLayer(ctx, s, sp.name, sp.layer)
		if err != nil {
			errs = append(errs, &LayerError{sp.name, "", err})
		}
		errs = append(errs, bad...)
		r.layers = append(r.layers, &layer{sp.name, sp.layer, sp.opts, d.values, d.unknown, newChanges()})
	}
	errs = append(errs, r.merge()...)
	errs = append(errs, r.check()...)
	return r, errors.Join(errs...)
}

// setup returns the schema, or why the builder cannot load.
func (b Builder[T]) setup() (*Schema, error) {
	s, err := b.Schema()
	if err != nil {
		return nil, err
	}
	return s, checkSpecs(b.specs)
}

// checkSpecs reports a layer setup Load refuses.
func checkSpecs(specs []spec) error {
	seen := map[string]bool{}
	for _, sp := range specs {
		switch {
		case sp.name == "":
			return errors.New("cfg: a layer without a name")
		case sp.name == DefaultsLayer:
			return fmt.Errorf("cfg: layer name %q is reserved", sp.name)
		case seen[sp.name]:
			return fmt.Errorf("cfg: two layers named %q", sp.name)
		case isNil(sp.layer):
			return fmt.Errorf("cfg: layer %q is nil", sp.name)
		}
		seen[sp.name] = true
		if _, ok := sp.layer.(Saver); sp.opts.writable && !ok {
			return fmt.Errorf("cfg: layer %q is writable but cannot save", sp.name)
		}
	}
	return nil
}

// isNil reports whether l is nil or holds a nil pointer.
func isNil(l Layer) bool {
	if l == nil {
		return true
	}
	v := reflect.ValueOf(l)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
