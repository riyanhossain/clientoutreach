VERSION := $(shell git describe --always --dirty)
PATTERN := .

.PHONY: verify lint test-unit test-e2e build run image

lint:
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go build ./...
	GOOS=darwin GOARCH=arm64 go build ./...

test-unit:
	go test -race -timeout 20m $$(go list ./... | grep -v '/internal/e2e$$')

test-e2e:
	go test -race -timeout 20m ./internal/e2e/... -run "$(PATTERN)"

verify: lint test-unit test-e2e

build:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/outreach ./cmd/outreach

run:
	OUTREACH_DATA_DIR=./.data go run ./cmd/outreach serve

image:
	docker build --build-arg VERSION=$(VERSION) -t outreach:dev .
