// Package cfgyaml is the YAML parser for the go-cfg file layer:
//
//	b.Layer("user", cfgfile.New("config.yaml", cfgyaml.Parser), cfg.Writable())
//
// Writing a layer edits the file in place: comments, key order, indent, sequence
// style and line endings stay as they were, and only the keys that changed change.
package cfgyaml
