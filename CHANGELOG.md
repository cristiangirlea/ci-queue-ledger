# Changelog

Dates are added when the owner publishes a release.

## 0.2.0 - unreleased

### Added

- `timing` command: job-level creation-to-start and runtime in seconds, with the
  number of measured jobs next to every median. A run's creation time is never
  used in place of a missing job time.
- Same-run recoveries: a job counts as recovered only if the same job name failed
  and then passed in a later attempt of the same run. A failure whose later attempt
  is unfinished or missing from the export counts as `undetermined`, not as
  `not_recovered`. Earlier 0.2.0 development builds counted it as `not_recovered`.
- Requested labels and the observed runner are reported separately.
- `compare` command: before/after report of first-attempt jobs that succeeded,
  matched by workflow and job name.
- `bottlenecks` command: creation-to-start time by workflow, requested label and
  observed runner, largest measured total first, with the number of measured,
  unknown and rejected jobs in every group.
- `version` command.
- Issues `ambiguous_logical_job` and `missing_attempts`, in the new commands only.
- MIT license.

### Changed

- Copies of one record that differ only in runner fields or `workflow_id` are now
  reported as `conflicting_duplicate`. Those fields were not read before.
- `timing`, `compare`, `bottlenecks` and `version` are command names when they come
  first. To read a file with one of those names, write `./timing`.

The original report is otherwise unchanged: same flags, output and
`schema_version`.

## 0.1.0 - unreleased

- Report of queue time, run time, upload outcomes and metadata issues from
  exported GitHub Actions JSON, as a table, JSON or CSV.
