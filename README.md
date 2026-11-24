<img src="docs/design-drafts/branding/shinpanda.png" alt="Shinpanda referee panda holding red and white flags" width="144">

# Shinpanda

Shinpanda is an offline-first kendo tournament system in development. It is designed for the volunteers at each court who call the next pair, keep score and check the result against the official sheet.

The first release targets a club practice day on one laptop. A volunteer will be able to enter names, set up a round robin or a red/white team match, and keep score in the laptop’s browser.

## Planned workflows for a multi-court taikai

- **Court desk** — Record ippon and hansoku, run the bout timer, and correct a result from the paper sheet. Each correction keeps the earlier entry and the volunteer’s initials.
- **Head table** — See which division each court is running, move upcoming bouts to a free court, and follow individual and team placings.
- **Court TV** — Show the current bout’s scoring marks between the competitors’ names. List the next three pairings with dojo codes and tasuki colours so competitors know when and where to report.

The plan is for courts to keep scoring through a network outage and exchange results over the local network or by USB when convenient. See the [design](docs/DESIGN.md), [roadmap](docs/ROADMAP.md) and [development status](docs/STATUS.md).

## Development

Use Go 1.27.1 or newer to run the test suite. The optional lint check uses golangci-lint v2.

```sh
go test ./...
golangci-lint run
```

## Run a club session

```sh
go run ./cmd/shinpanda
```

Choose **Start a club session**. In **Divisions**, select Juniors, Adults, or a division you create. Choose **Add competitors** to register people in that division. Use **Add one** for a single name or **Add a list** to type or paste several names and preview them together. Return to **Divisions** to compare bout counts and court time before creating the draw. For a list with given and family names, select its source order and check the parsed parts in the preview. **Session settings → Display** sets the name order used around the court and chooses Latin or kana scorecard marks.

To score a pair straight away, choose **Start a bout**. **Continue** reopens a saved session and its signed scorecards. Use **Court**, **Reporting order**, **Draw** and **Results** to score live, enter a paper sheet or review a correction. Session data is saved on the laptop in SQLite.

**Laptop status** shows the startup check for available RAM, free disk space and small durable writes. It saves a fictional live point and a paper correction in a temporary subdirectory of the data folder, reopens the database to verify the result, and removes the scratch directory. The page shows the measured times and any warnings.

Use **Turn off for future launches** on the status page, or set `"startup_check_enabled": false` in the JSON settings file shown there. A missing setting defaults to on. To choose the paths yourself or run without opening a browser:

```sh
go run ./cmd/shinpanda -data-dir ./tournament-data -config ./settings.json -no-browser
```

The executable includes the frontend assets. Developers changing the React UI can rebuild them with `npm ci` and `npm run build` in `web/`. A volunteer needs only the compiled executable and an existing browser.

## Compare the UI drafts

Try the [club Whiteboard](docs/design-drafts/whiteboard.html) to plan a practice, follow a bracket, or score an impromptu bout.

Open [the design drafts](docs/design-drafts/index.html) from a local checkout in your browser to try three volunteer workflows and two court TV layouts with fictional bouts.

Shinpanda is licensed under [Apache 2.0](LICENSE).
