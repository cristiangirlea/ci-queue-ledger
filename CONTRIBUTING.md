# Contributing

You need Go 1.22 or later. Nothing else has to be installed.

## Checks

CI runs these, and so should you before opening a pull request:

| Gate | Command | Passes when |
| --- | --- | --- |
| Format | `gofmt -l .` | It prints nothing |
| Lint | `go vet ./...` | It prints nothing |
| Test | `go test -count=1 ./...` | Both packages are `ok` |

`gofmt -w .` fixes formatting.

## Code style

- Use only the standard library. A dependency needs the owner's agreement first.
- Do not add network access, telemetry, credentials or the current time to the
  program.
- Keep file access in `main.go`. `internal/ledger` works on bytes and writers.
- Report unusable values as `unknown` or as an issue. Never guess or clamp them.
- Show how many jobs a summary figure is based on.
- Sort anything that comes from a map before writing it.
- Pass exported text through `printable` in tables and `csvText` in CSV.
- Comments explain why, not what.

## Making a change

1. Add or update a test. Use synthetic data only, never a real export.
2. Make the change. Keep a feature, its tests and its documentation in one pull
   request instead of several small ones.
3. If output changes on purpose, edit the files in `testdata/golden` and the
   examples in `README.md`, and check the difference by eye.
4. Describe the change in `CHANGELOG.md` if users can notice it.
5. Run the checks above and open a pull request.

## Versions and releases

- The rules for compatible changes are under "Stable interface" in `README.md`.
- The version is the `version` constant in `main.go`, and `CHANGELOG.md` must have a
  section for it. A test checks this.
- Only the owner chooses the license, tags versions and publishes releases. CI does
  none of these.
- Before a release, complete the remaining checks in `ACCEPTANCE.md`.

## Milestones

| Version | Content | State |
| --- | --- | --- |
| 0.1 | Ledger report: queue, run and upload outcomes | Done |
| 0.2 | Job timing, recoveries, routes, before/after comparison and bottlenecks | Written; see `ACCEPTANCE.md` |
| 0.3 | Fixes and additions found by using real exports | Not started |
| 1.0 | Flags, JSON and CSV declared stable | After 0.3 has been in use |
