package cfgtoml

import (
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/pelletier/go-toml/v2"
)

// Parser is the TOML parser, for ".toml" files. Saving rewrites the whole file, so
// comments are lost: no maintained TOML library edits a document in place.
var Parser cfgfile.Parser = parser{}

type parser struct{}

// [parser] implements [cfgfile.Parser]
var _ cfgfile.Parser = parser{}

func (parser) Extensions() []string {
	return []string{".toml"}
}

func (parser) Decode(data []byte) (map[string]any, error) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (parser) Encode(doc map[string]any) ([]byte, error) {
	return toml.Marshal(doc)
}
