package cfgjson

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"slices"
	"strconv"

	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
)

// Parser is the JSON parser with the default options: a new file is indented with
// two spaces and its keys are sorted.
var Parser = New()

// New returns a JSON parser, for ".json" files. The options go to encoding/json/v2
// and win over the defaults, so jsontext.WithIndent("\t") indents with tabs and
// jsontext.Multiline(false) writes one line. Whole numbers decode to int64, others
// to float64. A patched file keeps its own layout instead.
func New(opts ...json.Options) cfgfile.Parser {
	defaults := []json.Options{json.Deterministic(true), jsontext.WithIndent("  ")}
	return parser{append(defaults, opts...)}
}

type parser struct {
	opts []json.Options
}

// [parser] implements [cfgfile.Parser]
var _ cfgfile.Parser = parser{}

// [parser] implements [cfgfile.Patcher]
var _ cfgfile.Patcher = parser{}

func (parser) Extensions() []string {
	return []string{".json"}
}

func (p parser) Decode(data []byte) (map[string]any, error) {
	d := jsontext.NewDecoder(bytes.NewReader(data), p.opts...)
	if d.PeekKind() != '{' {
		if _, err := d.ReadToken(); err != nil {
			return nil, err
		}
		return nil, errNotObject
	}
	v, err := decode(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("data after the document")
	}
	return v.(map[string]any), nil
}

var errNotObject = errors.New("top level is not an object")

// decode reads one value as plain values.
func decode(d *jsontext.Decoder) (any, error) {
	switch d.PeekKind() {
	case '{':
		if _, err := d.ReadToken(); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for d.PeekKind() != '}' {
			tok, err := d.ReadToken()
			if err != nil {
				return nil, err
			}
			name := tok.String()
			v, err := decode(d)
			if err != nil {
				return nil, err
			}
			m[name] = v
		}
		_, err := d.ReadToken()
		return m, err
	case '[':
		if _, err := d.ReadToken(); err != nil {
			return nil, err
		}
		l := []any{}
		for d.PeekKind() != ']' {
			v, err := decode(d)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
		_, err := d.ReadToken()
		return l, err
	}
	tok, err := d.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case 'n':
		return nil, nil
	case 't', 'f':
		return tok.Bool(), nil
	case '"':
		return tok.String(), nil
	}
	if n, err := strconv.ParseInt(tok.String(), 10, 64); err == nil {
		return n, nil
	}
	f, err := tok.Float()
	return f, err
}

func (p parser) Encode(doc map[string]any) ([]byte, error) {
	b, err := json.Marshal(doc, p.opts...)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// optsWith is the parser's options with more after them, winning.
func (p parser) optsWith(more ...json.Options) []json.Options {
	return append(slices.Clip(p.opts), more...)
}
