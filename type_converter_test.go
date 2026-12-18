package cfg

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// seconds reads a bare number as seconds and stores whole seconds as a number.
var seconds = NewConverter(func(plain any) (time.Duration, error) {
	switch v := plain.(type) {
	case int64:
		return time.Duration(v) * time.Second, nil
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return time.Duration(n) * time.Second, nil
		}
		return time.ParseDuration(v)
	}
	return 0, fmt.Errorf("want seconds, got %T", plain)
}, func(d time.Duration) (any, error) {
	if d%time.Second == 0 {
		return int64(d / time.Second), nil
	}
	return d.String(), nil
})

type timeouts struct {
	Read  time.Duration
	Write *time.Duration
	Steps []time.Duration
	Per   map[string]time.Duration
}

var toC = Fields[timeouts]()

func TestAConverterReadsItsTypeEverywhereItOccurs(t *testing.T) {
	b := New[timeouts]().Convert(seconds).Layer("file", values{
		"read": int64(10), "write": "1m", "steps": []any{int64(1), "2"}, "per": map[string]any{"a": int64(3)},
	})
	c := load(t, b).Value()
	want := timeouts{10 * time.Second, new(time.Minute), []time.Duration{time.Second, 2 * time.Second}, map[string]time.Duration{"a": 3 * time.Second}}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v", c)
	}
	plain := load(t, New[timeouts]().Layer("file", values{"read": int64(10)})).Value()
	if plain.Read != 10 {
		t.Fatalf("a Builder without the converter read %v", plain.Read)
	}
}

