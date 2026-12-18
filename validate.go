package cfg

import (
	"errors"
	"fmt"
)

// ErrRequired is wrapped for a required field no layer set.
var ErrRequired = errors.New("cfg: required field not set")

// Validator is a config type that checks itself after every load, for rules that
// span fields. Value and pointer receivers both work.
type Validator interface {
	Validate() error
}

// check runs the checks Load does after merging. The caller owns r.
func (r *Result[T]) check() []error {
	var errs []error
	for _, k := range r.schema.keys {
		if k.Required && r.origin[k.Path] == "" {
			errs = append(errs, fmt.Errorf("%w: %s", ErrRequired, k.Path))
		}
	}
	if v, ok := any(&r.value).(Validator); ok {
		if err := v.Validate(); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}
