# TARGET: linux-x64 linux-arm64 macos-x64 macos-arm64 windows-x64
TARGET  ?= linux-x64
VERSION ?= v$(shell cat VERSION)

GOOS   := $(patsubst macos,darwin,$(word 1,$(subst -, ,$(TARGET))))
GOARCH := $(patsubst x64,amd64,$(word 2,$(subst -, ,$(TARGET))))
EXE    := $(if $(filter windows,$(GOOS)),.exe,)
OUT    ?= minibird$(EXE)

.PHONY: build runtime test clean

# The runtime is per target: "make runtime" when switching targets.
build: runtime/runtime.tar.zst
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath \
		-ldflags "-s -w -X main.version=$(VERSION)" -o $(OUT) .

runtime/runtime.tar.zst:
	scripts/fetch-runtime.sh $(TARGET)

runtime:
	scripts/fetch-runtime.sh $(TARGET)

test: build
	go vet ./...
	tests/e2e.sh ./$(OUT)

clean:
	rm -rf build minibird minibird.exe runtime/runtime.tar.zst runtime/runtime.tar.zst.sha256 runtime/VERSION