func TestAConverterStoresWhatSetAndDefaultsHold(t *testing.T) {
	d := &doc{}
	b := New[timeouts]().Convert(seconds).Defaults(timeouts{Read: 5 * time.Second}).Layer("user", d, Writable())
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := s.Key("read"); k.Default != int64(5) || k.DefaultText() != "5" {
		t.Fatalf("default %#v", k.Default)
	}
	r := load(t, b)
	if err := r.Set("user", &toC.Steps, []time.Duration{time.Minute, 1500 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := d.tree["steps"]; !reflect.DeepEqual(got, []any{int64(60), "1.5s"}) {
		t.Fatalf("saved %#v", got)
	}
	if e := r.Entries(); e[0].Value != "5" || e[2].Value != "60,1.5s" {
		t.Fatalf("entries %v", e)
	}
}

type point struct{ X, Y int }

// [point] implements [Scanner]; the converter must win over it
var _ Scanner = (*point)(nil)

func (p *point) ScanCfg(any) error { return errors.New("the Scanner ran") }

func scanPoint(plain any) (point, error) {
	var p point
	_, err := fmt.Sscanf(fmt.Sprint(plain), "%d,%d", &p.X, &p.Y)
	return p, err
}

var points = NewConverter(scanPoint, func(p point) (any, error) { return fmt.Sprintf("%d,%d", p.X, p.Y), nil })

type canvas struct {
	Origin point
	Sizes  []point
	Addr   netip.Addr
}

var cvC = Fields[canvas]()

func TestAConvertedTypeIsOneFieldAndWinsOverItsOwnMethods(t *testing.T) {
	addr := NewConverter(func(plain any) (netip.Addr, error) {
		return netip.ParseAddr(strings.TrimPrefix(fmt.Sprint(plain), "ip:"))
	}, func(a netip.Addr) (any, error) { return "ip:" + a.String(), nil })
	b := New[canvas]().Convert(points, addr).Define(Field(&cvC.Origin).OneOf(point{0, 0}, point{1, 2}))
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	k, ok := s.Key("origin")
	if !ok || !reflect.DeepEqual(k.Choices, []any{"0,0", "1,2"}) {
		t.Fatalf("origin %v %v", ok, k.Choices)
	}
	if v, err := k.Parse("1,2"); err != nil || v.Interface() != (point{1, 2}) {
		t.Fatalf("parse %v %v", v, err)
	}
	if _, err := k.Parse("3,4"); err == nil || err.Error() != "{3 4} is not one of 0,0,1,2" {
		t.Fatalf("parse outside OneOf: %v", err)
	}
	if sizes, _ := s.Key("sizes"); !sizes.IsList() {
		t.Fatal("a list of converted values is no list")
	}
	c := load(t, b.Layer("env", values{"origin": "1,2", "sizes": []any{"3,4", "5,6"}, "addr": "ip:10.0.0.1"})).Value()
	if c.Origin != (point{1, 2}) || !reflect.DeepEqual(c.Sizes, []point{{3, 4}, {5, 6}}) || c.Addr != netip.MustParseAddr("10.0.0.1") {
		t.Fatalf("got %+v", c)
	}
}

func TestAConvertedListOrMapIsOneValue(t *testing.T) {
	type hosts []string
	type cfgHosts struct{ Hosts hosts }
	joined := NewConverter(func(plain any) (hosts, error) {
		return strings.Split(fmt.Sprint(plain), " "), nil
	}, func(h hosts) (any, error) { return strings.Join(h, " "), nil })
	s, err := New[cfgHosts]().Convert(joined).Schema()
	if err != nil {
		t.Fatal(err)
	}
	k, _ := s.Key("hosts")
	if k.IsList() || k.IsMap() || k.IsBool() {
		t.Fatal("a converted list is still a list to flags")
	}
	if v, err := k.Parse("a b"); err != nil || !reflect.DeepEqual(v.Interface(), hosts{"a", "b"}) {
		t.Fatalf("parse %v %v", v, err)
	}
}

func TestConvertKeepsTheReceiverAndALaterConverterWins(t *testing.T) {
	base := New[timeouts]()
	minutes := NewConverter(func(plain any) (time.Duration, error) {
		n, err := strconv.ParseInt(fmt.Sprint(plain), 10, 64)
		return time.Duration(n) * time.Minute, err
	}, func(d time.Duration) (any, error) { return int64(d / time.Minute), nil })
	withSeconds := base.Convert(seconds)
	b := withSeconds.Convert(minutes).Layer("env", values{"read": "2"})
	if c := load(t, b).Value(); c.Read != 2*time.Minute {
		t.Fatalf("later converter: %v", c.Read)
	}
	if c := load(t, withSeconds.Layer("env", values{"read": "2"})).Value(); c.Read != 2*time.Second {
		t.Fatalf("earlier builder changed: %v", c.Read)
	}
	if base.convs != nil {
		t.Fatal("receiver changed")
	}
}

func TestBadConvertersAreReported(t *testing.T) {
	if _, err := New[timeouts]().Convert(NewConverter[time.Duration](nil, nil)).Schema(); err == nil {
		t.Fatal("converter without funcs accepted")
	}
	failing := NewConverter(func(any) (time.Duration, error) { return 0, errors.New("nope") },
		func(d time.Duration) (any, error) { return "", nil })
	_, err := New[timeouts]().Convert(failing).Layer("env", values{"read": "1"}).Load(t.Context())
	if le, ok := errors.AsType[*LayerError](err); !ok || le.Path != "read" || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("failing scan: %v", err)
	}
}

func TestAConverterTouchesOnlyFieldsOfItsType(t *testing.T) {
	type flags struct {
		On   bool
		Mode string
		Name string
		Port int
	}
	onOff := NewConverter(func(plain any) (bool, error) {
		switch fmt.Sprint(plain) {
		case "on", "true":
			return true, nil
		case "off", "false":
			return false, nil
		}
		return false, fmt.Errorf("want on or off, got %v", plain)
	}, func(b bool) (any, error) {
		if b {
			return "on", nil
		}
		return "off", nil
	})
	upper := NewConverter(func(plain any) (string, error) {
		return strings.ToUpper(fmt.Sprint(plain)), nil
	}, func(s string) (any, error) { return s, nil })
	d := &doc{}
	r := load(t, New[flags]().Convert(onOff, upper).Layer("f", values{"on": true, "mode": true, "name": "x", "port": "80"}).Layer("user", d, Writable()))
	if c := r.Value(); c != (flags{true, "TRUE", "X", 80}) {
		t.Fatalf("got %+v", c)
	}
	if err := r.Set("user", &Fields[flags]().Name, "y"); err != nil {
		t.Fatal(err)
	}
}

func TestAValueFuncMayReturnAnyPlainShape(t *testing.T) {
	for _, value := range []func(time.Duration) (any, error){
		func(d time.Duration) (any, error) { return d, nil },
		func(d time.Duration) (any, error) { return &d, nil },
		func(d time.Duration) (any, error) { return []time.Duration{d}, nil },
	} {
		cv := NewConverter(func(any) (time.Duration, error) { return 0, nil }, value)
		s, err := New[timeouts]().Convert(cv).Defaults(timeouts{Read: time.Second}).Schema()
		if err != nil {
			t.Fatal(err)
		}
		if k, _ := s.Key("read"); k.DefaultText() != "1s" {
			t.Fatalf("default %#v", k.Default)
		}
	}
}

func TestAConverterMayBeForAPointerType(t *testing.T) {
	type remote struct{ Up *url.URL }
	urls := NewConverter(func(plain any) (*url.URL, error) { return url.Parse(fmt.Sprint(plain)) },
		func(u *url.URL) (any, error) { return u.String(), nil })
	b := New[remote]().Convert(urls)
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := s.Key("up"); !ok || len(s.Keys()) != 1 || k.IsBool() {
		t.Fatalf("keys %v", s.Keys())
	}
	if c := load(t, b.Layer("env", values{"up": "https://x"})).Value(); c.Up == nil || c.Up.Host != "x" {
		t.Fatalf("got %+v", c)
	}
}

func TestConvertedStructsWorkInMapsPointersPeekAndExplain(t *testing.T) {
	type shapes struct {
		At    point
		Named map[string]point
		Ptr   *point
		Key   point `cfg:",secret"`
	}
	sh := Fields[shapes]()
	calls := 0
	counting := NewConverter(func(plain any) (point, error) {
		calls++
		return scanPoint(plain)
	}, func(p point) (any, error) { return fmt.Sprintf("%d,%d", p.X, p.Y), nil })
	b := New[shapes]().Convert(counting).Layer("env", values{
		"at": "7,8", "named": map[string]any{"a": "3,4"}, "ptr": "1,1", "key": "9,9",
	})
	v, origin, err := b.Peek(t.Context(), &sh.Named)
	if err != nil || origin != "env" || v["a"] != (point{3, 4}) {
		t.Fatalf("peek %v %q %v", v, origin, err)
	}
	r := load(t, b)
	if c := r.Value(); c.At != (point{7, 8}) || c.Ptr == nil || *c.Ptr != (point{1, 1}) {
		t.Fatalf("got %+v", c)
	}
	want := []Entry{{"at", "7,8", "env"}, {"named", "a=3,4", "env"}, {"ptr", "1,1", "env"}, {"key", Redacted, "env"}}
	if got := r.Entries(); !slices.Equal(got, want) {
		t.Fatalf("entries %v", got)
	}
	calls = 0
	load(t, New[shapes]().Convert(counting).Layer("env", values{"at": nil}))
	if calls != 0 {
		t.Fatalf("scan called %d times for nil", calls)
	}
}

func TestADefinitionInsideAConvertedStructSaysSo(t *testing.T) {
	type span struct{ From, To int }
	type window struct{ Span *span }
	spans := NewConverter(func(any) (span, error) { return span{}, nil },
		func(s span) (any, error) { return fmt.Sprint(s.From, "-", s.To), nil })
	W := Fields[window]()
	def := Field(&W.Span.From).Usage("start")
	_, err := New[window]().Convert(spans).Define(def).Schema()
	if err == nil || !strings.Contains(err.Error(), "inside cfg.window.Span, which is read as one value") {
		t.Fatalf("got %v", err)
	}
	if _, err := New[window]().Define(def).Schema(); err != nil {
		t.Fatalf("without the converter: %v", err)
	}
	S := Fields[span]()
	_, err = New[window]().Convert(spans).Define(Field(&S.From).Usage("start")).Schema()
	if err == nil || !strings.Contains(err.Error(), "inside a cfg.span, which is read as one value") {
		t.Fatalf("a definition from the converted type's own handle: %v", err)
	}
	_, err = New[canvas]().Convert(spans).Define(def).Schema()
	if err == nil || !strings.Contains(err.Error(), "matches no field") {
		t.Fatalf("a definition for a type not in the config: %v", err)
	}
}

func TestTypeNameNamesConvertedAndListTypes(t *testing.T) {
	type level int
	type secs int64
	type toggle bool
	type again int
	type types struct {
		Name    string
		Port    *int
		On      bool
		Wait    time.Duration
		Tags    []string
		Nums    []int
		Waits   []time.Duration
		Flags   []bool
		Links   []url.URL
		Env     map[string]string
		URL     url.URL
		Level   level
		Levels  []level
		Addr    netip.Addr
		Wait2   secs
		Steps   []secs
		Ptr     *secs
		PtrURL  []*url.URL
		Toggle  toggle
		Toggles []toggle
		Ranges  []int64
		Hosts   []byte
		Again   again
	}
	// no list form: a list is values, not urls
	urls := NewConverter(func(any) (url.URL, error) { return url.URL{}, nil },
		func(u url.URL) (any, error) { return u.String(), nil }).Named("url", "")
	levels := NewConverter(func(any) (level, error) { return 0, nil },
		func(l level) (any, error) { return int64(l), nil })
	toggles := NewConverter(func(any) (toggle, error) { return false, nil },
		func(b toggle) (any, error) { return bool(b), nil }).Named("on|off", "switches")
	ranges := NewConverter(func(any) ([]int64, error) { return nil, nil },
		func(r []int64) (any, error) { return nil, nil }).Named("range", "ranges")
	// a later converter for the same type wins, and its name with it
	agains := NewConverter(func(any) (again, error) { return 0, nil },
		func(a again) (any, error) { return int64(a), nil })
	named := NewConverter(func(any) (secs, error) { return 0, nil },
		func(s secs) (any, error) { return int64(s), nil }).Named("second", "seconds")
	s, err := New[types]().Convert(urls, levels, named, toggles, ranges, agains.Named("twice", "twices"), agains).Schema()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"name": "string", "port": "int", "on": "bool", "wait": "duration",
		"tags": "strings", "nums": "ints", "waits": "durations", "flags": "bools",
		"links": "values", "env": "key=value", "url": "url", "level": "value",
		"levels": "values", "addr": "value", "wait2": "second",
		"ptr": "second", "toggles": "switches", "ptr_url": "values", "toggle": "on|off", "ranges": "range",
		"hosts": "value", "again": "value", "steps": "seconds",
	}
	for _, k := range s.Keys() {
		if got := k.TypeName(); got != want[k.Path] {
			t.Errorf("%s: got %q, want %q", k.Path, got, want[k.Path])
		}
	}
	elems := map[string]string{
		"nums": "int", "flags": "bool", "links": "url", "steps": "second", "name": "string",
		"env": "key=value", "ptr_url": "url", "toggles": "on|off", "levels": "value",
	}
	for path, want := range elems {
		if k, _ := s.Key(path); k.ElemTypeName() != want {
			t.Errorf("%s: element %q, want %q", path, k.ElemTypeName(), want)
		}
	}
}
