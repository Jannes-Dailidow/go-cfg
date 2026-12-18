package cfg

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Fields returns a handle for the struct type S: an S whose field addresses name its
// fields, for [Field] and [Result.Set]. Nested struct pointers are allocated, so
// their fields have addresses too. Keep it in a package variable:
//
//	var C = cfg.Fields[Config]()
//
// It panics if S is not a struct.
func Fields[S any]() *S {
	p := new(S)
	v := reflect.ValueOf(p).Elem()
	if v.Kind() != reflect.Struct {
		panic(fmt.Sprintf("cfg: Fields of %v, which is not a struct", v.Type()))
	}
	handles.mu.Lock()
	defer handles.mu.Unlock()
	handles.keep = append(handles.keep, p)
	register(v, v.Type(), nil, []reflect.Type{v.Type()})
	return p
}

// handles maps the address and type of every field of every handle to the field.
// It keeps the handles alive, so their addresses are never reused.
var handles = struct {
	mu     sync.RWMutex
	fields map[handleKey]handleField
	keep   []any
}{fields: map[handleKey]handleField{}}

type handleKey struct {
	addr uintptr
	typ  reflect.Type
}

type handleField struct {
	owner reflect.Type
	index []int
}

// register records the fields of v. A struct inside itself is left out, which the
// schema reports.
func register(v reflect.Value, owner reflect.Type, index []int, path []reflect.Type) {
	for i := range v.NumField() {
		if !v.Type().Field(i).IsExported() {
			continue
		}
		fv := v.Field(i)
		idx := append(slices.Clone(index), i)
		handles.fields[handleKey{fv.Addr().Pointer(), fv.Type()}] = handleField{owner, idx}
		if !converters(nil).isGroup(fv.Type()) {
			continue
		}
		st := fv.Type()
		if st.Kind() == reflect.Pointer {
			st = st.Elem()
		}
		if slices.Contains(path, st) {
			continue
		}
		if fv.Kind() == reflect.Pointer {
			fv.Set(reflect.New(st))
			fv = fv.Elem()
		}
		register(fv, owner, idx, append(slices.Clip(path), st))
	}
}

// resolve finds the handle field at the address and type of a pointer.
func resolve(addr uintptr, typ reflect.Type) (handleField, bool) {
	handles.mu.RLock()
	defer handles.mu.RUnlock()
	hf, ok := handles.fields[handleKey{addr, typ}]
	return hf, ok
}

// Def is a field definition made with [Field].
type Def interface {
	base() *def
}

// def holds what a FieldDef sets; nil and false mean "leave as is".
type def struct {
	addr  uintptr
	typ   reflect.Type
	name  *string
	usage *string
	// secret, required and skip only ever turn on.
	secret, required, skip bool
	// choices are the values OneOf was given, as V; nil for none.
	choices []reflect.Value
	checks  []func(reflect.Value) error
	attrs   []Attr
	// leafOnly is set when an option was used that a struct field cannot take.
	leafOnly bool
}

// FieldDef defines one field, picked by a pointer into a handle from [Fields]. Its
// methods set an option and return the same FieldDef for chaining. What it sets wins
// over the field's tag.
type FieldDef[V any] struct {
	d def
}

// [FieldDef] implements [Def]
var _ Def = (*FieldDef[any])(nil)

// Field starts the definition of the field p points to, which must lie in a handle
// from [Fields].
//
//	cfg.Field(&C.DB.DSN).Secret().With(cfgenv.Name("DB_DSN"))
func Field[V any](p *V) *FieldDef[V] {
	f := &FieldDef[V]{}
	f.d.addr = reflect.ValueOf(p).Pointer()
	f.d.typ = reflect.TypeFor[V]()
	return f
}

func (f *FieldDef[V]) base() *def {
	return &f.d
}

// [def] implements [Def]
var _ Def = (*def)(nil)

func (d *def) base() *def {
	return d
}

// snapshot copies d, so later changes to the FieldDef it came from do not show.
func (d *def) snapshot() Def {
	c := *d
	c.choices = slices.Clone(d.choices)
	c.checks = slices.Clone(d.checks)
	c.attrs = slices.Clone(d.attrs)
	return &c
}

