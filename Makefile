BINARY  := lgtmviewer
PREFIX  ?= $(HOME)/.local
BINDIR  ?= $(PREFIX)/bin
GO      ?= go
GOFLAGS ?= -trimpath
LDFLAGS ?= -s -w

SOURCES := $(wildcard *.go) $(wildcard assets/*) go.mod go.sum

.PHONY: all build install uninstall test clean

all: build

build: $(BINARY)

$(BINARY): $(SOURCES)
	$(GO) build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $@ .

install: $(BINARY)
	install -d $(DESTDIR)$(BINDIR)
	install -m 0755 $(BINARY) $(DESTDIR)$(BINDIR)/$(BINARY)

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/$(BINARY)

test:
	$(GO) test ./...

clean:
	rm -f $(BINARY)
