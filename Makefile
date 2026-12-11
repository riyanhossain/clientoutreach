VERSION := $(shell git describe --always --dirty)

.PHONY: verify lint build run image web web-check

lint:
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go build ./...
	GOOS=darwin GOARCH=arm64 go build ./...

verify: lint web-check
	go test -race -timeout 20m ./...

# The React app, built into web/dist for web/embed.go.
web:
	cd web && npm ci && npm run build

web-check:
	cd web && npm ci && npm run typecheck && npm test -- --run && npm run build

build: web
	go build -ldflags "-X main.version=$(VERSION)" -o bin/outreach ./cmd/outreach

run:
	OUTREACH_DATA_DIR=./.data go run ./cmd/outreach serve

image:
	docker build --build-arg VERSION=$(VERSION) -t outreach:dev .
