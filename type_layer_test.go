package cfg

import (
	"context"
)

// values is a read-only layer of flat values by path.
type values map[string]any

// [values] implements [Layer]
var _ Layer = values{}

func (v values) Load(context.Context, *Schema) (map[string]any, error) {
	return Unflatten(v), nil
}

// doc is a layer over a nested document that saves into it, or fails with err.
type doc struct {
	tree  map[string]any
	err   error
	loads int
}

// [doc] implements [Saver]
var _ Saver = (*doc)(nil)

func (d *doc) Load(context.Context, *Schema) (map[string]any, error) {
	d.loads++
	return d.tree, d.err
}

func (d *doc) Save(_ context.Context, c Changes) error {
	if d.err != nil {
		return d.err
	}
	if d.tree == nil {
		d.tree = map[string]any{}
	}
	ApplyChanges(d.tree, c)
	return nil
}
