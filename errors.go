package cfg

import "fmt"

// LayerError is a problem with one layer: a layer that failed to load, like a file
// that does not parse or an env layer whose names clash, a value no write could
// store, or a value that does not fit its field. Load reports it and goes on with
// the other layers and values.
type LayerError struct {
	// Layer is the name of the layer.
	Layer string
	// Path is the field path, empty when the whole layer failed.
	Path string
	Err  error
}

// [LayerError] implements [error]
var _ error = (*LayerError)(nil)

func (e *LayerError) Error() string {
	name := e.Layer
	if name == "" {
		name = "(unnamed)"
	}
	if e.Path == "" {
		return fmt.Sprintf("cfg: layer %s: %v", name, e.Err)
	}
	return fmt.Sprintf("cfg: layer %s: %s: %v", name, e.Path, e.Err)
}

func (e *LayerError) Unwrap() error {
	return e.Err
}
