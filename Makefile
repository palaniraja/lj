GO ?= go
HOST_OS := $(shell uname -s)
PREFIX ?= $(if $(filter Linux,$(HOST_OS)),/usr,$(HOME)/.local)
BINDIR ?= $(PREFIX)/bin
GIT_VERSION := $(shell git describe --tags --long --abbrev=8 --match 'v[0-9]*' 2>/dev/null || printf 'v0.0.0-%s-g%s' "$$(git rev-list --count HEAD 2>/dev/null || printf 0)" "$$(git rev-parse --short=8 HEAD 2>/dev/null || printf 00000000)")
CHANGE_ID := $(shell head=$$(git rev-parse HEAD 2>/dev/null) && jj --ignore-working-copy log --no-graph -r "commit_id($$head)" -T 'change_id.shortest(4)' 2>/dev/null)
VERSION := $(if $(CHANGE_ID),$(patsubst %-$(lastword $(subst -, ,$(GIT_VERSION))),%-$(CHANGE_ID),$(GIT_VERSION)),$(GIT_VERSION))$(shell test -z "$$(jj diff --summary 2>/dev/null || git status --porcelain 2>/dev/null)" || printf -- '-dirty')
TARGET := ./cmd/lj
DARWIN_ARCH := $(shell $(GO) env GOHOSTARCH)
BUILD_FLAGS := -trimpath -buildvcs=false
RELEASE_FLAGS := -ldflags='-s -w -X main.version=$(VERSION)'

.PHONY: build run test race vet check clean release install FORCE
build:
	$(GO) build $(BUILD_FLAGS) -ldflags='-X main.version=$(VERSION)' -o bin/lj $(TARGET)

run: build
	./bin/lj

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

check: test race vet

release: check dist/lj-darwin-arm64 dist/lj-darwin-amd64

dist/lj-darwin-%: FORCE
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=$* $(GO) build $(BUILD_FLAGS) $(RELEASE_FLAGS) -o $@ $(TARGET)

ifeq ($(HOST_OS),Linux)
install: build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 755 bin/lj "$(DESTDIR)$(BINDIR)/lj"
else
install: dist/lj-darwin-$(DARWIN_ARCH)
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 755 "$<" "$(DESTDIR)$(BINDIR)/lj"
endif

clean:
	rm -f bin/lj dist/lj-darwin-arm64 dist/lj-darwin-amd64

FORCE:
