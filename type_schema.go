package cfg

import (
	"encoding"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Key describes one leaf of a config struct: a value a layer can set.
type Key struct {
	// Path is the dotted key, like "database.dsn".
	Path string
	// Usage is the help text, from the help tag or [FieldDef.Usage].
	Usage string
	// Secret marks a value that is redacted wherever it is shown.
	Secret bool
	// Required marks a value some layer must set.
	Required bool
	// Type is the Go type of the field.
	Type reflect.Type
	// Default is the built-in default as a plain value, nil for none.
	Default any
	// Choices are the plain values the field is limited to, nil for any.
	Choices []any
	// Tag is the field's struct tag, for adapters that read their own key, like env.
	Tag reflect.StructTag

	index  []int
	oneOf  func(reflect.Value) error
	checks []func(reflect.Value) error
	attrs  map[any]any
	conv   converters
}

// Attr returns the value of the attribute key, set with [FieldDef.With].
func (k Key) Attr(key any) (any, bool) {
	v, ok := k.attrs[key]
	return v, ok
}

// IsBool reports whether the key is a bool or a bool pointer, so a flag for it can
// go without a value.
func (k Key) IsBool() bool {
	t := k.elem()
	return t.Kind() == reflect.Bool && !k.conv.isText(t)
}

// IsList reports whether the key is a list, which a flag collects by repetition.
func (k Key) IsList() bool {
	t := k.elem()
	return t.Kind() == reflect.Slice && t.Elem().Kind() != reflect.Uint8 && !k.conv.isText(t)
}

// IsMap reports whether the key is a map, which takes k=v pairs.
func (k Key) IsMap() bool {
	t := k.elem()
	return t.Kind() == reflect.Map && !k.conv.isText(t)
}

// TypeName names what the key takes, for help: "int", "duration", "bool",
// "key=value" for a map, "ints" for a list of ints, a converter's names from
// [Converter.Named], or "value" and "values" for other types read as one value.
func (k Key) TypeName() string {
	switch {
	case k.IsBool():
		return "bool"
	case k.IsMap():
		return "key=value"
	case k.IsList():
		e := k.listElem()
		if cv, ok := k.conv[e]; ok && cv.many != "" {
			return cv.many
		}
		if k.conv.isText(e) {
			return "values"
		}
		return k.ElemTypeName() + "s"
	}
	return k.conv.typeName(k.elem())
}

// ElemTypeName names one element of a list key, as [Key.TypeName] names a single
// value: "int" for a list of ints. For any other key it is TypeName.
func (k Key) ElemTypeName() string {
	if !k.IsList() {
		return k.TypeName()
	}
	e := k.listElem()
	if e.Kind() == reflect.Bool && !k.conv.isText(e) {
		return "bool"
	}
	return k.conv.typeName(e)
}

// listElem is the element type of a list key, its pointer peeled as elem does.
func (k Key) listElem() reflect.Type {
	e := k.elem().Elem()
	if _, ok := k.conv[e]; !ok && e.Kind() == reflect.Pointer {
		return e.Elem()
	}
	return e
}

// typeName names one value of t, as [Key.TypeName] says.
func (c converters) typeName(t reflect.Type) string {
	if cv, ok := c[t]; ok && cv.one != "" {
		return cv.one
	}
	if c.isText(t) {
		return "value"
	}
	if t == durationType {
		return "duration"
	}
	switch t.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return t.Kind().String()
	}
	return "value"
}

// DefaultText is the default as help shows it, "" for none.
func (k Key) DefaultText() string {
	return display(k.Default)
}

func (k Key) elem() reflect.Type {
	if _, ok := k.conv[k.Type]; !ok && k.Type.Kind() == reflect.Pointer {
		return k.Type.Elem()
	}
	return k.Type
}

