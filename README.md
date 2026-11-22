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

## Run the laptop status window

```sh
go run ./cmd/shinpanda
```

On launch, Shinpanda opens a local status page and checks available RAM, free disk space and small durable writes. It saves a fictional live point and a paper correction in a temporary subdirectory of the data folder, reopens the database to verify the result, and removes the scratch directory. The page shows the measured times and any warnings.

Use **Turn off for future launches** on the status page, or set `"startup_check_enabled": false` in the JSON settings file shown there. A missing setting defaults to on. To choose the paths yourself or run without opening a browser:

```sh
go run ./cmd/shinpanda -data-dir ./tournament-data -config ./settings.json -no-browser
```

## Compare the UI drafts

Open [the design drafts](docs/design-drafts/index.html) from a local checkout in your browser to try three volunteer workflows and two court TV layouts with fictional bouts.