// Name sets the key of the field, the last part of its path. It works on struct
// fields too.
func (f *FieldDef[V]) Name(name string) *FieldDef[V] {
	f.d.name = &name
	return f
}

// Usage sets the help text.
func (f *FieldDef[V]) Usage(text string) *FieldDef[V] {
	f.d.usage, f.d.leafOnly = &text, true
	return f
}

// Secret redacts the value wherever it is shown.
func (f *FieldDef[V]) Secret() *FieldDef[V] {
	f.d.secret, f.d.leafOnly = true, true
	return f
}

// Required makes it an error when no layer sets the field.
func (f *FieldDef[V]) Required() *FieldDef[V] {
	f.d.required, f.d.leafOnly = true, true
	return f
}

// OneOf limits the field to the given values. A layer value outside them is
// reported and skipped. A later call, or a later definition, replaces the values.
func (f *FieldDef[V]) OneOf(values ...V) *FieldDef[V] {
	f.d.leafOnly = true
	f.d.choices = make([]reflect.Value, 0, len(values))
	for _, v := range values {
		f.d.choices = append(f.d.choices, reflect.ValueOf(&v).Elem())
	}
	return f
}

// Check adds a test every layer value must pass. A value that fails it is reported
// and skipped.
func (f *FieldDef[V]) Check(fn func(V) error) *FieldDef[V] {
	f.d.leafOnly = true
	f.d.checks = append(f.d.checks, func(rv reflect.Value) error { return fn(rv.Interface().(V)) })
	return f
}

// With attaches attributes an adapter reads with [Key.Attr], like an env name:
//
//	cfg.Field(&C.DB.DSN).With(cfgenv.Name("DB_DSN"))
func (f *FieldDef[V]) With(attrs ...Attr) *FieldDef[V] {
	f.d.attrs, f.d.leafOnly = append(f.d.attrs, attrs...), true
	return f
}

// Attr is data an adapter keeps on a field. Key is a value of a type the adapter
// owns, so adapters cannot clash; the adapter also exports the constructor.
type Attr struct {
	Key, Value any
}

// Skip leaves the field out of the config, like cfg:"-". It works on struct fields
// too.
func (f *FieldDef[V]) Skip() *FieldDef[V] {
	f.d.skip = true
	return f
}

// apply writes the leaf options of d over f.
func (d *def) apply(f *Key) error {
	if d.usage != nil {
		f.Usage = *d.usage
	}
	f.Secret = f.Secret || d.secret
	f.Required = f.Required || d.required
	if d.choices != nil {
		values := d.choices
		choices := make([]any, len(values))
		for i, v := range values {
			c, err := f.conv.toPlain(v)
			if err != nil {
				return fmt.Errorf("choice: %w", err)
			}
			choices[i] = c
		}
		f.Choices = choices
		f.oneOf = func(rv reflect.Value) error {
			for _, v := range values {
				if reflect.DeepEqual(rv.Interface(), v.Interface()) {
					return nil
				}
			}
			return fmt.Errorf("%v is not one of %s", rv.Interface(), display(choices))
		}
	}
	f.checks = append(f.checks, d.checks...)
	if len(d.attrs) > 0 {
		f.attrs = maps.Clone(f.attrs)
		if f.attrs == nil {
			f.attrs = map[any]any{}
		}
		for _, a := range d.attrs {
			f.attrs[a.Key] = a.Value
		}
	}
	return nil
}

// defKey is a field of a struct type, by its index relative to that type.
type defKey struct {
	owner reflect.Type
	index string
}

func newDefKey(owner reflect.Type, index []int) defKey {
	parts := make([]string, len(index))
	for i, x := range index {
		parts[i] = strconv.Itoa(x)
	}
	return defKey{owner, strings.Join(parts, ".")}
}

// defTable holds resolved definitions by the field they define, in the order given.
type defTable map[defKey][]*def

// add resolves defs and files them.
func (t defTable) add(defs []Def) error {
	for _, d := range defs {
		b := d.base()
		hf, ok := resolve(b.addr, b.typ)
		if !ok {
			return fmt.Errorf("cfg: field definition for a %v that is not in a cfg.Fields handle", b.typ)
		}
		k := newDefKey(hf.owner, hf.index)
		t[k] = append(t[k], b)
	}
	return nil
}
