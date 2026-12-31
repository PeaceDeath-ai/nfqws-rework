GO ?= go
GOOS ?= linux
GOARCH ?= arm64
VERSION ?= dev
OUT ?= dist/nfqws-rework-$(GOOS)-$(GOARCH)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build test vet lint clean windows

all: test build

build:
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT) ./cmd/nfqws-rework

windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/nfqws-rework.exe ./cmd/nfqws-rework

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

clean:
	rm -rf dist data
