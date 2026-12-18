module github.com/jannes-dailidow/go-cfg/examples

go 1.27.0

require (
	github.com/alecthomas/kong v1.17.0
	github.com/jannes-dailidow/go-cfg v0.0.0
	github.com/jannes-dailidow/go-cfg/layer/cfgkong v0.0.0
	github.com/jannes-dailidow/go-cfg/layer/cfgpflag v0.0.0
	github.com/jannes-dailidow/go-cfg/layer/cfgurfave v0.0.0
	github.com/jannes-dailidow/go-cfg/parser/cfgyaml v0.0.0
	github.com/spf13/cobra v1.10.2
	github.com/urfave/cli/v3 v3.15.2
)

require (
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/spf13/pflag v1.1.0 // indirect
	go.yaml.in/yaml/v4 v4.0.0 // indirect
)

replace (
	github.com/jannes-dailidow/go-cfg => ../
	github.com/jannes-dailidow/go-cfg/layer/cfgkong => ../layer/cfgkong
	github.com/jannes-dailidow/go-cfg/layer/cfgpflag => ../layer/cfgpflag
	github.com/jannes-dailidow/go-cfg/layer/cfgurfave => ../layer/cfgurfave
	github.com/jannes-dailidow/go-cfg/parser/cfgyaml => ../parser/cfgyaml
)
