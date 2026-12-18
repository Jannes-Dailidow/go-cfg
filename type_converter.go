package cfg

import (
	"fmt"
	"maps"
	"reflect"
)

// Converter reads and stores one type in place of the built-in conversion, made
// with [NewConverter] and added with [Builder.Convert].
type Converter struct {
	typ   reflect.Type
	scan  func(dst reflect.Value, plain any) error
	value func(v reflect.Value) (any, error)
	// one and many are what help calls a value and a list, "" for unnamed.
	one, many string
}

// NewConverter returns a [Converter] for V. scan gets what a layer holds for a V,
// as a [Scanner] does; nil sets the zero value without asking. value returns what
// Set and Save store, which the built-in conversion then stores, so it may return
// a V. It applies to V wherever it occurs: as a field, through a pointer, and as a
// list or map element. V may be a pointer type. Both funcs may run concurrently.
//
//	cfg.NewConverter(parseSeconds, func(d time.Duration) (any, error) { return d.String(), nil })
func NewConverter[V any](scan func(plain any) (V, error), value func(V) (any, error)) Converter {
	if scan == nil || value == nil {
		return Converter{reflect.TypeFor[V](), nil, nil, "", ""}
	}
	return Converter{
		reflect.TypeFor[V](),
		func(dst reflect.Value, plain any) error {
			v, err := scan(plain)
			if err != nil {
				return err
			}
			dst.Set(reflect.ValueOf(&v).Elem())
			return nil
		},
		func(v reflect.Value) (any, error) {
			return value(v.Interface().(V))
		},
		"",
		"",
	}
}

// Named sets what help calls one value of the converted type and a list of them,
// like "url" and "urls". Each left empty is unnamed: "value" or "values".
func (cv Converter) Named(one, many string) Converter {
	cv.one, cv.many = one, many
	return cv
}

// Convert adds converters, which win over every built-in conversion of their type,
// [Scanner] and [Valuer] included. A later one for the same type wins.
func (b Builder[T]) Convert(cs ...Converter) Builder[T] {
	b.convs = maps.Clone(b.convs)
	if b.convs == nil {
		b.convs = converters{}
	}
	for _, cv := range cs {
		b.convs[cv.typ] = cv
	}
	b.cache = new(schemaCache)
	return b
}

// converters maps a type to its converter; nil holds none.
type converters map[reflect.Type]Converter

func (c converters) check() error {
	for t, cv := range c {
		if cv.scan == nil {
			return fmt.Errorf("cfg: the converter of %v lacks a func", t)
		}
	}
	return nil
}

// isText reports whether t sets itself: by a converter, as a Scanner or from text.
func (c converters) isText(t reflect.Type) bool {
	if _, ok := c[t]; ok {
		return true
	}
	p := reflect.PointerTo(t)
	return p.Implements(scannerType) || p.Implements(textUnmarshaler)
}