// Parse converts a plain value to the key's type and runs its checks, the way a
// layer value is merged. CLI adapters use it to reject a bad flag while parsing.
func (k Key) Parse(plain any) (reflect.Value, error) {
	v := reflect.New(k.Type).Elem()
	if err := k.conv.assign(v, plain); err != nil {
		return reflect.Value{}, err
	}
	if k.oneOf != nil {
		if err := k.oneOf(v); err != nil {
			return reflect.Value{}, err
		}
	}
	for _, check := range k.checks {
		if err := check(v); err != nil {
			return reflect.Value{}, err
		}
	}
	return v, nil
}

// Schema is the resolved set of fields of a config struct, in declaration order.
// It is immutable.
type Schema struct {
	keys   []Key
	byPath map[string]int
	// groups holds every struct path, so files can nest below them.
	groups map[string]bool
	conv   converters
}

// Keys returns the keys in declaration order.
func (s *Schema) Keys() []Key {
	return slices.Clone(s.keys)
}

// Key returns the key at path.
func (s *Schema) Key(path string) (Key, bool) {
	i, ok := s.byPath[path]
	if !ok {
		return Key{}, false
	}
	return s.keys[i], true
}

// flatten splits a document into the values of known fields, keyed by path, the
// paths of keys the schema does not know, and the values found where a section
// belongs. A map field takes its whole subtree as its value.
func (s *Schema) flatten(tree map[string]any) flat {
	f := &flat{map[string]any{}, nil, map[string]any{}}
	s.flattenInto("", tree, f)
	slices.Sort(f.unknown)
	return *f
}

// flat is a document split by [Schema.flatten].
type flat struct {
	values  map[string]any
	unknown []string
	// notSections holds values that stand where a section belongs.
	notSections map[string]any
}

func (s *Schema) flattenInto(prefix string, tree map[string]any, f *flat) {
	for k, v := range tree {
		path := prefix + k
		if _, ok := s.byPath[path]; ok {
			f.values[path] = v
			continue
		}
		if !s.groups[path] {
			f.unknown = append(f.unknown, path)
			continue
		}
		if sub, ok := section(v); ok {
			s.flattenInto(path+".", sub, f)
			continue
		}
		if v != nil {
			// nil is a section with every key commented out
			f.notSections[path] = v
		}
	}
}

// section returns v as a document when it is a map with string keys.
func section(v any) (map[string]any, bool) {
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	m := make(map[string]any, rv.Len())
	for k, e := range rv.Seq2() {
		m[k.String()] = e.Interface()
	}
	return m, true
}

// Unflatten nests values keyed by path into a document, for layers that find
// their values by path, like the environment.
func Unflatten(values map[string]any) map[string]any {
	tree := map[string]any{}
	for path, v := range values {
		setPath(tree, path, v)
	}
	return tree
}

// setPath stores v at the dotted path in tree, creating maps on the way.
func setPath(tree map[string]any, path string, v any) {
	keys := strings.Split(path, ".")
	for _, k := range keys[:len(keys)-1] {
		sub, ok := tree[k].(map[string]any)
		if !ok {
			sub = map[string]any{}
			tree[k] = sub
		}
		tree = sub
	}
	tree[keys[len(keys)-1]] = v
}

func newSchema(fields []Key, conv converters) *Schema {
	s := &Schema{fields, make(map[string]int, len(fields)), map[string]bool{}, conv}
	for i, f := range fields {
		s.byPath[f.Path] = i
		for p := f.Path; ; {
			j := strings.LastIndexByte(p, '.')
			if j < 0 {
				break
			}
			p = p[:j]
			s.groups[p] = true
		}
	}
	return s
}

