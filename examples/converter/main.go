// Command converter changes how types read: every time.Duration takes a bare
// number as seconds, and url.URL, which has no text methods, reads from text.
//
//	cd examples/converter
//	go run .                       # timeout: 30 in app.json is 30s, not 30ns
//	go run . -timeout 90           # flags too: 1m30s
//	APP_RETRY=1,2,1m go run .      # list elements are converted one by one
//	go run . -upstream ://bad      # rejected while parsing
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"time"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
)

type Config struct {
	Timeout  time.Duration   `help:"request timeout, in seconds or like 1m30s"`
	Retry    []time.Duration `help:"waits between retries"`
	Upstream *url.URL        `help:"where requests go"`
}

// seconds reads a number as seconds, and text as time.ParseDuration does.
var seconds = cfg.NewConverter(func(plain any) (time.Duration, error) {
	switch v := plain.(type) {
	case int64: // a number in a file
		return time.Duration(v) * time.Second, nil
	case string: // env and flags: "30" or "1m30s"
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return time.Duration(n) * time.Second, nil
		}
		return time.ParseDuration(v)
	}
	return 0, fmt.Errorf("want seconds or a duration, got %T", plain)
}, func(d time.Duration) (any, error) {
	return d.String(), nil
}).Named("seconds", "seconds")

// urls reads a URL from text; the pointer field gets it through the element type.
var urls = cfg.NewConverter(func(plain any) (url.URL, error) {
	s, ok := plain.(string)
	if !ok {
		return url.URL{}, fmt.Errorf("want a URL, got %T", plain)
	}
	u, err := url.Parse(s)
	if err != nil {
		return url.URL{}, err
	}
	return *u, nil
}, func(u url.URL) (any, error) {
	return u.String(), nil
}).Named("url", "urls")

func main() {
	b := cfg.New[Config]().
		Convert(seconds, urls).
		Defaults(Config{Timeout: 10 * time.Second}).
		Layer("file", cfgfile.New("app.json", cfgjson.Parser)).
		Layer("env", cfgenv.New("APP"))

	s, err := b.Schema()
	if err != nil {
		log.Fatal(err)
	}
	if err := cfgflag.Define(flag.CommandLine, s); err != nil {
		log.Fatal(err)
	}
	flag.Usage = func() { cfgflag.PrintDefaults(flag.CommandLine) }
	flag.Parse()

	r, err := b.Layer("flags", cfgflag.New(flag.CommandLine)).Load(context.Background())
	if r == nil {
		log.Fatal(err)
	}
	if err != nil {
		log.Printf("warning: %v", err)
	}
	c := r.Value()
	fmt.Printf("timeout %v, retry %v\n", c.Timeout, c.Retry)
	if c.Upstream != nil {
		fmt.Printf("upstream host %s\n", c.Upstream.Host)
	}
	fmt.Println()
	_ = r.Explain(os.Stdout)
}
