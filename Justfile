binary := "isobump"

tag := `git describe --abbrev=0 --tags 2>/dev/null || echo unknown`
commit := `git rev-parse HEAD 2>/dev/null || echo unknown`
build_date := `date -u +%Y-%m-%dT%H:%M:%SZ`
ldflags := "-s -w -X github.com/depado/isobump/internal/version.Version=" + tag + " -X github.com/depado/isobump/internal/version.Build=" + commit + " -X github.com/depado/isobump/internal/version.BuildDate=" + build_date

default:
    @just --list

build:
    go build -ldflags "{{ldflags}}" -o {{binary}} .

test:
    go test -race ./...

vet:
    go vet ./...

fmt:
    gofmt -w .

fmt-check:
    test -z "$(gofmt -l .)"

check: fmt-check vet test

install:
    go install -ldflags "{{ldflags}}" .

clean:
    rm -f {{binary}}
