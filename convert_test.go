package cfg

import (
	"net/netip"
	"reflect"
	"testing"
	"time"
)

type level string

func (l *level) UnmarshalText(b []byte) error {
	*l = level("lvl:" + string(b))
	return nil
}

func (l level) MarshalText() ([]byte, error) {
	return []byte(l), nil
}

func assigned[V any](t *testing.T, plain any) V {
	t.Helper()
	var v V
	if err := converters(nil).assign(reflect.ValueOf(&v).Elem(), plain); err != nil {
		t.Fatalf("assign %T from %#v: %v", v, plain, err)
	}
	return v
}

func failsAssign[V any](t *testing.T, plain any) {
	t.Helper()
	var v V
	if err := converters(nil).assign(reflect.ValueOf(&v).Elem(), plain); err == nil {
		t.Fatalf("assign %T from %#v: no error, got %v", v, plain, v)
	}
}

func TestAssignTakesStringsFromEnvAndFlags(t *testing.T) {
	if got := assigned[int](t, " 42 "); got != 42 {
		t.Error(got)
	}
	if got := assigned[int](t, "0x10"); got != 16 {
		t.Error(got)
	}
	if got := assigned[uint8](t, "255"); got != 255 {
		t.Error(got)
	}
	if got := assigned[float32](t, "1.5"); got != 1.5 {
		t.Error(got)
	}
	if got := assigned[bool](t, "true"); !got {
		t.Error(got)
	}
	if got := assigned[time.Duration](t, "1m30s"); got != 90*time.Second {
		t.Error(got)
	}
	if got := assigned[[]int](t, "1, 2,3"); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Error(got)
	}
	if got := assigned[[]string](t, ""); got == nil || len(got) != 0 {
		t.Errorf("empty list: %#v", got)
	}
	if got := assigned[map[string]int](t, "a=1, b=2"); !reflect.DeepEqual(got, map[string]int{"a": 1, "b": 2}) {
		t.Error(got)
	}
	if got := assigned[[]byte](t, "raw"); string(got) != "raw" {
		t.Error(got)
	}
	if got := assigned[netip.Addr](t, "10.0.0.1"); got != netip.MustParseAddr("10.0.0.1") {
		t.Error(got)
	}
	if got := assigned[level](t, "x"); got != "lvl:x" {
		t.Error(got)
	}
}

func TestAssignTakesDecodedValues(t *testing.T) {
	if got := assigned[int16](t, int64(-3)); got != -3 {
		t.Error(got)
	}
	if got := assigned[int](t, 3.0); got != 3 {
		t.Error(got)
	}
	if got := assigned[uint](t, int64(7)); got != 7 {
		t.Error(got)
	}
	if got := assigned[string](t, int64(1)); got != "1" {
		t.Errorf("number to string: %q", got)
	}
	if got := assigned[time.Duration](t, int64(5)); got != 5 {
		t.Error(got)
	}
	if got := assigned[[]string](t, []any{"a", "b"}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Error(got)
	}
	if got := assigned[map[string][]int](t, map[string]any{"a": []any{int64(1)}}); !reflect.DeepEqual(got, map[string][]int{"a": {1}}) {
		t.Error(got)
	}
	now := time.Now()
	if got := assigned[time.Time](t, now); !got.Equal(now) {
		t.Error(got)
	}
	if got := assigned[any](t, []any{1}); !reflect.DeepEqual(got, []any{1}) {
		t.Error(got)
	}
}

func TestAssignPointersAndNil(t *testing.T) {
	p := assigned[*string](t, "x")
	if p == nil || *p != "x" {
		t.Fatalf("pointer %v", p)
	}
	if got := assigned[*int](t, nil); got != nil {
		t.Fatalf("nil pointer %v", got)
	}
	if got := assigned[int](t, nil); got != 0 {
		t.Fatalf("nil int %v", got)
	}
}

func TestAssignRejectsWhatDoesNotFit(t *testing.T) {
	failsAssign[int](t, "x")
	failsAssign[int8](t, int64(300))
	failsAssign[int](t, 1.5)
	failsAssign[uint](t, int64(-1))
	failsAssign[uint8](t, "256")
	failsAssign[bool](t, "maybe")
	failsAssign[bool](t, int64(1))
	failsAssign[string](t, []any{"a"})
	failsAssign[[]int](t, []any{"x"})
	failsAssign[map[string]int](t, "a")
	failsAssign[time.Duration](t, "soon")
	failsAssign[float32](t, 1e300)
}

func TestToPlainIsWhatAssignTakesBack(t *testing.T) {
	type sample struct {
		D   time.Duration
		A   netip.Addr
		L   level
		P   *int
		N   *int
		U   uint16
		F   float32
		S   []string
		M   map[string]bool
		B   []byte
		Any any
	}
	seven := 7
	in := sample{time.Second, netip.MustParseAddr("::1"), "q", &seven, nil, 9, 0.5, []string{"x"}, map[string]bool{"k": true}, []byte("b"), int64(3)}
	v := reflect.ValueOf(&in).Elem()
	want := []any{"1s", "::1", "q", int64(7), nil, uint64(9), 0.5, []any{"x"}, map[string]any{"k": true}, "b", int64(3)}
	for i := range v.NumField() {
		got, err := converters(nil).toPlain(v.Field(i))
		if err != nil || !reflect.DeepEqual(got, want[i]) {
			t.Errorf("%s: got %#v, want %#v", v.Type().Field(i).Name, got, want[i])
		}
	}
}

func TestDisplayJoinsListsAndSortsMaps(t *testing.T) {
	if got := display([]any{"a", int64(1)}); got != "a,1" {
		t.Error(got)
	}
	if got := display(map[string]any{"b": 2, "a": 1}); got != "a=1,b=2" {
		t.Error(got)
	}
	if got := display(nil); got != "" {
		t.Error(got)
	}
}
