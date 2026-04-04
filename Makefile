.PHONY: build test vet e2e clean

build:
	go build -o bin/herd ./cmd/herd

test:
	go test ./...

vet:
	go vet ./...

e2e: build
	HERD_BIN=./bin/herd ./test/e2e/e2e.sh

clean:
	rm -rf bin/
