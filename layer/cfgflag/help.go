package cfgflag

import (
	"cmp"
	"flag"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	cfg "github.com/jannes-dailidow/go-cfg"
)

// Help is the help text of a key's flag: its usage, then its choices if it has
// any.
func Help(k cfg.Key) string {
	if len(k.Choices) == 0 {
		return k.Usage
	}
	parts := make([]string, len(k.Choices))
	for i, c := range k.Choices {
		parts[i] = fmt.Sprint(c)
	}
	choices := "one of: " + strings.Join(parts, ", ")
	if k.Usage == "" {
		return choices
	}
	return k.Usage + " (" + choices + ")"
}

// PrintDefaults prints the flags of fs to its output like [flag.PrintDefaults],
// but a flag from [Define] shows once with its short name, the name of its type
// and its choices, with [Help] as its text. Set it as the usage:
//
//	fs.Usage = func() { cfgflag.PrintDefaults(fs) }
func PrintDefaults(fs *flag.FlagSet) {
	names := map[*Value][]string{}
	fs.VisitAll(func(fl *flag.Flag) {
		if v, ok := fl.Value.(*Value); ok {
			names[v] = append(names[v], fl.Name)
		}
	})
	fs.VisitAll(func(fl *flag.Flag) {
		v, ok := fl.Value.(*Value)
		if !ok {
			std := flag.NewFlagSet("", flag.ContinueOnError)
			std.SetOutput(fs.Output())
			std.Var(fl.Value, fl.Name, fl.Usage)
			std.Lookup(fl.Name).DefValue = fl.DefValue
			std.PrintDefaults()
			return
		}
		ns := names[v]
		slices.SortStableFunc(ns, func(a, b string) int {
			return cmp.Compare(utf8.RuneCountInString(a), utf8.RuneCountInString(b))
		})
		if fl.Name != ns[len(ns)-1] {
			return
		}
		fmt.Fprint(fs.Output(), usageOf(v.key, ns))
	})
}

func usageOf(k cfg.Key, names []string) string {
	var b strings.Builder
	b.WriteString("  -" + strings.Join(names, ", -"))
	typ := k.TypeName()
	if !k.IsBool() {
		b.WriteString(" " + typ)
	}
	b.WriteString("\n")
	var text []string
	if h := Help(k); h != "" {
		text = append(text, strings.ReplaceAll(h, "\n", "\n    \t"))
	}
	if d := k.DefaultText(); !isZero(typ, d) {
		if typ == "string" {
			d = fmt.Sprintf("%q", d)
		}
		text = append(text, "(default "+d+")")
	}
	if len(text) > 0 {
		b.WriteString("    \t" + strings.Join(text, " ") + "\n")
	}
	return b.String()
}

func isZero(typ, def string) bool {
	switch typ {
	case "bool":
		return def == "" || def == "false"
	case "duration":
		return def == "" || def == "0s"
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64",
		"float32", "float64":
		return def == "" || def == "0"
	}
	return def == ""
}
