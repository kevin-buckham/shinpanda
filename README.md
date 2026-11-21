# Shinpanda

An offline-first kendo tournament system. Every court runs its own copy, results merge over the local network or by USB stick, and TVs show live court status. It also runs a club practice day on one laptop: type names, add a round robin or a red/white team match, and score.

It ships as one signed executable per OS that opens in the browser already on the laptop: nothing to install.

Status: early development. The first release targets a single-laptop club session (Phase 2 in the design).

- Design: [docs/DESIGN.md](docs/DESIGN.md)
- Licence: [Apache-2.0](LICENSE)

## Development

Requires Go 1.27 or newer. Optional: [golangci-lint](https://golangci-lint.run) v2.

```sh
go test ./...
golangci-lint run
```
