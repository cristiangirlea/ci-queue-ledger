# Acceptance

## Current checkpoint: v0.2 recovery evidence

Verified on 2026-12-23 with Go 1.26.4 windows/amd64, offline module/toolchain settings.
The current candidate includes the jobs-only unfinished-retry correction. `gofmt -l .`
returned no files, `go vet -p 1 ./...` and `go test -p 1 -count=1 ./...`
passed both packages; build and `version` (0.2.0) passed. Synthetic `timing`,
`bottlenecks` and `compare` JSON smoke checks exited 0 with parseable output.
An independent source-and-test review approved the latest retry fix.

A separate real public job export from the owner's hosted CI was processed locally:
5 source jobs, 5 report jobs, 5 matching runtime durations against the API's
start/end timestamps, 0 mismatches. The export is not included in this repository.
This does not validate queue-time completeness or every CI export variation.
Hosted CI remains pending; no release has been published yet.

## Earlier checkpoint: v0.2 bottlenecks (historical)

Verified locally on 2026-12-23 with Go 1.26.4 windows/amd64, with
`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOWORK=off CGO_ENABLED=0 GOMAXPROCS=2`.

| Check | Observed result |
| --- | --- |
| `gofmt -l .` | No file names |
| `go vet -p 1 ./...` | Exit 0 |
| `go test -p 1 -count=1 ./...` | Exit 0, both packages |
| `go build -o <temporary-binary> .` | Exit 0 |
| `version` | `ci-queue-ledger 0.2.0` |
| `timing`, `bottlenecks`, `compare` with `-format json` and checked-in fixtures | Exit 0, valid JSON |

Only synthetic inputs were used. This is not a real-export verification or a
GitHub Actions result.

### Remaining checks

- [x] Local format, vet, tests, build and synthetic CLI smoke checks passed, before
      the undetermined recovery change below.
- [ ] Repeat those checks with the undetermined recovery change.
- [ ] The first GitHub Actions run passes on both Go versions. The workflow has not
      been run.
- [ ] Try a real export locally and compare a few jobs with the GitHub page. Do not
      commit the export. All testing so far used synthetic data.
- [ ] The owner tags and publishes the release.

### Bottleneck requirements and tests

| Requirement | Test |
| --- | --- |
| Waits are grouped by workflow, requested label and observed runner in a fixed order | `TestBottleneckGroups`, `TestGoldenOutput` (`bottlenecks.*`) |
| Every group shows measured, unknown, rejected and skipped jobs | `TestBottleneckCoverage`, `TestGoldenOutput` |
| Known, unknown and not applicable jobs add up to all jobs | `TestBottleneckGroups` |
| Missing workflows, labels and runners form a separate group, ranked last | `TestBottleneckGroups` |
| A job that is still queued is not counted as a zero wait | `TestBottleneckCoverage` |
| JSON bytes, JSON fields and CSV columns are stable | `TestGoldenOutput` (`bottlenecks-single.json`, `bottlenecks.csv`), `TestJSONFields` |
| Exported text cannot disturb the table or run as a formula | `TestBottleneckUntrustedNames` |
| Existing output is unchanged | `TestGoldenOutput` (earlier golden files not edited) |

### Undetermined recovery requirements and tests

Written after the earlier bottleneck checks; now included in the current passing suite.

| Requirement | Test |
| --- | --- |
| A failure with an unfinished or missing later attempt is undetermined | `TestRecovery` (`retry in progress`, `retry queued`, `job not yet listed in unfinished retry, jobs only`, `later attempt known only from its run record`, `gap after the failure`) |
| A cancelled or skipped retry stays not recovered | `TestRecovery` (`retry cancelled`, `retry skipped`) |
| A gap before the last failure does not make it undetermined, and an exported pass stays a recovery | `TestRecovery` (`gap before the last failure`, `gap before the pass`, `unfinished attempt after the pass`) |
| Fixture output is unchanged | `TestGoldenOutput` (golden files not edited) |

## v0.2 timing, comparison and retry record

Reported by the owner from a local run, before `bottlenecks` was added:

| Check | Reported result |
| --- | --- |
| `gofmt` | No file names |
| `go vet` | Passed |
| `go test` | Both packages passed |

The date, Go version and full log were not supplied. The build and `version` command
were not mentioned, so they are still to be checked.

| Requirement | Test |
| --- | --- |
| Job created 12:05:02, started 12:05:07, completed 12:05:27 gives 5 and 20 seconds | `TestDependentJobTiming/measured`, `TestGoldenOutput` |
| A missing or invalid job creation time is `unknown`, even when the run has one | `TestDependentJobTiming` |
| Workflow, run, attempt and job IDs stay distinct | `TestDependentJobTiming`, `TestGoldenOutput` (`timing.csv`) |
| Recovery needs the same matrix job to pass in a later attempt of the same run | `TestRecovery` |
| Requested labels never stand in for the observed runner | `TestRequestedRouteIsNotObservedRunner` |
| Missing data stays in the denominator | `TestDependentJobTiming`, `TestGoldenOutput` |
| Comparison uses first-attempt successes and counts what it leaves out | `TestCompareUsesNormalWorkload`, `TestGoldenOutput` |
| Reports do not depend on input order | `TestRecovery`, `TestGoldenOutput` |
| JSON fields and versions are stable | `TestJSONFields`, `TestVersion` |
| v0.1 output is unchanged | `TestGoldenOutput` (`demo.txt`, `demo.csv`, `single.json`, files not edited) |

## v0.1 verification record

Run by the independent coordinator on Windows, not by the author of the code, in the
environment given above.

| Command | Reported result |
| --- | --- |
| `gofmt -l .` | No file names |
| `go vet -p 1 ./...` | Exit 0 |
| `go test -p 1 -count=1 -v ./...` | Exit 0; `github.com/cristiangirlea/ci-queue-ledger` and `internal/ledger` both passed, including golden output, dates, duplicates, metadata and uploads |

The date, Go version and full log were not supplied, so they are not recorded here.

| Requirement | Test |
| --- | --- |
| Queued 10:00, started 10:03, finished 10:08 gives 3 and 5 minutes | `TestDurations/measured`, `TestGoldenOutput` |
| Duplicates are not counted twice; retries stay separate | `TestDuplicatesAndRetries` |
| A skipped upload is not reported as successful | `TestUploadOutcome` |
| Missing or invalid times are `unknown` | `TestDurations`, `TestTimestampNormalization` |
| Negative durations are rejected | `TestDurations` |
| Inconsistent metadata is reported | `TestInconsistentMetadata`, `TestDurations` |
| Output does not depend on input order | `TestInconsistentMetadata`, `TestLaterSnapshotWins`, `TestGoldenOutput` |
| JSON, CSV and table formats | `TestGoldenOutput` |
| Minutes are not presented as billed | `TestGoldenOutput` (note in the table and JSON) |
