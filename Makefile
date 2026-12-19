.PHONY: build test check validate

build:
	CGO_ENABLED=0 go build -ldflags='-s -w' -o wok .

test:
	go test ./...

check:
	test -z "$$(gofmt -l .)"
	go test -race ./...
	go vet ./...
	go mod tidy -diff

validate:
	go run . validate
	go run . shell init bash | bash -n
