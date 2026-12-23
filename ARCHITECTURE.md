# Architecture

```
files -> main.go -> parse.go -> report.go -> render.go                              (ledger)
                                report.go -> timing.go -> render_timing.go          (timing)
                                             timing.go -> compare.go -> render_timing.go  (compare)
                                             timing.go -> bottleneck.go -> render_bottleneck.go  (bottlenecks)
```

| File | Responsibility |
| --- | --- |
| `main.go` | Commands, flags, reading files, exit codes. The only code that touches the file system |
| `internal/ledger/parse.go` | Recognizes document shapes, normalizes timestamps, requires IDs |
| `internal/ledger/report.go` | Removes duplicates, computes durations, classifies reported upload steps, collects issues |
| `internal/ledger/render.go` | Writes the ledger report as JSON, CSV and a table |
| `internal/ledger/timing.go` | Coverage and medians, requested routes, observed runners, same-run recoveries |
| `internal/ledger/compare.go` | Selects the normal workload of two exports and compares it |
| `internal/ledger/render_timing.go` | Writes the timing and before/after reports |
| `internal/ledger/bottleneck.go` | Groups waits by workflow, requested label and observed runner |
| `internal/ledger/render_bottleneck.go` | Writes the bottleneck report |

`Timing` starts from the result of `Build`, `Compare` from two results of `Timing`,
and `Bottlenecks` from one. Duplicates, timestamps and duration states therefore have one set of
rules.

## Decisions

**Identity.** A job is `(run_id, run_attempt, job_id)` and a run attempt is
`(run_id, run_attempt)`. Retries therefore stay separate. A record without these
IDs cannot be deduplicated safely, so it is an error.

**Duplicates.** The copy with the most advanced status wins (`completed`, then
`in_progress`, then anything else), so a later snapshot replaces an earlier one.
If copies at that status differ, the one with the smallest canonical JSON wins and
an issue is reported. Neither rule looks at input order.

**Bad values and bad files.** A bad timestamp affects one duration, so it becomes
`unknown` and the report continues. A file that cannot be understood could hide
any number of jobs, so it stops the report.

**Start times of waiting jobs.** A job that is `queued`, `waiting`, `pending` or
`requested` has not started. Any start time it carries is a placeholder and is
ignored.

**Durations.** They are held as whole milliseconds and rounded to hundredths of a
minute only for display. Sums are not affected by rounding of individual jobs.

**Determinism.** Jobs, attempts and issues are sorted by ID before output. The
report contains no current time, file names or machine details.

**JSON.** Each report has its own `schema_version`, now `1`. It changes if a field
is removed or changes meaning. An unmeasured duration is `null`, with the reason
in the matching `_state` field.

**Logical jobs.** Within a run, a job is followed across attempts by its full name,
which includes the matrix values. The name is not split into parts, because
workflows can set any name. If a name is missing or repeated within an attempt, a
failure is counted as `undetermined`.

**Recovery.** Only a later attempt of the same run shows that a retry fixed a job. A
new run may contain different code or settings, even for the same commit. Without an
exported pass after the last failure, the job is `not_recovered` only if every later
attempt is accounted for. An unfinished or missing later attempt could hold a pass,
so the job is `undetermined`. An attempt is unfinished if its run record says so or,
without a known run status, if any of its exported jobs is unfinished. A cancelled
retry is final and stays `not_recovered`.

**Denominators.** Every median comes with `measured` and `eligible` counts, and
`eligible` is `measured + unknown + rejected`. Skipped jobs are counted apart.

**Requested and observed.** Labels come from the workflow, runner fields from what
happened. Missing runner fields stay `unknown`, even when the labels suggest an
answer.

**Comparison.** Jobs are matched by workflow and job name. The requested route is
not part of the match, because it is often the thing that changed; it is reported
instead. Workloads are never pooled.

**Bottlenecks.** Groups are ranked by total measured wait, because that is what a
fix could save; the median and longest wait show whether it comes from many jobs or
a few. Jobs without a workflow, label or runner form one group with `known: false`,
ranked last so that missing data is never named as the bottleneck. In each breakdown
the known, unknown and not applicable jobs add up to all jobs. A job counts under
each of its labels, since the export does not say which one was scarce.

## Left out

Downloading from GitHub, billing estimates, elapsed time per run, percentiles
other than the median, and significance tests.
