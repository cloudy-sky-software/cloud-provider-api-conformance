.PHONY: ensure build test
ensure:
	go mod tidy && go mod download

build:
	go build -o dist/conformance .

test:
	go test ./...
