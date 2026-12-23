package ledger

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Unknown labels any value the export does not establish.
const Unknown = "unknown"

// States explaining why a duration is or is not reported.
const (
	Measured      = "measured"
	Rejected      = "rejected"       // finish precedes start
	NotApplicable = "not_applicable" // the job was skipped
)

// WallClockNote accompanies the JSON and table output.
const WallClockNote = "Wall-clock minutes only; not billed minutes."

// Minutes is an optional duration, reported with two decimals or as null.
type Minutes struct {
	ms    int64
	known bool
}

func (m Minutes) String() string {
	if !m.known {
		return ""
	}
	hundredths := (m.ms + 300) / 600 // 0.01 minute is 600 ms
	return fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
}

// MarshalJSON writes a number, or null when nothing was measured.
func (m Minutes) MarshalJSON() ([]byte, error) {
	if !m.known {
		return []byte("null"), nil
	}
	return []byte(m.String()), nil
}

func (m *Minutes) add(other Minutes) {
	if other.known {
		m.ms += other.ms
		m.known = true
	}
}

// Report is the complete, sorted result.
type Report struct {
	SchemaVersion int       `json:"schema_version"`
	Note          string    `json:"note"`
	Totals        Totals    `json:"totals"`
	Attempts      []Attempt `json:"attempts"`
	Jobs          []Job     `json:"jobs"`
	Issues        []Issue   `json:"issues"`
}

// Tally sums job durations. Unmeasured counts cover unknown and rejected
// durations; skipped jobs are in neither the sums nor those counts.
type Tally struct {
	Jobs            int     `json:"jobs"`
	QueueMinutes    Minutes `json:"queue_minutes"`
	QueueUnmeasured int     `json:"queue_unmeasured"`
	RunMinutes      Minutes `json:"run_minutes"`
	RunUnmeasured   int     `json:"run_unmeasured"`
}

func (t *Tally) add(j Job) {
	t.Jobs++
	t.QueueMinutes.add(j.QueueMinutes)
	t.RunMinutes.add(j.RunMinutes)
	if j.QueueState == Unknown || j.QueueState == Rejected {
		t.QueueUnmeasured++
	}
	if j.RunState == Unknown || j.RunState == Rejected {
		t.RunUnmeasured++
	}
}

// Totals covers every job in the report.
type Totals struct {
	Attempts          int `json:"attempts"`
	DuplicatesIgnored int `json:"duplicates_ignored"`
	Tally
	JobOutcomes map[string]int `json:"job_outcomes"`
	UploadSteps UploadCounts   `json:"upload_steps"`
}

// Attempt is one attempt of one workflow run.
type Attempt struct {
	RunID      int64  `json:"run_id"`
	RunAttempt int64  `json:"run_attempt"`
	RunRecord  bool   `json:"run_record"`
	Workflow   string `json:"workflow"`
	Event      string `json:"event"`
	Status     string `json:"status"`
	Outcome    string `json:"outcome"`
	Tally

	workflowID int64 // reported by Timing only; 0 when unknown
}

// Job is one job in one run attempt.
type Job struct {
	RunID         int64        `json:"run_id"`
	RunAttempt    int64        `json:"run_attempt"`
	JobID         int64        `json:"job_id"`
	Workflow      string       `json:"workflow"`
	Name          string       `json:"name"`
	Labels        []string     `json:"labels"`
	Status        string       `json:"status"`
	Outcome       string       `json:"outcome"`
	QueuedAt      string       `json:"queued_at"`
	StartedAt     string       `json:"started_at"`
	FinishedAt    string       `json:"finished_at"`
	QueueMinutes  Minutes      `json:"queue_minutes"`
	QueueState    string       `json:"queue_state"`
	RunMinutes    Minutes      `json:"run_minutes"`
	RunState      string       `json:"run_state"`
	UploadOutcome string       `json:"upload_outcome"`
	UploadSteps   UploadCounts `json:"upload_steps"`

	runner Runner // reported by Timing only
}

// UploadCounts counts upload steps by how they concluded. Other covers
// cancelled, unfinished and unrecognized conclusions.
type UploadCounts struct {
	Success int `json:"success"`
	Skipped int `json:"skipped"`
	Failure int `json:"failure"`
	Other   int `json:"other"`
}

// Issue records inconsistent or unusable metadata. JobID is 0 for an issue
// with a run record.
type Issue struct {
	RunID      int64  `json:"run_id"`
	RunAttempt int64  `json:"run_attempt"`
	JobID      int64  `json:"job_id"`
	Code       string `json:"code"`
	Detail     string `json:"detail"`
}

// key identifies a job attempt, or a run attempt when job is 0.
type key struct{ run, attempt, job int64 }

