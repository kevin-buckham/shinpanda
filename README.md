<img src="docs/design-drafts/branding/shinpanda.png" alt="Shinpanda referee panda holding red and white flags" width="144">

# Shinpanda

Shinpanda is an offline-first kendo tournament system in development. It is designed for the volunteers at each court who call the next pair, keep score and check the result against the official sheet.

The first release targets a club practice day on one laptop. A volunteer will be able to enter names, set up a round robin or a red/white team match, and keep score in the laptop’s browser.

## Planned workflows for a multi-court taikai

- **Court desk** — Record ippon and hansoku, run the bout timer, and correct a result from the paper sheet. Each correction keeps the earlier entry and the volunteer’s initials.
- **Head table** — See which division each court is running, move upcoming bouts to a free court, and follow individual and team placings.
- **Court TV** — Show the current score and the next three pairings, with dojo codes and red or white tasuki so competitors know when and where to report.

The plan is for courts to keep scoring through a network outage and exchange results over the local network or by USB when convenient. See the [design](docs/DESIGN.md), [roadmap](docs/ROADMAP.md) and [development status](docs/STATUS.md).

## Development

Use Go 1.27.1 or newer to run the test suite. The optional lint check uses golangci-lint v2.

```sh
go test ./...
golangci-lint run
```

Shinpanda is licensed under [Apache 2.0](LICENSE).
