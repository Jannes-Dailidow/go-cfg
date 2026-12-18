package cfg

import (
	"fmt"
)

// Scanner is a field type that sets itself from what a layer holds: a string,
// bool, int64, uint64, float64, []any or map[string]any. Env and flags give text,
// files whatever they decode to; nil sets the zero value without asking. It is
// asked before [encoding.TextUnmarshaler], and a struct that implements it is one
// value, not a section.
type Scanner interface {
	ScanCfg(plain any) error
}

// Valuer is a field type that says what a write stores, as a plain value: nil, a
// string, bool, number, list or string-keyed map of those. It is asked before
// [encoding.TextMarshaler]. Pair it with [Scanner] to read the value back.
type Valuer interface {
	CfgValue() (any, error)
}

// errNotFinite says that no format stores f.
func errNotFinite(f float64) error {
	return fmt.Errorf("cannot store %v", f)
}
