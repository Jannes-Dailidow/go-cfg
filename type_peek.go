package cfg

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
)

// Peek returns the value of the field p points to, where p lies in a handle of T
// from [Fields], before the rest is loaded, like a config path, a log level or a
// profile that decides how to go on. It also returns the name of the layer the
// value came from: [DefaultsLayer] for a default, "" when nothing set it.
//
// Layers are read from the top down until one holds a value that fits the field,
// so peeking at a flag or an env value opens no file. A value that does not fit
// is reported and skipped, as in a merge. Required fields, unknown keys and
// validation are left to [Builder.Load]. The error also holds the failures of the
// layers read on the way, and the value is returned with it. Nothing is kept:
// Load reads every layer again.
func (b Builder[T]) Peek[V any](ctx context.Context, p *V) (V, string, error) {
	var out V
	s, err := b.setup()
	if err != nil {
		return out, "", err
	}
	k, err := keyOf[T](s, p)
	if err != nil {
		return out, "", err
	}
	v, origin, err := b.peek(ctx, s, k)
	reflect.ValueOf(&out).Elem().Set(v)
	return out, origin, err
}

// peek finds the value of k from the top layer down.
func (b Builder[T]) peek(ctx context.Context, s *Schema, k Key) (reflect.Value, string, error) {
	var errs []error
	for _, sp := range slices.Backward(b.specs) {
		d, bad, err := readLayer(ctx, s, sp.name, sp.layer)
		if err != nil {
			errs = append(errs, &LayerError{sp.name, "", err})
			continue
		}
		for _, err := range bad {
			if le, ok := errors.AsType[*LayerError](err); ok && (le.Path == k.Path || strings.HasPrefix(k.Path, le.Path+".")) {
				errs = append(errs, err)
			}
		}
		plain, ok := d.values[k.Path]
		if !ok {
			continue
		}
		v, err := k.Parse(plain)
		if err != nil {
			errs = append(errs, &LayerError{sp.name, k.Path, err})
			continue
		}
		return v, sp.name, errors.Join(errs...)
	}
	if k.Default != nil {
		v, err := k.Parse(k.Default)
		if err == nil {
			return v, DefaultsLayer, errors.Join(errs...)
		}
		errs = append(errs, &LayerError{DefaultsLayer, k.Path, err})
	}
	return reflect.New(k.Type).Elem(), "", errors.Join(errs...)
}
