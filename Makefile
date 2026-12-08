BIN := dbuildi
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test install dist clean demo
build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) .
test:
	go vet ./... && go test ./...
install:
	go install -ldflags "$(LDFLAGS)" .
dist:
	./scripts/dist.sh $(VERSION)
demo: build
	./$(BIN) --no-growl < testdata/buildkit_ok.log
	-./$(BIN) --no-growl < testdata/buildkit_fail.log
clean:
	rm -rf dist $(BIN)
