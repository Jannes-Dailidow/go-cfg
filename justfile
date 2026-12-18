set windows-shell := ["pwsh", "-NoLogo", "-NoProfile", "-Command"]

modules := ". parser/cfgyaml parser/cfgtoml layer/cfgpflag layer/cfgurfave layer/cfgkong examples"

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

# what to run before a commit
check: fmt fix vet test
