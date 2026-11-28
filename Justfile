binary := "isobump"

default:
    @just --list

build:
    go build -o {{binary}} .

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
    go install .

clean:
    rm -f {{binary}}