func compareKeys(a, b key) int {
	return cmp.Or(cmp.Compare(a.run, b.run), cmp.Compare(a.attempt, b.attempt), cmp.Compare(a.job, b.job))
}

// Build produces a report that does not depend on the order of the input.
// Steps whose name contains uploadMatch, ignoring case, count as uploads.
func (in *Input) Build(uploadMatch string) Report {
	rep := Report{
		SchemaVersion: 1,
		Note:          WallClockNote,
		Totals:        Totals{JobOutcomes: map[string]int{}},
		Attempts:      []Attempt{},
		Jobs:          []Job{},
		Issues:        []Issue{},
	}
	report := func(k key, code, detail string) {
		rep.Issues = append(rep.Issues, Issue{k.run, k.attempt, k.job, code, detail})
	}

	jobs, jobConflicts := dedupe(in.jobs,
		func(j rawJob) key { return key{j.RunID, j.RunAttempt, j.ID} },
		func(j rawJob) string { return j.Status })
	runs, runConflicts := dedupe(in.runs,
		func(r rawRun) key { return key{r.ID, r.RunAttempt, 0} },
		func(r rawRun) string { return r.Status })
	for _, k := range append(jobConflicts, runConflicts...) {
		report(k, "conflicting_duplicate", "copies of this record disagree; one was chosen by a fixed rule")
	}
	rep.Totals.DuplicatesIgnored = len(in.jobs) - len(jobs) + len(in.runs) - len(runs)

	attempts := map[key]*Attempt{}
	for k, r := range runs {
		attempts[k] = &Attempt{
			RunID: k.run, RunAttempt: k.attempt, RunRecord: true,
			Workflow: orUnknown(r.Name), Event: orUnknown(r.Event),
			Status: orUnknown(r.Status), Outcome: orUnknown(r.Conclusion),
			workflowID: r.WorkflowID,
		}
		if (r.Status == "completed") != (r.Conclusion != "") {
			report(k, "inconsistent_status", "run status and conclusion disagree")
		}
	}

	jobKeys := sortedKeys(jobs)
	seenIDs := map[int64]int{}
	for _, k := range jobKeys {
		seenIDs[k.job]++
	}
	for _, k := range jobKeys {
		raw := jobs[k]
		job := buildJob(raw, strings.ToLower(uploadMatch), func(code, detail string) { report(k, code, detail) })
		rep.Jobs = append(rep.Jobs, job)
		if seenIDs[k.job] > 1 {
			report(k, "job_id_reused", "the same job id appears under more than one run attempt")
		}

		runKey := key{k.run, k.attempt, 0}
		if r, ok := runs[runKey]; ok && (differ(r.HeadSHA, raw.HeadSHA) || differ(r.HeadBranch, raw.HeadBranch)) {
			report(k, "run_metadata_mismatch", "job and run disagree on head_sha or head_branch")
		}
		a := attempts[runKey]
		if a == nil {
			a = &Attempt{
				RunID: k.run, RunAttempt: k.attempt,
				Workflow: Unknown, Event: Unknown, Status: Unknown, Outcome: Unknown,
			}
			attempts[runKey] = a
		}
		if a.Workflow == Unknown {
			a.Workflow = job.Workflow
		}
		a.add(job)

		rep.Totals.add(job)
		rep.Totals.JobOutcomes[job.Outcome]++
		rep.Totals.UploadSteps.Success += job.UploadSteps.Success
		rep.Totals.UploadSteps.Skipped += job.UploadSteps.Skipped
		rep.Totals.UploadSteps.Failure += job.UploadSteps.Failure
		rep.Totals.UploadSteps.Other += job.UploadSteps.Other
	}

	for _, k := range sortedKeys(attempts) {
		rep.Attempts = append(rep.Attempts, *attempts[k])
	}
	rep.Totals.Attempts = len(rep.Attempts)
	sortIssues(rep.Issues)
	return rep
}

func sortIssues(issues []Issue) {
	slices.SortFunc(issues, func(a, b Issue) int {
		return cmp.Or(
			compareKeys(key{a.RunID, a.RunAttempt, a.JobID}, key{b.RunID, b.RunAttempt, b.JobID}),
			cmp.Compare(a.Code, b.Code), cmp.Compare(a.Detail, b.Detail))
	})
}

