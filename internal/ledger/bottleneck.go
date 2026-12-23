package ledger

import (
	"cmp"
	"slices"
)

// BottleneckNote accompanies the JSON and table output of Bottlenecks.
const BottleneckNote = "Wall-clock seconds from job creation to start. Largest measured total first, unknown last. " +
	"A job counts under every label it requested, so label rows overlap."

// Wait summarizes how long a set of jobs took to start.
type Wait struct {
	Jobs             int     `json:"jobs"`
	CreatedToStarted Stat    `json:"created_to_started"`
	Longest          Seconds `json:"longest_seconds"`
}

func (w *Wait) add(j TimingJob) {
	w.Jobs++
	w.CreatedToStarted.add(j.CreatedToStarted, j.CreatedToStartedState)
	if j.CreatedToStartedState == Measured && (!w.Longest.known || j.CreatedToStarted.ms > w.Longest.ms) {
		w.Longest = j.CreatedToStarted
	}
}

// WaitGroup is the wait of the jobs that share one workflow, label or runner.
// Known is false for the group of jobs whose value the export does not give, so
// a label that is really called "unknown" stays apart from it. Runner is set
// only when grouping by runner.
type WaitGroup struct {
	Known  bool    `json:"known"`
	Name   string  `json:"name"`
	Runner *Runner `json:"runner,omitempty"`
	Wait
}

// Breakdown splits every job in the export by one property. The three counts
// add up to the number of jobs. Not applicable covers skipped jobs when
// grouping by runner, because they never have one; they are in no group.
type Breakdown struct {
	KnownJobs         int         `json:"known_jobs"`
	UnknownJobs       int         `json:"unknown_jobs"`
	NotApplicableJobs int         `json:"not_applicable_jobs"`
	Groups            []WaitGroup `json:"groups"`
}

// BottleneckSummary covers every job in a bottleneck report once.
type BottleneckSummary struct {
	RunAttempts       int `json:"run_attempts"`
	DuplicatesIgnored int `json:"duplicates_ignored"`
	Wait
}

// BottleneckReport shows where jobs waited to start.
type BottleneckReport struct {
	Kind          string            `json:"report"`
	SchemaVersion int               `json:"schema_version"`
	Note          string            `json:"note"`
	Summary       BottleneckSummary `json:"summary"`
	ByWorkflow    Breakdown         `json:"by_workflow"`
	ByLabel       Breakdown         `json:"by_requested_label"`
	ByRunner      Breakdown         `json:"by_observed_runner"`
	Issues        []Issue           `json:"issues"`
}

// Bottlenecks groups the creation-to-start time of every job by workflow, by
// each requested label and by observed runner.
func (in *Input) Bottlenecks() BottleneckReport {
	base := in.Timing()
	rep := BottleneckReport{
		Kind:          "bottlenecks",
		SchemaVersion: 1,
		Note:          BottleneckNote,
		Summary: BottleneckSummary{
			RunAttempts:       base.Summary.RunAttempts,
			DuplicatesIgnored: base.Summary.DuplicatesIgnored,
		},
		ByWorkflow: breakdown(base.Jobs, workflowKeys),
		ByLabel:    breakdown(base.Jobs, labelKeys),
		ByRunner:   breakdown(base.Jobs, runnerKeys),
		Issues:     base.Issues,
	}
	for _, j := range base.Jobs {
		rep.Summary.add(j)
	}
	rep.Summary.CreatedToStarted.finish()
	return rep
}

// waitKey identifies a group. The runner fields are empty unless grouping by
// runner; the whole runner is the key because names alone can repeat.
type waitKey struct {
	known       bool
	name        string
	runnerID    int64
	runnerGroup string
}

func workflowKeys(j TimingJob) []waitKey {
	return []waitKey{{known: j.Workflow != Unknown, name: j.Workflow}}
}

func labelKeys(j TimingJob) []waitKey {
	labels := slices.Clone(j.RequestedLabels)
	slices.Sort(labels)
	var keys []waitKey
	for _, label := range slices.Compact(labels) { // a repeated label is one request
		if label != "" {
			keys = append(keys, waitKey{known: true, name: label})
		}
	}
	if len(keys) == 0 {
		return []waitKey{{name: Unknown}}
	}
	return keys
}

func runnerKeys(j TimingJob) []waitKey {
	r := j.ObservedRunner
	switch {
	case j.Outcome == "skipped":
		return nil
	case !r.known:
		return []waitKey{{name: Unknown, runnerGroup: Unknown}}
	}
	k := waitKey{known: true, name: r.Name, runnerGroup: r.Group}
	if r.ID != nil {
		k.runnerID = *r.ID
	}
	return []waitKey{k}
}

// breakdown adds each job to the group of every key it has. A job without keys
// is not applicable.
func breakdown(jobs []TimingJob, keysOf func(TimingJob) []waitKey) Breakdown {
	d := Breakdown{Groups: []WaitGroup{}}
	groups := map[waitKey]*WaitGroup{}
	var order []waitKey
	for _, j := range jobs {
		keys := keysOf(j)
		switch {
		case len(keys) == 0:
			d.NotApplicableJobs++
		case keys[0].known:
			d.KnownJobs++
		default:
			d.UnknownJobs++
		}
		for _, k := range keys {
			if groups[k] == nil {
				groups[k] = newWaitGroup(k)
				order = append(order, k)
			}
			groups[k].add(j)
		}
	}

	slices.SortFunc(order, func(a, b waitKey) int {
		if a.known != b.known {
			if a.known {
				return -1
			}
			return 1
		}
		return cmp.Or(
			cmp.Compare(waitRank(groups[b]), waitRank(groups[a])),
			cmp.Compare(a.name, b.name), cmp.Compare(a.runnerGroup, b.runnerGroup), cmp.Compare(a.runnerID, b.runnerID))
	})
	for _, k := range order {
		groups[k].CreatedToStarted.finish()
		d.Groups = append(d.Groups, *groups[k])
	}
	return d
}

func newWaitGroup(k waitKey) *WaitGroup {
	g := &WaitGroup{Known: k.known, Name: k.name}
	if k.runnerGroup != "" {
		g.Runner = &Runner{ID: optionalID(k.runnerID), Name: k.name, Group: k.runnerGroup, known: k.known}
	}
	return g
}

// waitRank puts a group without measurements after one that measured zero.
func waitRank(g *WaitGroup) int64 {
	if total := g.CreatedToStarted.TotalSeconds; total.known {
		return total.ms
	}
	return -1
}
