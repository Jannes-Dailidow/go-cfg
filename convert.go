package cfg

import (
	"encoding"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// assign sets dst, a settable field value, from a plain value: what a format decodes
// to, or a string from env or flags. A nil plain value sets the zero value, and a
// converter for the type wins over the rest.
func (c converters) assign(dst reflect.Value, plain any) error {
	if plain == nil {
		dst.SetZero()
		return nil
	}
	if cv, ok := c[dst.Type()]; ok {
		return cv.scan(dst, plain)
	}
	src := reflect.ValueOf(plain)
	if !c.isText(dst.Type()) && src.Type().AssignableTo(dst.Type()) {
		dst.Set(src)
		return nil
	}
	t := dst.Type()
	switch {
	case t.Kind() == reflect.Pointer:
		elem := reflect.New(t.Elem())
		if err := c.assign(elem.Elem(), plain); err != nil {
			return err
		}
		dst.Set(elem)
		return nil
	case t == durationType:
		return assignDuration(dst, plain)
	case reflect.PointerTo(t).Implements(scannerType):
		return dst.Addr().Interface().(Scanner).ScanCfg(plain)
	case reflect.PointerTo(t).Implements(textUnmarshaler):
		s, ok := scalarString(plain)
		if !ok {
			return mismatch(plain, t)
		}
		return dst.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(s))
	}
	switch t.Kind() {
	case reflect.String:
		s, ok := scalarString(plain)
		if !ok {
			return mismatch(plain, t)
		}
		dst.SetString(s)
	case reflect.Bool:
		return assignBool(dst, plain)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return assignInt(dst, plain)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return assignUint(dst, plain)
	case reflect.Float32, reflect.Float64:
		return assignFloat(dst, plain)
	case reflect.Slice:
		return c.assignSlice(dst, plain)
	case reflect.Map:
		return c.assignMap(dst, plain)
	default:
		return mismatch(plain, t)
	}
	return nil
}

func assignDuration(dst reflect.Value, plain any) error {
	if s, ok := plain.(string); ok {
		d, err := time.ParseDuration(strings.TrimSpace(s))
		if err != nil {
			return err
		}
		dst.SetInt(int64(d))
		return nil
	}
	return assignInt(dst, plain)
}

func assignBool(dst reflect.Value, plain any) error {
	switch v := plain.(type) {
	case bool:
		dst.SetBool(v)
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return err
		}
		dst.SetBool(b)
	default:
		return mismatch(plain, dst.Type())
	}
	return nil
}

func assignInt(dst reflect.Value, plain any) error {
	var n int64
	src := reflect.ValueOf(plain)
	switch {
	case src.CanInt():
		n = src.Int()
	case src.CanUint():
		u := src.Uint()
		if u > math.MaxInt64 {
			return fmt.Errorf("%d overflows %v", u, dst.Type())
		}
		n = int64(u)
	case src.CanFloat():
		f := src.Float()
		if f != math.Trunc(f) || f < math.MinInt64 || f >= math.MaxInt64 {
			return fmt.Errorf("%v is not a whole %v", f, dst.Type())
		}
		n = int64(f)
	case src.Kind() == reflect.String:
		var err error
		n, err = strconv.ParseInt(strings.TrimSpace(src.String()), 0, 64)
		if err != nil {
			return err
		}
	default:
		return mismatch(plain, dst.Type())
	}
	if dst.OverflowInt(n) {
		return fmt.Errorf("%d overflows %v", n, dst.Type())
	}
	dst.SetInt(n)
	return nil
}

func assignUint(dst reflect.Value, plain any) error {
	var n uint64
	src := reflect.ValueOf(plain)
	switch {
	case src.CanUint():
		n = src.Uint()
	case src.CanInt():
		i := src.Int()
		if i < 0 {
			return fmt.Errorf("%d is negative for %v", i, dst.Type())
		}
		n = uint64(i)
	case src.CanFloat():
		f := src.Float()
		if f != math.Trunc(f) || f < 0 || f >= math.MaxUint64 {
			return fmt.Errorf("%v is not a whole %v", f, dst.Type())
		}
		n = uint64(f)
	case src.Kind() == reflect.String:
		var err error
		n, err = strconv.ParseUint(strings.TrimSpace(src.String()), 0, 64)
		if err != nil {
			return err
		}
	default:
		return mismatch(plain, dst.Type())
	}
	if dst.OverflowUint(n) {
		return fmt.Errorf("%d overflows %v", n, dst.Type())
	}
	dst.SetUint(n)
	return nil
}

func assignFloat(dst reflect.Value, plain any) error {
	var f float64
	src := reflect.ValueOf(plain)
	switch {
	case src.CanFloat():
		f = src.Float()
	case src.CanInt():
		f = float64(src.Int())
	case src.CanUint():
		f = float64(src.Uint())
	case src.Kind() == reflect.String:
		var err error
		f, err = strconv.ParseFloat(strings.TrimSpace(src.String()), 64)
		if err != nil {
			return err
		}
	default:
		return mismatch(plain, dst.Type())
	}
	if dst.OverflowFloat(f) {
		return fmt.Errorf("%v overflows %v", f, dst.Type())
	}
	dst.SetFloat(f)
	return nil
}

