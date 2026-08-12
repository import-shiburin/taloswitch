BINARY  := taloswitch
PREFIX  ?= $(HOME)/.local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/import-shiburin/taloswitch/cmd.version=$(VERSION)

.PHONY: build test vet install clean

build:
	go build -ldflags '$(LDFLAGS)' -o bin/$(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

install: build
	install -d $(PREFIX)/bin
	install -m 0755 bin/$(BINARY) $(PREFIX)/bin/$(BINARY)
	@echo "Installed to $(PREFIX)/bin/$(BINARY)"
	@echo "Add to your shell rc:  eval \"\$$($(PREFIX)/bin/$(BINARY) init zsh)\""

clean:
	rm -rf bin
