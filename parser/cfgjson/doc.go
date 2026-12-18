// Package cfgjson is the JSON parser for the go-cfg file layer, on
// encoding/json/v2:
//
//	cfgfile.New("app.json", cfgjson.Parser)
//	cfgfile.New("app.json", cfgjson.New(jsontext.WithIndent("\t")))
//
// Saving patches the file: key order and every untouched value stay as written.
package cfgjson
