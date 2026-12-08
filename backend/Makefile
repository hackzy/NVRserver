BINARY := nvr-server
VERSION := 2.5.0
LDFLAGS := -s -w
GO ?= go

.PHONY: build run test vet linux-amd64 linux-arm64 docker clean

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/nvr-server

run: build
	./bin/$(BINARY) -config config.yaml

test:
	$(GO) test ./... -count=1

vet:
	$(GO) vet ./...

linux-amd64:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY)-linux-amd64 ./cmd/nvr-server

linux-arm64:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY)-linux-arm64 ./cmd/nvr-server

docker:
	docker build -t nvr-nas:$(VERSION) .

clean:
	rm -rf bin