# CI Queue Ledger

Shows how long GitHub Actions jobs waited to start, how long they ran, which
failures a retry fixed, and what the exported upload steps reported. It works from JSON
files you have already exported, and can compare exports from before and after a
change.

- **Offline.** It reads the files you name and writes to standard output. It has
  no network code, tokens, telemetry or configuration files.
- **Deterministic.** The same records give the same bytes, whatever order the
  files or records are in.
- **Standard library only.** Building needs Go 1.22 or later and nothing else.

## Quickstart

1. Build it in this folder:

   ```
   go build .
   ```

2. Try it on the synthetic fixtures:

   ```
   ./ci-queue-ledger timing testdata/timing-jobs.json testdata/timing-runs.json
   ./ci-queue-ledger compare -before testdata/before.json -after testdata/after.json
   ```

3. Export your own jobs with any tool you trust. With the GitHub CLI, for one run:

   ```
   mkdir exports
   gh api --paginate "repos/OWNER/REPO/actions/runs/RUN_ID/jobs?filter=all" > exports/jobs.json
   ```

   `filter=all` includes every attempt; without it retries are missing. In Windows
   PowerShell 5, `>` writes UTF-16, which is rejected: use PowerShell 7 or `cmd`.

4. Report on it:

   ```
   ./ci-queue-ledger timing exports/jobs.json
   ```

Real exports can contain private names. Keep them out of Git; `/exports/` is
ignored for that purpose.

## Usage

```
ci-queue-ledger [-format table|json|csv] [-upload-match TEXT] FILE.json [FILE.json ...]
ci-queue-ledger timing [-format table|json|csv] FILE.json [FILE.json ...]
ci-queue-ledger compare [-format table|json|csv] -before FILE.json -after FILE.json
ci-queue-ledger bottlenecks [-format table|json|csv] FILE.json [FILE.json ...]
ci-queue-ledger version
```

| Command | Answers |
| --- | --- |
| none | How many minutes did jobs queue and run, and what did their upload steps report? |
| `timing` | How many seconds from job creation to start, on which runners, and did retries help? |
| `compare` | Did the same jobs start or finish sooner after a change? |
| `bottlenecks` | Which workflows, requested labels and runners did jobs wait longest for? |

| Flag | Default | Meaning |
| --- | --- | --- |
| `-format` | `table` | `table` and `json` hold the full report; `csv` has one row per job, per workload for `compare`, or per group for `bottlenecks` |
| `-upload-match` | `upload` | Text that marks a step as an upload, ignoring case |
| `-before`, `-after` | none | A file for that side; repeat the flag for more files |

Flags come before file names. Exit codes: `0` report written, `1` unusable input
or failed write, `2` incorrect usage. Metadata issues do not change the exit code.
One unusable file stops the whole report, so a partial result is never mistaken
for a complete one.

Wildcards are left to your shell. PowerShell does not expand them for programs,
so use `ci-queue-ledger (Get-ChildItem exports\*.json).FullName`.

### Input

Supply JSON in the format of these GitHub REST API responses:

- workflow jobs: an object with `jobs`, or individual job objects
- workflow runs: an object with `workflow_runs`, or individual run objects

Arrays of these and several documents in one file also work, so paginated exports
need no editing. Files must be UTF-8. The camelCase output of `gh run --json` is
a different format and is rejected.

Job files are what matter; run files are optional and add the run's event, status,
outcome and workflow ID.

## Ledger report

The fixtures in `testdata` are synthetic.

```
go run . testdata/jobs.json testdata/jobs-duplicate.json testdata/runs.json
```

```
JOBS
RUN   ATT  JOB_ID  NAME          OUTCOME    QUEUE     RUN      UPLOAD
1001  1    5001    test          success    3.00      5.00     success
1001  1    5002    build         failure    1.00      4.00     skipped
1001  2    5003    build         success    2.00      5.50     success
1002  1    5004    deploy-check  cancelled  unknown   unknown  not_found
1002  1    5005    lint          success    rejected  2.00     not_found

ATTEMPTS
RUN   ATT  WORKFLOW  STATUS     OUTCOME    JOBS  QUEUE    RUN   UNMEASURED_Q/R
1001  1    CI        unknown    unknown    2     4.00     9.00  0/0
1001  2    CI        completed  success    1     2.00     5.50  0/0
1002  1    Nightly   completed  cancelled  2     unknown  2.00  2/1

TOTALS
jobs: 5, run attempts: 3, duplicates ignored: 1
queue minutes: 6.00 (2 unmeasured)
run minutes: 16.50 (1 unmeasured)
job outcomes: cancelled=1 failure=1 success=3
upload steps: success=2 skipped=1 failure=0 other=0

ISSUES (1)
run 1002 attempt 1 job 5005: negative_queue: start precedes queue time; duration rejected

Wall-clock minutes only; not billed minutes.
```