// buildSchema walks typ, which must be a struct, applies the definitions, and reads
// the defaults from dflt, which may be invalid for none.
func buildSchema(typ reflect.Type, dflt reflect.Value, defs []Def, conv converters) (*Schema, error) {
	if typ.Kind() != reflect.Struct {
		return nil, fmt.Errorf("cfg: config type %v is not a struct", typ)
	}
	if err := conv.check(); err != nil {
		return nil, err
	}
	w := walker{defTable{}, map[*def]bool{}, conv, map[reflect.Type]bool{}, nil, nil}
	if err := w.defs.add(defs); err != nil {
		return nil, err
	}
	if err := w.walk(typ, "", nil); err != nil {
		return nil, err
	}
	for k, ds := range w.defs {
		for _, d := range ds {
			if w.used[d] {
				continue
			}
			if at, ok := w.leafAround(k); ok {
				return nil, fmt.Errorf("cfg: field definition for a %v lies inside %s, which is read as one value", d.typ, at)
			}
			return nil, fmt.Errorf("cfg: field definition for a %v matches no field of %v", d.typ, typ)
		}
	}
	if dflt.IsValid() {
		for i := range w.out {
			fv, ok := fieldAt(dflt, w.out[i].index, false)
			if !ok || fv.IsZero() {
				continue
			}
			dflt, err := conv.toPlain(fv)
			if err != nil {
				return nil, fmt.Errorf("cfg: default of %s: %w", w.out[i].Path, err)
			}
			w.out[i].Default = dflt
		}
	}
	if err := checkUnique(w.out); err != nil {
		return nil, err
	}
	return newSchema(w.out, conv), nil
}

type walker struct {
	defs defTable
	used map[*def]bool
	conv converters
	// walked holds every struct type walked into.
	walked map[reflect.Type]bool
	// frames are the structs around the current field, outermost first.
	frames []frame
	out    []Key
}

// frame is a struct being walked and the length of its index.
type frame struct {
	typ   reflect.Type
	depth int
}

// defsFor returns the definitions of the field at index, in the order they apply:
// from the innermost struct out, each in the order given.
func (w *walker) defsFor(index []int) []*def {
	var out []*def
	for _, fr := range slices.Backward(w.frames) {
		for _, d := range w.defs[newDefKey(fr.typ, index[fr.depth:])] {
			w.used[d] = true
			out = append(out, d)
		}
	}
	return out
}

func (w *walker) walk(typ reflect.Type, prefix string, index []int) error {
	w.frames = append(w.frames, frame{typ, len(index)})
	w.walked[typ] = true
	defer func() { w.frames = w.frames[:len(w.frames)-1] }()
	for i := range typ.NumField() {
		sf := typ.Field(i)
		if !sf.IsExported() {
			continue
		}
		raw, tagged := sf.Tag.Lookup("cfg")
		if raw == "-" {
			continue
		}
		t, err := parseTag(raw, sf.Tag.Get("help"))
		if err != nil {
			return fmt.Errorf("cfg: field %v.%s: %w", typ, sf.Name, err)
		}
		idx := append(slices.Clone(index), i)
		defs := w.defsFor(idx)
		skip := false
		for _, d := range defs {
			skip = skip || d.skip
			if d.name != nil {
				t.name, tagged = *d.name, true
			}
		}
		if skip {
			continue
		}
		if strings.Contains(t.name, ".") {
			return fmt.Errorf("cfg: field %v.%s: name %q holds a dot", typ, sf.Name, t.name)
		}
		if w.conv.isGroup(sf.Type) {
			if t.opts || slices.ContainsFunc(defs, func(d *def) bool { return d.leafOnly }) {
				return fmt.Errorf("cfg: field %v.%s: struct fields take only a name", typ, sf.Name)
			}
			st := sf.Type
			if st.Kind() == reflect.Pointer {
				st = st.Elem()
			}
			if slices.ContainsFunc(w.frames, func(fr frame) bool { return fr.typ == st }) {
				return fmt.Errorf("cfg: field %v.%s: %v contains itself", typ, sf.Name, st)
			}
			sub := prefix + t.nameOr(sf.Name) + "."
			if sf.Anonymous && (!tagged || t.name == "") {
				sub = prefix
			}
			if err := w.walk(st, sub, idx); err != nil {
				return err
			}
			continue
		}
		if err := w.conv.checkLeaf(sf.Type); err != nil {
			return fmt.Errorf("cfg: field %v.%s: %w", typ, sf.Name, err)
		}
		path := prefix + t.nameOr(sf.Name)
		f := Key{path, t.usage, t.secret, t.required, sf.Type, nil, nil, sf.Tag, idx, nil, nil, nil, w.conv}
		for _, d := range defs {
			if err := d.apply(&f); err != nil {
				return fmt.Errorf("cfg: field %v.%s: %w", typ, sf.Name, err)
			}
		}
		w.out = append(w.out, f)
	}
	return nil
}

