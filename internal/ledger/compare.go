package ledger

import (
	"cmp"
	"slices"
)

// CompareNote accompanies the JSON and table output of Compare.
const CompareNote = "Normal workload: first-attempt jobs that succeeded. Medians use measured jobs only. A difference does not prove its cause."

// Workload statuses: whether both exports hold normal jobs for the workload.
const (
	Compared   = "compared"
	BeforeOnly = "before_only"
	AfterOnly  = "after_only"
)

// Changes between two medians, or between two sets of requested labels.
const (
	Faster  = "faster"
	Slower  = "slower"
	Same    = "same"
	Changed = "changed"
)

// Comparison is the complete, sorted before/after result.
type Comparison struct {
	Kind          string            `json:"report"`
	SchemaVersion int               `json:"schema_version"`
	Note          string            `json:"note"`
	Summary       ComparisonSummary `json:"summary"`
	Before        Side              `json:"before"`
	After         Side              `json:"after"`
	Workloads     []Workload        `json:"workloads"`
}

// ComparisonSummary counts workloads. The directions cover compared ones only.
type ComparisonSummary struct {
	Compared         int        `json:"compared"`
	BeforeOnly       int        `json:"before_only"`
	AfterOnly        int        `json:"after_only"`
	SharedJobs       int        `json:"shared_jobs"` // job attempts present in both exports
	CreatedToStarted Directions `json:"created_to_started"`
	Runtime          Directions `json:"runtime"`
}

// Directions counts workloads by how a median changed.
type Directions struct {
	Faster  int `json:"faster"`
	Slower  int `json:"slower"`
	Same    int `json:"same"`
	Unknown int `json:"unknown"`
}

func (d *Directions) add(change string) {
	switch change {
	case Faster:
		d.Faster++
	case Slower:
		d.Slower++
	case Same:
		d.Same++
	default:
		d.Unknown++
	}
}

// Side describes one export. AllJobs covers every job, so what the comparison
// leaves out stays visible. NormalJobs and the three exclusions add up to it.
type Side struct {
	AllJobs          TimingSummary `json:"all_jobs"`
	NormalJobs       int           `json:"normal_jobs"`
	ExcludedRetries  int           `json:"excluded_retries"`
	ExcludedOutcome  int           `json:"excluded_outcome"`
	ExcludedIdentity int           `json:"excluded_identity"`
	Issues           []Issue       `json:"issues"`
}

// Workload is one logical job of one workflow, matched by name across exports.
type Workload struct {
	Workflow         string         `json:"workflow"`
	Name             string         `json:"name"`
	Status           string         `json:"status"`
	RouteChange      string         `json:"route_change"`
	Before           WorkloadSample `json:"before"`
	After            WorkloadSample `json:"after"`
	CreatedToStarted Delta          `json:"created_to_started"`
	Runtime          Delta          `json:"runtime"`
}

// WorkloadSample holds the normal jobs of a workload on one side.
type WorkloadSample struct {
	RequestedRoutes [][]string `json:"requested_routes"`
	Sample
}

// Delta is the median after minus the median before.
type Delta struct {
	MedianSeconds Seconds `json:"median_delta_seconds"`
	Change        string  `json:"change"`
}

type workloadKey struct{ workflow, name string }

