PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin

.PHONY: build install test check validate

build:
	CGO_ENABLED=0 go build -ldflags='-s -w' -o wok .

install: build
	install -m 0755 wok $(DESTDIR)$(BINDIR)/wok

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