// checkUnique reports two fields sharing a path.
func checkUnique(fields []Key) error {
	seen := map[string]bool{}
	for _, f := range fields {
		if seen[f.Path] {
			return fmt.Errorf("cfg: two fields at path %q", f.Path)
		}
		seen[f.Path] = true
	}
	return nil
}

var (
	textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
	textMarshaler   = reflect.TypeFor[encoding.TextMarshaler]()
	scannerType     = reflect.TypeFor[Scanner]()
	valuerType      = reflect.TypeFor[Valuer]()
	durationType    = reflect.TypeFor[time.Duration]()
)

// isGroup reports whether t is walked into rather than set as one value.
func (c converters) isGroup(t reflect.Type) bool {
	if _, ok := c[t]; ok {
		return false
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct && !c.isText(t)
}

// leafAround names what holds k's field and is read as one value, as converted
// structs are, so its fields were not walked: k's owner, or a field in it.
func (w *walker) leafAround(k defKey) (string, bool) {
	t := k.owner
	if !w.walked[t] {
		return "a " + t.String(), !w.conv.isGroup(t)
	}
	var name strings.Builder
	name.WriteString(t.String())
	parts := strings.Split(k.index, ".")
	for _, p := range parts[:len(parts)-1] {
		i, _ := strconv.Atoi(p)
		sf := t.Field(i)
		name.WriteString("." + sf.Name)
		if !w.conv.isGroup(sf.Type) {
			return name.String(), true
		}
		t = sf.Type
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
	}
	return "", false
}

// checkLeaf reports a field type no conversion can set.
func (c converters) checkLeaf(t reflect.Type) error {
	if c.isText(t) || t == durationType {
		return nil
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Interface,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		if t.Kind() == reflect.Interface && t.NumMethod() != 0 {
			break
		}
		return nil
	case reflect.Pointer, reflect.Slice:
		return c.checkLeaf(t.Elem())
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			break
		}
		return c.checkLeaf(t.Elem())
	}
	return fmt.Errorf("unsupported type %v", t)
}

// fieldAt walks index from v, allocating nil struct pointers when alloc is set. It
// reports false when it meets a nil pointer it may not allocate.
func fieldAt(v reflect.Value, index []int, alloc bool) (reflect.Value, bool) {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !alloc {
					return reflect.Value{}, false
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, true
}

type tag struct {
	name, usage      string
	secret, required bool
	// opts is set when the tag holds more than a name, or there is help.
	opts bool
}

func (t tag) nameOr(field string) string {
	if t.name != "" {
		return t.name
	}
	return snake(field)
}

// parseTag reads the cfg tag `name,secret,required` and the help text.
func parseTag(raw, help string) (tag, error) {
	t := tag{usage: help, opts: help != ""}
	t.name, raw, _ = strings.Cut(raw, ",")
	if strings.Contains(t.name, ".") {
		return t, fmt.Errorf("name %q holds a dot", t.name)
	}
	for raw != "" {
		t.opts = true
		var opt string
		opt, raw, _ = strings.Cut(raw, ",")
		switch strings.TrimSpace(opt) {
		case "secret":
			t.secret = true
		case "required":
			t.required = true
		default:
			return t, fmt.Errorf("bad tag option %q", opt)
		}
	}
	return t, nil
}

// snake turns a Go name into snake_case, keeping acronyms whole: HTTPPort is
// http_port.
func snake(name string) string {
	rs := []rune(name)
	var b strings.Builder
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) {
			prev := rs[i-1]
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