Attempt 1 of run 1001 has an unknown status because `runs.json` only includes
attempt 2.

**Queue** is `created_at` to `started_at` for a job. **Run** is `started_at` to
`completed_at`. Attempt and overall figures add up jobs, so jobs that ran in
parallel can total more than the time that passed.

**These are not billed minutes.** Billing depends on the runner, plan, rounding
and repository settings, none of which are in the export.

**Upload** is what the upload steps reported as their own conclusions, not the
job's: `success`, `skipped`, `failure`, `other` (cancelled or unfinished), `mixed`,
or `not_found` when no step matches. It does not show that an artifact was stored.
A skipped job lists no steps, so it counts as one skipped upload step if the job's
own name matches.

## Timing report

```
go run . timing testdata/timing-jobs.json testdata/timing-runs.json
```

```
JOBS
RUN   ATT  JOB_ID  NAME                  OUTCOME  CREATED_TO_START_S  RUNTIME_S       REQUESTED          OBSERVED
2001  1    7001    build                 success  10                  287             ubuntu-latest      GitHub Actions 1
2001  1    7002    test (linux, 1.22)    failure  5                   20              linux|self-hosted  runner-a
2001  1    7003    test (linux, stable)  success  unknown             30              linux|self-hosted  runner-b
2001  1    7004    publish               skipped  not_applicable      not_applicable  ubuntu-latest      not_applicable
2001  2    7005    test (linux, 1.22)    success  4                   24              linux|self-hosted  unknown
2002  1    7006    lint                  failure  unknown             9               ubuntu-latest      GitHub Actions 2
2003  1    7007    lint                  success  2                   10              ubuntu-latest      GitHub Actions 3

REQUESTED ROUTES
REQUESTED          JOBS  CREATED_TO_START_S  RUNTIME_S  RUNNER_KNOWN  OBSERVED_GROUPS
linux|self-hosted  3     4.5 [2/3]           24 [3/3]   2/3           Default=2
ubuntu-latest      4     6 [2/3]             10 [3/3]   3/3           GitHub Actions=3

SAME-RUN RECOVERIES (1)
run 2001 test (linux, 1.22): attempt 1 job 7002 failed, attempt 2 job 7005 passed

COVERAGE
jobs: 7, run attempts: 4, duplicates ignored: 0
created to start seconds: 4/6 measured (2 unknown, 0 rejected, 1 not applicable), total 21, median 4.5
runtime seconds: 6/6 measured (0 unknown, 0 rejected, 1 not applicable), total 380, median 22
observed runner: 5/6 known
failed logical jobs: 2 (1 recovered, 1 not recovered, 0 undetermined)

ISSUES (1)
run 2002 attempt 1 job 7006: invalid_timestamp: created_at is not an RFC 3339 timestamp

Wall-clock seconds from job records; not billed time. Medians use measured jobs only.
```

- **Created to start** uses the job's own `created_at`. Job 7002 depended on
  `build`: its run was created at 12:00:00, but the job at 12:05:02, and it started
  5 seconds later. Job 7003 has no creation time, so its wait is `unknown`; the
  run's creation time is not used instead.
- **`4.5 [2/3]`** is the median of 2 measured jobs out of 3 that could have been
  measured. Skipped jobs are not in the 3.
- **Requested** is what the workflow asked for in `runs-on`. **Observed** is the
  runner the export names. One is never guessed from the other.
- **A recovery** needs the same job name, matrix values included, to fail and then
  pass in a later attempt of the same run. `lint` passed in run 2003 after failing
  in run 2002, which is a new run, so it is not a recovery. `failure` and
  `timed_out` count as failures; `cancelled` does not. If a job fails again after
  passing, it is not recovered.
- **Undetermined** means the export cannot show whether a retry fixed the failure.
  Either the job has no unique name, or no pass is exported and an attempt after the
  last failure is unfinished, has no conclusion for the job, or has no jobs in the
  export. **Not recovered** means that every later attempt is accounted for without
  a pass, or that there was none; a cancelled or skipped retry is not a pass.

