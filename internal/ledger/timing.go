package ledger

import (
	"fmt"
	"slices"
	"strings"
)

// TimingNote accompanies the JSON and table output of Timing.
const TimingNote = "Wall-clock seconds from job records; not billed time. Medians use measured jobs only."

// Seconds is an optional duration or difference with millisecond precision,
// reported as null when unknown.
type Seconds struct {
	ms    int64
	known bool
}

func (s Seconds) String() string {
	if !s.known {
		return ""
	}
	ms, sign := s.ms, ""
	if ms < 0 {
		ms, sign = -ms, "-"
	}
	text := fmt.Sprintf("%s%d", sign, ms/1000)
	if frac := ms % 1000; frac != 0 {
		text += strings.TrimRight(fmt.Sprintf(".%03d", frac), "0")
	}
	return text
}

// MarshalJSON writes a number, or null when the value is unknown.
func (s Seconds) MarshalJSON() ([]byte, error) {
	if !s.known {
		return []byte("null"), nil
	}
	return []byte(s.String()), nil
}

// Runner is the machine an export says took a job. It is never inferred from
// the labels the job requested.
type Runner struct {
	ID    *int64 `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`

	known bool
}

func newRunner(raw rawJob) Runner {
	return Runner{
		ID:    optionalID(raw.RunnerID),
		Name:  orUnknown(raw.RunnerName),
		Group: orUnknown(raw.RunnerGroup),
		known: raw.RunnerID > 0 || raw.RunnerName != "",
	}
}

// Stat describes one duration over a set of jobs. Eligible is the denominator:
// every job that was not skipped. It always equals Measured + Unknown +
// Rejected, so missing data stays visible next to the median.
type Stat struct {
	Eligible      int     `json:"eligible"`
	Measured      int     `json:"measured"`
	Unknown       int     `json:"unknown"`
	Rejected      int     `json:"rejected"`
	NotApplicable int     `json:"not_applicable"`
	TotalSeconds  Seconds `json:"total_seconds"`
	MedianSeconds Seconds `json:"median_seconds"`

	samples []int64
}

func (s *Stat) add(value Seconds, state string) {
	switch state {
	case NotApplicable:
		s.NotApplicable++
		return
	case Measured:
		s.Measured++
		s.TotalSeconds.ms += value.ms
		s.TotalSeconds.known = true
		s.samples = append(s.samples, value.ms)
	case Rejected:
		s.Rejected++
	default:
		s.Unknown++
	}
	s.Eligible++
}

func (s *Stat) finish() {
	n := len(s.samples)
	if n == 0 {
		return
	}
	slices.Sort(s.samples)
	median := s.samples[n/2]
	if n%2 == 0 {
		median = (s.samples[n/2-1] + median) / 2
	}
	s.MedianSeconds = Seconds{ms: median, known: true}
}

// Sample summarizes a set of jobs. Runner counts leave out skipped jobs, which
// never have a runner.
type Sample struct {
	Jobs             int            `json:"jobs"`
	CreatedToStarted Stat           `json:"created_to_started"`
	Runtime          Stat           `json:"runtime"`
	RunnerObserved   int            `json:"runner_observed"`
	RunnerUnknown    int            `json:"runner_unknown"`
	RunnerGroups     map[string]int `json:"observed_runner_groups"`
}

func newSample() Sample { return Sample{RunnerGroups: map[string]int{}} }

func (s *Sample) add(j TimingJob) {
	s.Jobs++
	s.CreatedToStarted.add(j.CreatedToStarted, j.CreatedToStartedState)
	s.Runtime.add(j.Runtime, j.RuntimeState)
	switch {
	case j.Outcome == "skipped":
	case j.ObservedRunner.known:
		s.RunnerObserved++
		s.RunnerGroups[j.ObservedRunner.Group]++
	default:
		s.RunnerUnknown++
	}
}

func (s *Sample) finish() {
	s.CreatedToStarted.finish()
	s.Runtime.finish()
}

// TimingJob is one job in one run attempt. Name is the logical identity within
// the run and includes the matrix values, as in "test (linux, 1.22)".
type TimingJob struct {
	RunID                 int64    `json:"run_id"`
	RunAttempt            int64    `json:"run_attempt"`
	JobID                 int64    `json:"job_id"`
	WorkflowID            *int64   `json:"workflow_id"`
	Workflow              string   `json:"workflow"`
	Event                 string   `json:"event"`
	Name                  string   `json:"name"`
	Status                string   `json:"status"`
	Outcome               string   `json:"outcome"`
	RequestedLabels       []string `json:"requested_labels"`
	ObservedRunner        Runner   `json:"observed_runner"`
	CreatedAt             string   `json:"created_at"`
	StartedAt             string   `json:"started_at"`
	CompletedAt           string   `json:"completed_at"`
	CreatedToStarted      Seconds  `json:"created_to_started_seconds"`
	CreatedToStartedState string   `json:"created_to_started_state"`
	Runtime               Seconds  `json:"runtime_seconds"`
	RuntimeState          string   `json:"runtime_state"`
}