func buildJob(raw rawJob, uploadMatch string, issue func(code, detail string)) Job {
	for _, f := range []struct {
		name  string
		value stamp
	}{{"created_at", raw.CreatedAt}, {"started_at", raw.StartedAt}, {"completed_at", raw.FinishedAt}} {
		if f.value == invalidStamp {
			issue("invalid_timestamp", f.name+" is not an RFC 3339 timestamp")
		}
	}

	completed := raw.Status == "completed"
	if completed && raw.Conclusion == "" || !completed && (raw.Conclusion != "" || raw.FinishedAt != "") {
		issue("inconsistent_status", "job status disagrees with its conclusion or finish time")
	}

	started := raw.StartedAt
	switch raw.Status {
	case "queued", "waiting", "pending", "requested":
		started = "" // a job that has not started has no real start time
	}

	j := Job{
		RunID: raw.RunID, RunAttempt: raw.RunAttempt, JobID: raw.ID,
		Workflow: orUnknown(raw.Workflow), Name: orUnknown(raw.Name),
		Labels: append([]string{}, raw.Labels...),
		Status: orUnknown(raw.Status), Outcome: orUnknown(raw.Conclusion),
		QueuedAt: raw.CreatedAt.label(), StartedAt: started.label(), FinishedAt: raw.FinishedAt.label(),
		QueueState: NotApplicable, RunState: NotApplicable,
		runner: newRunner(raw),
	}
	if raw.Conclusion != "skipped" {
		j.QueueMinutes, j.QueueState = between(raw.CreatedAt, started)
		if j.QueueState == Rejected {
			issue("negative_queue", "start precedes queue time; duration rejected")
		}
		j.RunMinutes, j.RunState = Minutes{}, Unknown
		if completed {
			j.RunMinutes, j.RunState = between(started, raw.FinishedAt)
		}
		if j.RunState == Rejected {
			issue("negative_run", "finish precedes start; duration rejected")
		}
	}
	j.UploadOutcome, j.UploadSteps = uploads(raw, uploadMatch)
	return j
}

func between(from, to stamp) (Minutes, string) {
	a, okA := from.time()
	b, okB := to.time()
	if !okA || !okB {
		return Minutes{}, Unknown
	}
	if b.Before(a) {
		return Minutes{}, Rejected
	}
	return Minutes{ms: b.UnixMilli() - a.UnixMilli(), known: true}, Measured
}

// uploads classifies upload steps by their own conclusion, never by the job's:
// a successful job may well have skipped its upload.
func uploads(raw rawJob, match string) (string, UploadCounts) {
	var c UploadCounts
	matches := func(name string) bool { return strings.Contains(strings.ToLower(name), match) }
	for _, s := range raw.Steps {
		if !matches(s.Name) || strings.HasPrefix(s.Name, "Post ") {
			continue
		}
		switch {
		case s.Status != "completed":
			c.Other++
		case s.Conclusion == "success":
			c.Success++
		case s.Conclusion == "skipped":
			c.Skipped++
		case s.Conclusion == "failure":
			c.Failure++
		default:
			c.Other++
		}
	}
	// A skipped job lists no steps, so its name is the only evidence.
	if c == (UploadCounts{}) && raw.Conclusion == "skipped" && matches(raw.Name) {
		c.Skipped = 1
	}
	switch c {
	case UploadCounts{}:
		return "not_found", c
	case UploadCounts{Success: c.Success}:
		return "success", c
	case UploadCounts{Skipped: c.Skipped}:
		return "skipped", c
	case UploadCounts{Failure: c.Failure}:
		return "failure", c
	case UploadCounts{Other: c.Other}:
		return "other", c
	}
	return "mixed", c
}

// dedupe keeps one record per key: the most advanced status wins, then the
// smallest canonical JSON. Records that differ at the winning status are
// reported as conflicts; an older, less advanced snapshot is not a conflict.
func dedupe[T any](items []T, keyOf func(T) key, status func(T) string) (map[key]T, []key) {
	type candidate struct {
		item  T
		rank  int
		canon string
	}
	groups := map[key][]candidate{}
	for _, item := range items {
		canon, err := json.Marshal(item)
		if err != nil {
			panic(err) // the raw types hold only strings, integers and slices
		}
		k := keyOf(item)
		groups[k] = append(groups[k], candidate{item, statusRank(status(item)), string(canon)})
	}
	kept := map[key]T{}
	var conflicts []key
	for k, group := range groups {
		slices.SortFunc(group, func(a, b candidate) int {
			return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(a.canon, b.canon))
		})
		kept[k] = group[0].item
		for _, c := range group[1:] {
			if c.rank == group[0].rank && c.canon != group[0].canon {
				conflicts = append(conflicts, k)
				break
			}
		}
	}
	return kept, conflicts
}

func statusRank(status string) int {
	switch status {
	case "completed":
		return 2
	case "in_progress":
		return 1
	}
	return 0
}

func sortedKeys[V any](m map[key]V) []key {
	keys := make([]key, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, compareKeys)
	return keys
}

func differ(a, b string) bool { return a != "" && b != "" && a != b }

func orUnknown(s string) string {
	if s == "" {
		return Unknown
	}
	return s
}