## Before/after report

```
go run . compare -before testdata/before.json -after testdata/after.json
```

```
EXPORTS
SIDE    JOBS  NORMAL  RETRY  NOT_SUCCESS  NO_IDENTITY  START_MEASURED  RUNTIME_MEASURED  RUNNER_KNOWN  FAILED  RECOVERED
before  7     5       1      1            0            6/7             6/7               6/7           1       1
after   6     5       0      1            0            5/6             5/6               5/6           0       0

NORMAL WORKLOADS
WORKFLOW  JOB           STATUS       ROUTE    CREATED_TO_START_S          RUNTIME_S
CI        audit         after_only   unknown  none -> 6 [1/1]             none -> 10 [1/1]
CI        build         compared     same     25 [2/2] -> 15 [2/2] (-10)  280 [2/2] -> 290 [2/2] (+10)
CI        docs          compared     same     unknown [0/1] -> 4 [1/1]    unknown [0/1] -> 20 [1/1]
CI        legacy        before_only  unknown  10 [1/1] -> none            30 [1/1] -> none
CI        test (linux)  compared     changed  40 [1/1] -> 5 [1/1] (-35)   120 [1/1] -> 100 [1/1] (-20)

SUMMARY
workloads: 3 compared, 1 before only, 1 after only
created to start: 2 faster, 0 slower, 0 same, 1 unknown
runtime: 1 faster, 1 slower, 0 same, 1 unknown
jobs present in both exports: 0

ISSUES BEFORE (0)

ISSUES AFTER (0)

Normal workload: first-attempt jobs that succeeded. Medians use measured jobs only. A difference does not prove its cause.
```

- **Normal jobs** are first attempts that succeeded. Retries often repeat only the
  failed jobs, and failed or cancelled jobs stop early, so both are left out and
  counted under `RETRY` and `NOT_SUCCESS`. `NO_IDENTITY` counts jobs without a
  workflow or job name.
- **Workloads** are matched by workflow name and job name, and compared one by one.
  There is no overall average, because a different mix of jobs would change it.
- **Route** says whether the requested labels changed.
- Look at the counts in brackets before trusting a difference. The program does not
  test for statistical significance.

## Bottleneck report

```
go run . bottlenecks testdata/bottleneck-jobs.json
```

```
WORKFLOWS (jobs: 7 known, 1 unknown, 0 not applicable)
WORKFLOW  JOBS  MEASURED  TOTAL_S  MEDIAN_S  LONGEST_S  UNKNOWN  REJECTED  SKIPPED
CI        5     3/4       400      90        300        1        0         1
Nightly   2     2/2       244.5    122.25    240.5      0        0         0
unknown   1     0/1       unknown  unknown   unknown    0        1         0

REQUESTED LABELS (jobs: 7 known, 1 unknown, 0 not applicable)
LABEL          JOBS  MEASURED  TOTAL_S  MEDIAN_S  LONGEST_S  UNKNOWN  REJECTED  SKIPPED
linux          4     3/4       630.5    240.5     300        1        0         0
self-hosted    4     3/4       630.5    240.5     300        1        0         0
gpu            3     2/3       540.5    270.25    300        1        0         0
ubuntu-latest  3     1/2       10       10        10         0        1         1
unknown        1     1/1       4        4         4          0        0         0

OBSERVED RUNNERS (jobs: 5 known, 2 unknown, 1 not applicable)
RUNNER            RUNNER_ID  GROUP           JOBS  MEASURED  TOTAL_S  MEDIAN_S  LONGEST_S  UNKNOWN  REJECTED  SKIPPED
runner-gpu        42         GPU             2     2/2       540.5    270.25    300        0        0         0
runner-a          41         Default         1     1/1       90       90        90         0        0         0
GitHub Actions 1  31         GitHub Actions  1     1/1       10       10        10         0        0         0
GitHub Actions 2  32         GitHub Actions  1     0/1       unknown  unknown   unknown    0        1         0
unknown           unknown    unknown         2     1/2       4        4         4          1        0         0

COVERAGE
jobs: 8, run attempts: 4, duplicates ignored: 0
created to start seconds: 5/7 measured (1 unknown, 1 rejected, 1 not applicable), total 644.5, median 90
longest created to start seconds: 300

ISSUES (1)
run 3003 attempt 1 job 8007: negative_queue: start precedes queue time; duration rejected

Wall-clock seconds from job creation to start. Largest measured total first, unknown last. A job counts under every label it requested, so label rows overlap.
```

