VERSION := $(shell git describe --always --dirty)

.PHONY: verify build run image

verify:
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go test -race -timeout 20m ./...
	go build ./...

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/outreach ./cmd/outreach

run:
	OUTREACH_DATA_DIR=./.data go run ./cmd/outreach serve

image:
	docker build --build-arg VERSION=$(VERSION) -t outreach:dev .
