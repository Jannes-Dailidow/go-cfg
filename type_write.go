package cfg

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// ErrReadOnly is returned for a write to a layer that was not made [Writable].
var ErrReadOnly = errors.New("cfg: layer is read-only")

// Set writes v to the field p points to in the named layer, where p lies in a
// handle of T from [Fields]. The merged value changes at once; the layer's store
// changes on [Result.Save].
//
//	r.Set("user", &C.Theme, "light")
func (r *Result[T]) Set[V any](layer string, p *V, v V) error {
	k, err := keyOf[T](r.schema, p)
	if err != nil {
		return err
	}
	plain, err := k.conv.toPlain(reflect.ValueOf(&v).Elem())
	if err != nil {
		return &LayerError{layer, k.Path, err}
	}
	return r.SetPath(layer, k.Path, plain)
}

// Unset removes the field p points to from the named layer, so a lower layer shows
// through again.
func (r *Result[T]) Unset[V any](layer string, p *V) error {
	k, err := keyOf[T](r.schema, p)
	if err != nil {
		return err
	}
	return r.UnsetPath(layer, k.Path)
}

// SetPath writes a plain value, like a string from a command line, to the field at
// path in the named layer. The value is converted and checked first, and stored in
// its typed form, so "8080" for an int field is written as a number.
func (r *Result[T]) SetPath(layer, path string, plain any) error {
	k, ok := r.schema.Key(path)
	if !ok {
		return fmt.Errorf("cfg: no field %q", path)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, err := r.writable(layer)
	if err != nil {
		return err
	}
	v, err := k.Parse(plain)
	if err != nil {
		return &LayerError{layer, path, err}
	}
	if plain, err = k.conv.toPlain(v); err != nil {
		return &LayerError{layer, path, err}
	}
	l.values[path] = plain
	l.pending.Set[path] = plain
	l.pending.Unset = slices.DeleteFunc(l.pending.Unset, func(p string) bool { return p == path })
	r.merge()
	return nil
}

// UnsetPath removes the field at path from the named layer.
func (r *Result[T]) UnsetPath(layer, path string) error {
	if _, ok := r.schema.Key(path); !ok {
		return fmt.Errorf("cfg: no field %q", path)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l, err := r.writable(layer)
	if err != nil {
		return err
	}
	delete(l.values, path)
	delete(l.pending.Set, path)
	if !slices.Contains(l.pending.Unset, path) {
		l.pending.Unset = append(l.pending.Unset, path)
		slices.Sort(l.pending.Unset)
	}
	r.merge()
	return nil
}

// Save writes the pending changes of every layer that has some, then reads those
// layers again, so changes others made to the store in the meantime show. A layer
// that fails keeps its pending changes for another try. The error covers only the
// layers written; problems elsewhere were reported by Load.
func (r *Result[T]) Save(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var errs []error
	saved := map[string]bool{}
	for _, l := range r.layers {
		if len(l.pending.Set) == 0 && len(l.pending.Unset) == 0 {
			continue
		}
		saved[l.name] = true
		if err := l.src.(Saver).Save(ctx, l.pending); err != nil {
			errs = append(errs, &LayerError{l.name, "", err})
			continue
		}
		l.pending = newChanges()
		fresh, bad, err := readLayer(ctx, r.schema, l.name, l.src)
		if err != nil {
			errs = append(errs, &LayerError{l.name, "", err})
			continue
		}
		errs = append(errs, bad...)
		l.values, l.unknown = fresh.values, fresh.unknown
	}
	for _, err := range r.merge() {
		if le, ok := errors.AsType[*LayerError](err); ok && saved[le.Layer] {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Pending reports whether any layer has changes not saved yet.
func (r *Result[T]) Pending() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, l := range r.layers {
		if len(l.pending.Set) > 0 || len(l.pending.Unset) > 0 {
			return true
		}
	}
	return false
}

// writable finds the named layer and checks it takes writes. The caller holds the
// lock.
func (r *Result[T]) writable(name string) (*layer, error) {
	for _, l := range r.layers {
		if l.name != name {
			continue
		}
		if !l.opts.writable {
			return nil, fmt.Errorf("%w: %s", ErrReadOnly, name)
		}
		return l, nil
	}
	return nil, fmt.Errorf("cfg: no layer %q", name)
}

// keyOf finds the key of s that p, a pointer into a handle of T, names.
func keyOf[T, V any](s *Schema, p *V) (Key, error) {
	typ := reflect.TypeFor[V]()
	hf, ok := resolve(reflect.ValueOf(p).Pointer(), typ)
	if !ok || hf.owner != reflect.TypeFor[T]() {
		return Key{}, fmt.Errorf("cfg: a %v that is not in a cfg.Fields handle of %v", typ, reflect.TypeFor[T]())
	}
	for _, k := range s.keys {
		if slices.Equal(k.index, hf.index) {
			return k, nil
		}
	}
	for _, k := range s.keys {
		if len(k.index) > len(hf.index) && slices.Equal(k.index[:len(hf.index)], hf.index) {
			return Key{}, fmt.Errorf("cfg: the %v is a section, set its fields one by one", typ)
		}
	}
	return Key{}, fmt.Errorf("cfg: the %v is not a config field", typ)
}

func newChanges() Changes {
	return Changes{map[string]any{}, nil}
}

// ApplyChanges sets and removes values in a decoded document by path, creating
// maps on the way and removing maps the removals leave empty. Document-based
// layers use it to save.
func ApplyChanges(doc map[string]any, c Changes) {
	for _, path := range c.Unset {
		deletePath(doc, strings.Split(path, "."))
	}
	for _, path := range slices.Sorted(maps.Keys(c.Set)) {
		setPath(doc, path, c.Set[path])
	}
}

// deletePath removes keys from tree and reports whether tree is left empty.
func deletePath(tree map[string]any, keys []string) bool {
	if len(keys) == 1 {
		delete(tree, keys[0])
		return len(tree) == 0
	}
	sub, ok := tree[keys[0]].(map[string]any)
	if ok && deletePath(sub, keys[1:]) {
		delete(tree, keys[0])
	}
	return len(tree) == 0
}
