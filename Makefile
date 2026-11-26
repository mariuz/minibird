ARCH    ?= x64
VERSION ?= v$(shell cat VERSION)

.PHONY: build runtime test clean

build: runtime/runtime.tar.zst
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o minibird .

runtime/runtime.tar.zst:
	scripts/fetch-runtime.sh $(ARCH)

runtime:
	scripts/fetch-runtime.sh $(ARCH)

test: build
	go vet ./...
	tests/e2e.sh ./minibird

clean:
	rm -rf build minibird runtime/runtime.tar.zst runtime/runtime.tar.zst.sha256 runtime/VERSION