// Route groups jobs by the full set of labels they requested.
type Route struct {
	RequestedLabels []string `json:"requested_labels"`
	Sample
}

// Recovery is a logical job that failed and then passed in a later attempt of
// the same run.
type Recovery struct {
	RunID            int64  `json:"run_id"`
	Workflow         string `json:"workflow"`
	Name             string `json:"name"`
	FailedAttempt    int64  `json:"failed_attempt"`
	FailedJobID      int64  `json:"failed_job_id"`
	RecoveredAttempt int64  `json:"recovered_attempt"`
	RecoveredJobID   int64  `json:"recovered_job_id"`
}

// RecoveryCounts counts logical jobs per run. Undetermined ones failed, but the
// export cannot show whether a retry fixed them: they have no unique name to
// follow across attempts, or a later attempt is unfinished or missing.
type RecoveryCounts struct {
	Failed       int `json:"failed"`
	Recovered    int `json:"recovered"`
	NotRecovered int `json:"not_recovered"`
	Undetermined int `json:"undetermined"`
}

// TimingSummary covers every job in a timing report.
type TimingSummary struct {
	RunAttempts       int `json:"run_attempts"`
	DuplicatesIgnored int `json:"duplicates_ignored"`
	Sample
	Recovery RecoveryCounts `json:"recovery"`
}

// TimingReport is the complete, sorted job timing result.
type TimingReport struct {
	Kind          string        `json:"report"`
	SchemaVersion int           `json:"schema_version"`
	Note          string        `json:"note"`
	Summary       TimingSummary `json:"summary"`
	Routes        []Route       `json:"routes"`
	Recoveries    []Recovery    `json:"recoveries"`
	Jobs          []TimingJob   `json:"jobs"`
	Issues        []Issue       `json:"issues"`
}

// Timing reports job-level timing. Run records add the event and workflow ID;
// their timestamps are never used in place of a missing job timestamp.
func (in *Input) Timing() TimingReport {
	base := in.Build("upload") // the upload columns are not used here
	rep := TimingReport{
		Kind:          "timing",
		SchemaVersion: 1,
		Note:          TimingNote,
		Summary: TimingSummary{
			RunAttempts:       base.Totals.Attempts,
			DuplicatesIgnored: base.Totals.DuplicatesIgnored,
			Sample:            newSample(),
		},
		Routes: []Route{},
		Jobs:   make([]TimingJob, 0, len(base.Jobs)),
		Issues: base.Issues,
	}

	attempts := map[key]Attempt{}
	for _, a := range base.Attempts {
		attempts[key{a.RunID, a.RunAttempt, 0}] = a
	}
	routes := map[string]*Route{}
	for _, j := range base.Jobs {
		tj := newTimingJob(j, attempts[key{j.RunID, j.RunAttempt, 0}])
		rep.Jobs = append(rep.Jobs, tj)
		rep.Summary.add(tj)

		k := routeKey(tj.RequestedLabels)
		if routes[k] == nil {
			routes[k] = &Route{RequestedLabels: tj.RequestedLabels, Sample: newSample()}
		}
		routes[k].add(tj)
	}
	rep.Summary.finish()
	for _, k := range sortedNames(routes) {
		routes[k].finish()
		rep.Routes = append(rep.Routes, *routes[k])
	}

	var ambiguous []Issue
	rep.Recoveries, rep.Summary.Recovery, ambiguous = recoveries(rep.Jobs, base.Attempts)
	rep.Issues = append(rep.Issues, ambiguous...)
	rep.Issues = append(rep.Issues, missingAttempts(base.Attempts)...)
	sortIssues(rep.Issues)
	return rep
}

func newTimingJob(j Job, a Attempt) TimingJob {
	workflow := j.Workflow
	if workflow == Unknown {
		workflow = a.Workflow
	}
	return TimingJob{
		RunID:                 j.RunID,
		RunAttempt:            j.RunAttempt,
		JobID:                 j.JobID,
		WorkflowID:            optionalID(a.workflowID),
		Workflow:              workflow,
		Event:                 a.Event,
		Name:                  j.Name,
		Status:                j.Status,
		Outcome:               j.Outcome,
		RequestedLabels:       j.Labels,
		ObservedRunner:        j.runner,
		CreatedAt:             j.QueuedAt,
		StartedAt:             j.StartedAt,
		CompletedAt:           j.FinishedAt,
		CreatedToStarted:      Seconds(j.QueueMinutes),
		CreatedToStartedState: j.QueueState,
		Runtime:               Seconds(j.RunMinutes),
		RuntimeState:          j.RunState,
	}
}

