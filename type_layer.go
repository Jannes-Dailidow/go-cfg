package cfg

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// Layer is one source of values: a file, the environment, the command line, or
// anything else. It gets its name when it is added to a [Builder].
//
// Load returns what the layer holds as a nested document, like a decoded file: a
// key the document lacks is not set by the layer, which is not the same as set to
// zero. Values may be any Go value a write could store: strings, bools, numbers,
// lists, string-keyed maps, durations, text types and [Valuer] types. A value that
// is none of these is reported and dropped. The document is only read, never kept.
type Layer interface {
	Load(ctx context.Context, s *Schema) (map[string]any, error)
}

// Saver is a layer that can save changes. Save gets only the changes made since
// the last save, so it can apply them to what the store holds now instead of
// overwriting it.
type Saver interface {
	Layer
	Save(ctx context.Context, c Changes) error
}

// Changes are the pending writes to one layer.
type Changes struct {
	// Set holds values by path: nil, string, bool, int64, uint64, float64, or a
	// []any or map[string]any of those.
	Set map[string]any
	// Unset holds paths to remove, sorted.
	Unset []string
}

// Option configures how a [Builder] uses a layer.
type Option func(*options)

type options struct {
	writable bool
}

// Writable lets the layer take writes through [Result.Set] and friends. The layer
// must be a [Saver].
func Writable() Option {
	return func(o *options) { o.writable = true }
}

func newOptions(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// read is what the core keeps of a layer: values of known fields by path, and the
// paths of keys the schema does not know.
type read struct {
	values  map[string]any
	unknown []string
}

// readLayer loads l and makes its values plain, path by path. It returns the
// failure of Load apart from the values it dropped and the values that stand where
// a section belongs, each a [LayerError].
func readLayer(ctx context.Context, s *Schema, name string, l Layer) (read, []error, error) {
	doc, err := l.Load(ctx, s)
	if err != nil {
		return read{map[string]any{}, nil}, nil, err
	}
	f := s.flatten(doc)
	values := f.values
	var errs []error
	for _, path := range slices.Sorted(maps.Keys(f.notSections)) {
		errs = append(errs, &LayerError{name, path, fmt.Errorf("is a section, got %T", f.notSections[path])})
	}
	for _, path := range slices.Sorted(maps.Keys(values)) {
		p, err := converters(nil).plain(values[path])
		if err != nil {
			errs = append(errs, &LayerError{name, path, err})
			delete(values, path)
			continue
		}
		values[path] = p
	}
	return read{values, f.unknown}, errs, nil
}

// plain turns a Go value into a plain one, as a write stores it. It copies lists
// and maps, so the result shares nothing with v.
func (c converters) plain(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	return c.toPlain(reflect.ValueOf(v))
}
