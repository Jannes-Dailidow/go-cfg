set windows-shell := ["pwsh", "-NoLogo", "-NoProfile", "-Command"]

modules := ". parser/cfgyaml parser/cfgtoml layer/cfgpflag layer/cfgurfave layer/cfgkong examples"
# the modules that are published apart from the core
adapters := "parser/cfgyaml parser/cfgtoml layer/cfgpflag layer/cfgurfave layer/cfgkong"
core := "github.com/jannes-dailidow/go-cfg"

default:
    @just --list

fmt:
    gofmt -s -w .

fix:
    go fix ./...

vet:
    go vet -composites=false ./...

test *args:
    go test ./... {{args}}

tidy:
    go mod tidy

# run a recipe in every module that exists
[windows]
all recipe:
    foreach ($m in '{{modules}}'.Split(' ')) { if (Test-Path $m/go.mod) { just -f '{{justfile()}}' -d $m {{recipe}}; if (-not $?) { exit 1 } } }

[unix]
all recipe:
    for m in {{modules}}; do if [ -f "$m/go.mod" ]; then just -f '{{justfile()}}' -d "$m" {{recipe}} || exit 1; fi; done

lint:
    go run honnef.co/go/tools/cmd/staticcheck@latest ./...

# what to run before a commit
check: fmt fix vet test

# a go.work over every module, so the adapters build against this checkout
[windows]
work:
    if (-not (Test-Path go.work)) { go work init }; go work use {{modules}}

[unix]
work:
    [ -f go.work ] || go work init; go work use {{modules}}

# point every adapter at a tagged core, once that tag is public
[windows]
pin version:
    foreach ($m in '{{adapters}}'.Split(' ')) { Push-Location $m; go mod edit '-dropreplace={{core}}' '-require={{core}}@{{version}}'; $ok = $?; if ($ok) { $env:GOWORK = 'off'; go mod tidy; $ok = $? }; Pop-Location; if (-not $ok) { exit 1 } }; Push-Location examples; $env:GOWORK = 'off'; go mod tidy; $ok = $?; Pop-Location; if (-not $ok) { exit 1 }

[unix]
pin version:
    for m in {{adapters}}; do (cd "$m" && go mod edit -dropreplace={{core}} -require={{core}}@{{version}} && GOWORK=off go mod tidy) || exit 1; done; cd examples && GOWORK=off go mod tidy
