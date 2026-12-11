VERSION := $(shell git describe --always --dirty)

.PHONY: verify lint build run image

lint:
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go build ./...
	GOOS=darwin GOARCH=arm64 go build ./...

verify: lint
	go test -race -timeout 20m ./...

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/outreach ./cmd/outreach

run:
	OUTREACH_DATA_DIR=./.data go run ./cmd/outreach serve

image:
	docker build --build-arg VERSION=$(VERSION) -t outreach:dev .