- **Order** is by total measured wait, then by name. Groups without a measured job
  follow, and the `unknown` group is always last, however long its jobs waited.
- **Labels** are counted one at a time. Three jobs here asked for `gpu`, and all of
  them are also in `linux` and `self-hosted`, so the rows must not be added up. For
  whole label sets, see the routes in `timing`.
- **`3/4`** is measured jobs out of those that could have been measured. A job that
  is still queued, like 8008, has an `unknown` wait: a group can be worse than its
  total suggests.
- **Runners** are kept apart by ID, name and group. A skipped job never has one, so
  it is `not applicable` and in no row. A long wait next to a runner says where the
  job ended up, not that the runner caused the wait.
- In JSON and CSV, `known` is `false` only for the group of jobs without a value.
  In JSON, `runner` appears only in the groups of `by_observed_runner`.

## Unknown values and issues

A duration that cannot be measured says why, and is left out of sums and medians:

| State | Meaning |
| --- | --- |
| `measured` | Both timestamps are usable |
| `unknown` | A timestamp is missing or invalid, or the job has not got that far |
| `rejected` | The end is before the start; the value is never clamped to zero |
| `not_applicable` | The job was skipped |

"Unmeasured" counts in the ledger report cover `unknown` and `rejected`.

| Issue code | Meaning |
| --- | --- |
| `invalid_timestamp` | A timestamp is present but not RFC 3339 |
| `negative_queue`, `negative_run` | A duration was rejected |
| `inconsistent_status` | Status disagrees with the conclusion or finish time |
| `conflicting_duplicate` | Copies of one record disagree |
| `job_id_reused` | One job ID appears under several run attempts; all are kept |
| `run_metadata_mismatch` | A job and its run disagree on commit or branch |
| `ambiguous_logical_job` | A failed job has no name, or shares it within an attempt, so recovery is undetermined (all commands but the ledger report) |
| `missing_attempts` | Some attempts of a run have no jobs in the export, so recovery may be undetermined (all commands but the ledger report) |

CSV has no room for issues, so their number is printed to standard error.

## Limits

- Creation to start is not always time spent waiting for a runner. Concurrency
  limits and approvals can be part of it.
- Upload steps are recognized by name, because exports do not say which action a
  step used. A renamed step may need `-upload-match`.
- `success` means the step concluded successfully. It does not prove that an
  artifact exists: an upload step can succeed without finding any files.
- A job cancelled before it got a runner may still carry a start time in the
  export. That time is used as given.
- If an export repeats a job in a later attempt under a new ID, both copies count.
- Two workflows with the same name are treated as one by `compare` and
  `bottlenecks`. A renamed job appears as one `before_only` and one `after_only`
  workload.
- Missing pages are not detected. A job absent from a later attempt that has other
  jobs is taken as not retried, unless the run record says that attempt is unfinished
  or, without a known run status, another job in it is unfinished.
- A later attempt is only known if the export has a job or run record for it, or for
  one after it. Otherwise a failure counts as not recovered.
- In CSV, text that starts with `=`, `+`, `-`, `@`, a tab or a carriage return
  gets a leading `'`, so a spreadsheet does not run it as a formula.

## Stable interface

Scripts should use `-format json` or `-format csv`. The table is for people and may
change in any release.

- Every JSON report has a `schema_version`. It increases when a field is removed or
  changes meaning; new fields can appear without an increase. All but the ledger
  report also have a `report` field (`timing`, `comparison` or `bottlenecks`).
- CSV columns keep their order; new ones go at the end.
- Before 1.0, flags may change in a minor version. [CHANGELOG.md](CHANGELOG.md)
  lists every such change.
- The Go code is in `internal/` and is not a public library.

## Development

From the project folder, with Go installed:

```
gofmt -l .
go vet ./...
go test -count=1 ./...
```

`gofmt` and `go vet` should print nothing, and `go test` should print `ok` for two
packages. The tests need no network and compare the program's output with the files
in `testdata/golden`, including the examples above.

See [CONTRIBUTING.md](CONTRIBUTING.md) for code style and milestones,
[ARCHITECTURE.md](ARCHITECTURE.md) for the design, and
[ACCEPTANCE.md](ACCEPTANCE.md) for what has been verified.

## License

[MIT](LICENSE)
