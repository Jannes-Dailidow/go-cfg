// Package cfgfile is the file layer for go-cfg, with a pluggable [Parser] per
// format:
//
//	b.Layer("user", cfgfile.New(path, cfgyaml.Parser), cfg.Writable())
//	b.Layer("local", cfgfile.Auto("app.json", cfgjson.Parser, cfgyaml.Parser).Required())
//
// [SystemDir], [UserDir] and [InDir] build the usual paths. A parser that is also a
// [Patcher] edits a file in place when it is saved.
package cfgfile
