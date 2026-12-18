package cfg

import (
	"reflect"
	"slices"
	"sync"
)

// Result is a loaded config: the merged value and the layers it came from. It is
// safe for concurrent use.
type Result[T any] struct {
	mu     sync.RWMutex
	schema *Schema
	layers []*layer
	value  T
	origin map[string]string
}

type layer struct {
	name    string
	src     Layer
	opts    options
	values  map[string]any
	unknown []string
	pending Changes
}

// Value returns the merged config. It is a copy, but maps, slices and pointers in it
// are shared with the result.
func (r *Result[T]) Value() T {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.value
}

// Origin returns the name of the layer that set the field at path, or "" when no
// layer did.
func (r *Result[T]) Origin(path string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.origin[path]
}

// Unknown returns the keys each layer holds that the schema does not know, by layer
// name, for a program that refuses them. Layers without any are left out. Load
// ignores such keys, and a write keeps them in the layer.
func (r *Result[T]) Unknown() map[string][]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := map[string][]string{}
	for _, l := range r.layers {
		if len(l.unknown) > 0 {
			out[l.name] = slices.Clone(l.unknown)
		}
	}
	return out
}

// merge rebuilds the value from the layers, each over the ones before it. A value
// that does not fit its field is skipped and reported. The caller holds the write
// lock or owns r.
func (r *Result[T]) merge() []error {
	var v T
	origin := map[string]string{}
	rv := reflect.ValueOf(&v).Elem()
	var errs []error
	for _, l := range r.layers {
		for _, k := range r.schema.keys {
			plain, ok := l.values[k.Path]
			if !ok {
				continue
			}
			val, err := k.Parse(plain)
			if err != nil {
				errs = append(errs, &LayerError{l.name, k.Path, err})
				continue
			}
			dst, _ := fieldAt(rv, k.index, true)
			dst.Set(val)
			origin[k.Path] = l.name
		}
	}
	r.value, r.origin = v, origin
	return errs
}
