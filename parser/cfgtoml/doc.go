// Package cfgtoml is the TOML parser for the go-cfg file layer:
//
//	b.Layer("system", cfgfile.New("config.toml", cfgtoml.Parser))
//
// A writable TOML layer is rewritten whole on save, which drops its comments. Use
// YAML for files people edit by hand and the program writes to.
package cfgtoml