// assignSlice takes a list, or a string split on commas. A []byte takes a string as
// its bytes.
func (c converters) assignSlice(dst reflect.Value, plain any) error {
	t := dst.Type()
	src := reflect.ValueOf(plain)
	if s, ok := plain.(string); ok {
		if t.Elem().Kind() == reflect.Uint8 {
			dst.SetBytes([]byte(s))
			return nil
		}
		src = reflect.ValueOf(splitList(s))
	}
	if src.Kind() != reflect.Slice && src.Kind() != reflect.Array {
		return mismatch(plain, t)
	}
	out := reflect.MakeSlice(t, src.Len(), src.Len())
	for i := range src.Len() {
		if err := c.assign(out.Index(i), src.Index(i).Interface()); err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	dst.Set(out)
	return nil
}

// assignMap takes a map with string keys, or a string of k=v pairs split on commas.
func (c converters) assignMap(dst reflect.Value, plain any) error {
	t := dst.Type()
	src := reflect.ValueOf(plain)
	if s, ok := plain.(string); ok {
		m := map[string]any{}
		for _, kv := range splitList(s) {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				return fmt.Errorf("%q is not key=value", kv)
			}
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
		src = reflect.ValueOf(m)
	}
	if src.Kind() != reflect.Map || src.Type().Key().Kind() != reflect.String {
		return mismatch(plain, t)
	}
	out := reflect.MakeMapWithSize(t, src.Len())
	for k, v := range src.Seq2() {
		elem := reflect.New(t.Elem()).Elem()
		if err := c.assign(elem, v.Interface()); err != nil {
			return fmt.Errorf("[%s]: %w", k.String(), err)
		}
		out.SetMapIndex(reflect.ValueOf(k.String()).Convert(t.Key()), elem)
	}
	dst.Set(out)
	return nil
}

// splitList splits s on commas and trims the parts. An empty s is an empty list.
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

// scalarString renders a scalar plain value as text, so a string field accepts a
// number a format decoded.
func scalarString(plain any) (string, bool) {
	switch v := plain.(type) {
	case string:
		return v, true
	case encoding.TextMarshaler:
		b, err := v.MarshalText()
		return string(b), err == nil
	}
	switch reflect.ValueOf(plain).Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprint(plain), true
	}
	return "", false
}

func mismatch(plain any, t reflect.Type) error {
	return fmt.Errorf("cannot set %v from %T", t, plain)
}

// toPlain turns a field value into a plain value a format can encode: what its
// converter or [Valuer] says, text types and durations as strings, numbers as int64, uint64 or
// float64, lists as []any and maps as map[string]any. A nil pointer is nil.
func (c converters) toPlain(v reflect.Value) (any, error) {
	t := v.Type()
	if t.Kind() == reflect.Pointer && v.IsNil() {
		return nil, nil
	}
	if cv, ok := c[t]; ok {
		res, err := cv.value(v)
		if err != nil || res == nil {
			return nil, err
		}
		// built-ins only, so a result of the converted type cannot loop
		return converters(nil).toPlain(reflect.ValueOf(res))
	}
	if p := reflect.PointerTo(t); !v.CanAddr() && (p.Implements(valuerType) || p.Implements(textMarshaler)) {
		// a copy, so methods on the pointer are found for map elements too
		c := reflect.New(t).Elem()
		c.Set(v)
		v = c
	}
	switch {
	case t == durationType:
		return time.Duration(v.Int()).String(), nil
	case t.Implements(valuerType):
		return c.plainOf(v.Interface().(Valuer).CfgValue())
	case v.CanAddr() && reflect.PointerTo(t).Implements(valuerType):
		return c.plainOf(v.Addr().Interface().(Valuer).CfgValue())
	case t.Implements(textMarshaler):
		return textOf(v.Interface().(encoding.TextMarshaler).MarshalText())
	case v.CanAddr() && reflect.PointerTo(t).Implements(textMarshaler):
		return textOf(v.Addr().Interface().(encoding.TextMarshaler).MarshalText())
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil, nil
		}
		return c.toPlain(v.Elem())
	case reflect.Bool:
		return v.Bool(), nil
	case reflect.String:
		return v.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint(), nil
	case reflect.Float32, reflect.Float64:
		if f := v.Float(); math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("cannot store %v", f)
		}
		return v.Float(), nil
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 && t.Kind() == reflect.Slice {
			return string(v.Bytes()), nil
		}
		out := make([]any, v.Len())
		for i := range v.Len() {
			e, err := c.toPlain(v.Index(i))
			if err != nil {
				return nil, err
			}
			out[i] = e
		}
		return out, nil
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			break
		}
		out := make(map[string]any, v.Len())
		for k, e := range v.Seq2() {
			pe, err := c.toPlain(e)
			if err != nil {
				return nil, err
			}
			out[k.String()] = pe
		}
		return out, nil
	}
	return nil, fmt.Errorf("cannot store a %v", t)
}

// plainOf normalizes what a Valuer returned, refusing a Valuer again.
func (c converters) plainOf(v any, err error) (any, error) {
	if err != nil || v == nil {
		return nil, err
	}
	rv := reflect.ValueOf(v)
	if rv.Type().Implements(valuerType) {
		return nil, fmt.Errorf("CfgValue returned a %T, itself a Valuer", v)
	}
	return c.toPlain(rv)
}

func textOf(b []byte, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// display renders a plain value for help text and explanations.
func display(plain any) string {
	switch v := plain.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, len(v))
		for i, e := range v {
			parts[i] = display(e)
		}
		return strings.Join(parts, ",")
	case map[string]any:
		keys := slices.Sorted(maps.Keys(v))
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + "=" + display(v[k])
		}
		return strings.Join(parts, ",")
	}
	return fmt.Sprint(plain)
}
