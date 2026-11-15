# Client Outreach Bot

A personal outreach bot for a solo web and mobile developer, run as a single Go program on the owner's Mac.
It finds potential clients, drafts and sends cold email, reads replies, and records every action for a local dashboard.
Every outbound message passes through one safety guard, and the dashboard listens on loopback only.

## Build and run

Requires the Go version named in `go.mod`.

```bash
make build                # writes bin/outreach
bin/outreach version
make run                  # serves with OUTREACH_DATA_DIR=./.data
make verify               # gofmt check, go vet, go test -race, go build
```

By default the data directory is `~/Library/Application Support/Outreach` and the dashboard listens on `127.0.0.1:7878`. Override them with `OUTREACH_DATA_DIR` and `OUTREACH_ADDR`, which must be a loopback address. Secrets live in `secrets.env` in the data directory, with mode `0600`.

## Documents

- [Product requirements](docs/PRD.md)
- [Architecture](docs/architecture.md)
- [Agent and contributor guide](AGENTS.md)