// Compare matches the normal workload of two exports. Workloads are compared
// one by one and never pooled, so a different mix of jobs does not look like a
// change in speed.
func Compare(before, after *Input) Comparison {
	b, a := before.Timing(), after.Timing()
	cmpr := Comparison{Kind: "comparison", SchemaVersion: 1, Note: CompareNote, Workloads: []Workload{}}

	seen := map[key]bool{}
	for _, j := range b.Jobs {
		seen[key{j.RunID, j.RunAttempt, j.JobID}] = true
	}
	for _, j := range a.Jobs {
		if seen[key{j.RunID, j.RunAttempt, j.JobID}] {
			cmpr.Summary.SharedJobs++
		}
	}

	var beforeSamples, afterSamples map[workloadKey]WorkloadSample
	cmpr.Before, beforeSamples = newSide(b)
	cmpr.After, afterSamples = newSide(a)

	keys := make([]workloadKey, 0, len(beforeSamples)+len(afterSamples))
	for k := range beforeSamples {
		keys = append(keys, k)
	}
	for k := range afterSamples {
		if _, ok := beforeSamples[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(x, y workloadKey) int {
		return cmp.Or(cmp.Compare(x.workflow, y.workflow), cmp.Compare(x.name, y.name))
	})
	for _, k := range keys {
		w := newWorkload(k, beforeSamples, afterSamples)
		switch w.Status {
		case BeforeOnly:
			cmpr.Summary.BeforeOnly++
		case AfterOnly:
			cmpr.Summary.AfterOnly++
		default:
			cmpr.Summary.Compared++
			cmpr.Summary.CreatedToStarted.add(w.CreatedToStarted.Change)
			cmpr.Summary.Runtime.add(w.Runtime.Change)
		}
		cmpr.Workloads = append(cmpr.Workloads, w)
	}
	return cmpr
}

// newSide selects the normal jobs. Retries are left out because a rerun often
// repeats only the failed jobs, and other outcomes because they stop early.
func newSide(rep TimingReport) (Side, map[workloadKey]WorkloadSample) {
	side := Side{AllJobs: rep.Summary, Issues: rep.Issues}
	groups := map[workloadKey]*WorkloadSample{}
	routes := map[workloadKey]map[string][]string{}
	for _, j := range rep.Jobs {
		switch {
		case j.RunAttempt > 1:
			side.ExcludedRetries++
			continue
		case !j.passed():
			side.ExcludedOutcome++
			continue
		case j.Workflow == Unknown || j.Name == Unknown:
			side.ExcludedIdentity++
			continue
		}
		side.NormalJobs++
		k := workloadKey{j.Workflow, j.Name}
		if groups[k] == nil {
			groups[k] = &WorkloadSample{Sample: newSample()}
			routes[k] = map[string][]string{}
		}
		groups[k].add(j)
		routes[k][routeKey(j.RequestedLabels)] = j.RequestedLabels
	}

	samples := make(map[workloadKey]WorkloadSample, len(groups))
	for k, g := range groups {
		g.finish()
		for _, name := range sortedNames(routes[k]) {
			g.RequestedRoutes = append(g.RequestedRoutes, routes[k][name])
		}
		samples[k] = *g
	}
	return side, samples
}

func newWorkload(k workloadKey, before, after map[workloadKey]WorkloadSample) Workload {
	w := Workload{Workflow: k.workflow, Name: k.name, Status: Compared}
	var inBefore, inAfter bool
	if w.Before, inBefore = before[k]; !inBefore {
		w.Status = AfterOnly
		w.Before = WorkloadSample{RequestedRoutes: [][]string{}, Sample: newSample()}
	}
	if w.After, inAfter = after[k]; !inAfter {
		w.Status = BeforeOnly
		w.After = WorkloadSample{RequestedRoutes: [][]string{}, Sample: newSample()}
	}
	w.RouteChange = routeChange(w.Before.RequestedRoutes, w.After.RequestedRoutes)
	w.CreatedToStarted = newDelta(w.Before.CreatedToStarted, w.After.CreatedToStarted)
	w.Runtime = newDelta(w.Before.Runtime, w.After.Runtime)
	return w
}

// routeChange compares requested labels only. An export without labels says
// nothing about the route.
func routeChange(before, after [][]string) string {
	noLabels := func(labels []string) bool { return len(labels) == 0 }
	if len(before) == 0 || len(after) == 0 ||
		slices.ContainsFunc(before, noLabels) || slices.ContainsFunc(after, noLabels) {
		return Unknown
	}
	if slices.EqualFunc(before, after, slices.Equal[[]string]) {
		return Same
	}
	return Changed
}

func newDelta(before, after Stat) Delta {
	b, a := before.MedianSeconds, after.MedianSeconds
	if !b.known || !a.known {
		return Delta{Change: Unknown}
	}
	d := Delta{MedianSeconds: Seconds{ms: a.ms - b.ms, known: true}, Change: Same}
	switch {
	case d.MedianSeconds.ms < 0:
		d.Change = Faster
	case d.MedianSeconds.ms > 0:
		d.Change = Slower
	}
	return d
}