func (j TimingJob) failed() bool {
	return j.Status == "completed" && (j.Outcome == "failure" || j.Outcome == "timed_out")
}

func (j TimingJob) passed() bool {
	return j.Status == "completed" && j.Outcome == "success"
}

// concluded reports whether the job's result is final and known.
func (j TimingJob) concluded() bool {
	return j.Status == "completed" && j.Outcome != Unknown
}

// recoveries follows each logical job through the attempts of one run. A pass
// in a different run never counts, even for the same commit. The jobs must be
// sorted by run and attempt.
func recoveries(jobs []TimingJob, attempts []Attempt) ([]Recovery, RecoveryCounts, []Issue) {
	runAttempts := map[int64][]Attempt{}
	for _, a := range attempts {
		runAttempts[a.RunID] = append(runAttempts[a.RunID], a)
	}
	type logical struct {
		run  int64
		name string
	}
	groups := map[logical][]TimingJob{}
	var order []logical
	unfinished := map[key]bool{} // attempts with a job known to be unfinished
	for _, j := range jobs {
		if j.Status != "completed" && j.Status != Unknown {
			unfinished[key{j.RunID, j.RunAttempt, 0}] = true
		}
		k := logical{j.RunID, j.Name}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], j)
	}

	found := []Recovery{}
	var counts RecoveryCounts
	var issues []Issue
	for _, k := range order {
		group := groups[k]
		if !slices.ContainsFunc(group, TimingJob.failed) {
			continue
		}
		counts.Failed++

		unique := k.name != Unknown
		for i := 1; i < len(group); i++ {
			unique = unique && group[i].RunAttempt != group[i-1].RunAttempt
		}
		if !unique {
			counts.Undetermined++
			for _, j := range group {
				if j.failed() {
					issues = append(issues, Issue{j.RunID, j.RunAttempt, j.JobID, "ambiguous_logical_job",
						"job name is missing or repeated within an attempt; recovery cannot be decided"})
				}
			}
			continue
		}

		// The last failure decides: a job that passed and failed again has not
		// recovered.
		var failure, pass *TimingJob
		for i := range group {
			switch {
			case group[i].failed():
				failure, pass = &group[i], nil
			case group[i].passed() && failure != nil && pass == nil:
				pass = &group[i]
			}
		}
		if pass == nil {
			if retryUndecided(group, runAttempts[k.run], unfinished, failure.RunAttempt) {
				counts.Undetermined++
			} else {
				counts.NotRecovered++
			}
			continue
		}
		counts.Recovered++
		found = append(found, Recovery{
			RunID: k.run, Workflow: pass.Workflow, Name: k.name,
			FailedAttempt: failure.RunAttempt, FailedJobID: failure.JobID,
			RecoveredAttempt: pass.RunAttempt, RecoveredJobID: pass.JobID,
		})
	}
	return found, counts, issues
}

// retryUndecided reports whether a job without an exported pass after its last
// failure may still have passed, or may yet pass, in a later attempt. The group
// holds the job's records and attempts holds every known attempt of its run. An
// attempt without a known status is judged by whether it has unfinished jobs.
func retryUndecided(group []TimingJob, attempts []Attempt, unfinished map[key]bool, failed int64) bool {
	last, seen := failed, int64(0)
	for _, a := range attempts {
		if a.RunAttempt <= failed {
			continue
		}
		i := slices.IndexFunc(group, func(j TimingJob) bool { return j.RunAttempt == a.RunAttempt })
		switch {
		case i >= 0:
			if !group[i].concluded() {
				return true
			}
		case a.Jobs == 0:
			return true
		case a.Status == Unknown && unfinished[key{a.RunID, a.RunAttempt, 0}],
			a.Status != "completed" && a.Status != Unknown:
			return true // the job may not have been created yet
		}
		last = max(last, a.RunAttempt)
		seen++
	}
	return seen < last-failed // a gap in the numbers is an attempt not exported
}

// missingAttempts reports runs whose attempt numbers show that job records of
// other attempts exist but were not exported.
func missingAttempts(attempts []Attempt) []Issue {
	last := map[int64]int64{}
	withJobs := map[int64]int64{}
	for _, a := range attempts {
		last[a.RunID] = max(last[a.RunID], a.RunAttempt)
		if a.Jobs > 0 {
			withJobs[a.RunID]++
		}
	}
	var issues []Issue
	for run, n := range last {
		if n > 1 && withJobs[run] < n {
			issues = append(issues, Issue{run, n, 0, "missing_attempts",
				"some attempts of this run have no jobs in the export; recoveries may be missed"})
		}
	}
	return issues // the caller sorts them
}

func routeKey(labels []string) string { return strings.Join(labels, "\x00") }

func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func optionalID(n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return &n
}
