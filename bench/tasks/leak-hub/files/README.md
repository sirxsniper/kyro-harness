# status

The status page: `POST /publish` sends a line to everybody who has `/events` open.

    go run . -addr 127.0.0.1:3222
    go test ./...

How messages travel: [docs/hub.md](docs/hub.md).
