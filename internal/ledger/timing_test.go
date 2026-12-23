package ledger

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func load(t *testing.T, docs ...string) *Input {
	t.Helper()
	in := &Input{}
	for _, d := range docs {
		if err := in.Add([]byte(d)); err != nil {
			t.Fatalf("Add(%s): %v", d, err)
		}
	}
	return in
}

// ended returns a completed job of workflow CI: created at 12:05:02, started at
// 12:05:07 and completed at 12:05:27 on the route "linux".
func ended(id, run, attempt int, name, conclusion string) string {
	return fmt.Sprintf(`{"id":%d,"run_id":%d,"run_attempt":%d,"workflow_name":"CI","name":%q,"labels":["linux"],
		"head_sha":"aaaa","status":"completed","conclusion":%q,"created_at":"2026-01-06T12:05:02Z",
		"started_at":"2026-01-06T12:05:07Z","completed_at":"2026-01-06T12:05:27Z"}`, id, run, attempt, name, conclusion)
}

// unfinished returns a job of workflow CI that has no conclusion yet.
func unfinished(id, run, attempt int, name, status string) string {
	return fmt.Sprintf(`{"id":%d,"run_id":%d,"run_attempt":%d,"workflow_name":"CI","name":%q,"labels":["linux"],
		"status":%q,"conclusion":null,"created_at":"2026-01-06T12:05:02Z"}`, id, run, attempt, name, status)
}

// runRecord returns the record of one attempt of a run of workflow CI.
func runRecord(run, attempt int, status, conclusion string) string {
	return fmt.Sprintf(`{"id":%d,"run_attempt":%d,"name":"CI","status":%q,"conclusion":%q}`, run, attempt, status, conclusion)
}

func TestDependentJobTiming(t *testing.T) {
	run := `{"id":1,"run_attempt":1,"workflow_id":9,"name":"CI","event":"push","status":"completed","conclusion":"failure",
		"created_at":"2026-01-06T12:00:00Z","run_started_at":"2026-01-06T12:00:00Z"}`
	job := ended(1, 1, 1, "test (linux)", "failure")
	created := `"2026-01-06T12:05:02Z"`
	tests := []struct {
		name, job           string
		start, state, code  string
		measured, uncounted int
	}{
		{"measured", job, "5", Measured, "", 1, 0},
		{"missing", strings.Replace(job, created, "null", 1), "", Unknown, "", 0, 1},
		{"invalid", strings.Replace(job, created, `"soon"`, 1), "", Unknown, "invalid_timestamp", 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := load(t, run, tt.job).Timing()
			j := r.Jobs[0]
			if j.CreatedToStarted.String() != tt.start || j.CreatedToStartedState != tt.state {
				t.Errorf("created to start = %q %s, want %q %s", j.CreatedToStarted, j.CreatedToStartedState, tt.start, tt.state)
			}
			if j.Runtime.String() != "20" || j.RuntimeState != Measured {
				t.Errorf("runtime = %q %s, want 20 measured", j.Runtime, j.RuntimeState)
			}
			if j.WorkflowID == nil || *j.WorkflowID != 9 || j.RunID != 1 || j.RunAttempt != 1 || j.JobID != 1 {
				t.Errorf("wrong identity: %+v", j)
			}
			s := r.Summary.CreatedToStarted
			if s.Eligible != 1 || s.Measured != tt.measured || s.Unknown != tt.uncounted {
				t.Errorf("coverage = %+v", s)
			}
			if len(r.Issues) > 1 || len(r.Issues) == 1 && r.Issues[0].Code != tt.code || len(r.Issues) == 0 && tt.code != "" {
				t.Errorf("issues = %v, want %q", r.Issues, tt.code)
			}
		})
	}
}

func TestRecovery(t *testing.T) {
	const name = "test (linux, 1.22)"
	failed := ended(1, 1, 1, name, "failure")
	tests := []struct {
		name  string
		docs  []string
		want  RecoveryCounts
		pair  string
		codes string
	}{
		{"same job passes on retry", []string{failed, ended(2, 1, 2, name, "success")},
			RecoveryCounts{Failed: 1, Recovered: 1}, "1/1 2/2", ""},
		{"timeout counts as a failure", []string{ended(1, 1, 1, name, "timed_out"), ended(2, 1, 2, name, "success")},
			RecoveryCounts{Failed: 1, Recovered: 1}, "1/1 2/2", ""},
		{"last failure before the pass", []string{failed, ended(2, 1, 2, name, "failure"), ended(3, 1, 3, name, "success")},
			RecoveryCounts{Failed: 1, Recovered: 1}, "2/2 3/3", ""},
		{"no retry", []string{failed},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"pass in another run of the same commit", []string{failed, ended(2, 2, 1, name, "success")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"another matrix entry passes", []string{failed, ended(2, 1, 2, "test (linux, stable)", "success")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"fails again after passing", []string{failed, ended(2, 1, 2, name, "success"), ended(3, 1, 3, name, "failure")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"cancelled is not a failure", []string{ended(1, 1, 1, name, "cancelled"), ended(2, 1, 2, name, "success")},
			RecoveryCounts{}, "", ""},
		{"repeated name", []string{failed, ended(2, 1, 1, name, "success"), ended(3, 1, 2, name, "success")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", "ambiguous_logical_job"},
		{"missing name", []string{ended(1, 1, 1, "", "failure"), ended(2, 1, 2, "", "success")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", "ambiguous_logical_job"},
		{"first attempt not exported", []string{ended(2, 1, 2, name, "success")},
			RecoveryCounts{}, "", "missing_attempts"},
		{"retry in progress", []string{failed, unfinished(2, 1, 2, name, "in_progress")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", ""},
		{"retry queued", []string{failed, unfinished(2, 1, 2, name, "queued")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", ""},
		{"retry completed without conclusion", []string{failed, ended(2, 1, 2, name, "")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", "inconsistent_status"},
		{"job not yet listed in unfinished retry", []string{failed, ended(2, 1, 2, "build", "success"), runRecord(1, 2, "in_progress", "")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", ""},
		{"job not yet listed in unfinished retry, jobs only", []string{failed, unfinished(2, 1, 2, "build", "in_progress")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", ""},
		{"job absent from finished retry", []string{failed, ended(2, 1, 2, "build", "success"), runRecord(1, 2, "completed", "success")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"later attempt known only from its run record", []string{failed, runRecord(1, 2, "completed", "success")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", "missing_attempts"},
		{"gap after the failure", []string{failed, ended(2, 1, 3, "build", "success")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", "missing_attempts"},
		{"gap before the last failure", []string{failed, ended(3, 1, 3, name, "failure")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", "missing_attempts"},
		{"gap before the pass", []string{failed, ended(3, 1, 3, name, "success")},
			RecoveryCounts{Failed: 1, Recovered: 1}, "1/1 3/3", "missing_attempts"},
		{"retry cancelled", []string{failed, ended(2, 1, 2, name, "cancelled")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"retry skipped", []string{failed, ended(2, 1, 2, name, "skipped")},
			RecoveryCounts{Failed: 1, NotRecovered: 1}, "", ""},
		{"retry cancelled, next one unfinished", []string{failed, ended(2, 1, 2, name, "cancelled"), unfinished(3, 1, 3, name, "in_progress")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", ""},
		{"gap before a cancelled retry", []string{failed, ended(3, 1, 3, name, "cancelled")},
			RecoveryCounts{Failed: 1, Undetermined: 1}, "", "missing_attempts"},
		{"unfinished attempt after the pass", []string{failed, ended(2, 1, 2, name, "success"), unfinished(3, 1, 3, name, "in_progress")},
			RecoveryCounts{Failed: 1, Recovered: 1}, "1/1 2/2", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := load(t, tt.docs...).Timing()
			if r.Summary.Recovery != tt.want {
				t.Errorf("counts = %+v, want %+v", r.Summary.Recovery, tt.want)
			}
			var pairs, codes []string
			for _, rec := range r.Recoveries {
				pairs = append(pairs, fmt.Sprintf("%d/%d %d/%d",
					rec.FailedAttempt, rec.FailedJobID, rec.RecoveredAttempt, rec.RecoveredJobID))
			}
			if got := strings.Join(pairs, ","); got != tt.pair {
				t.Errorf("recoveries = %q, want %q", got, tt.pair)
			}
			for _, i := range r.Issues {
				codes = append(codes, i.Code)
			}
			if got := strings.Join(codes, ","); got != tt.codes {
				t.Errorf("issues = %q, want %q", got, tt.codes)
			}

			reversed := slices.Clone(tt.docs)
			slices.Reverse(reversed)
			if marshal(t, r) != marshal(t, load(t, reversed...).Timing()) {
				t.Error("output depends on input order")
			}
		})
	}
}

func TestRequestedRouteIsNotObservedRunner(t *testing.T) {
	bare := ended(1, 1, 1, "a", "success")
	onRunner := strings.Replace(ended(2, 1, 1, "b", "success"), `"head_sha"`,
		`"runner_id":7,"runner_name":"host-7","runner_group_name":"Pool","head_sha"`, 1)
	r := load(t, bare, onRunner).Timing()
	if len(r.Routes) != 1 {
		t.Fatalf("routes = %+v, want one", r.Routes)
	}
	route := r.Routes[0]
	if route.Jobs != 2 || route.RunnerObserved != 1 || route.RunnerUnknown != 1 || route.RunnerGroups["Pool"] != 1 {
		t.Errorf("route = %+v", route)
	}
	if got := r.Jobs[0].ObservedRunner; got.known || got.ID != nil || got.Name != Unknown {
		t.Errorf("runner inferred from labels: %+v", got)
	}
	if got := r.Jobs[1].ObservedRunner; got.ID == nil || *got.ID != 7 || got.Name != "host-7" {
		t.Errorf("observed runner = %+v", got)
	}
}

func TestCompareUsesNormalWorkload(t *testing.T) {
	before := load(t,
		ended(1, 1, 1, "build", "success"),
		ended(2, 1, 1, "test", "failure"),
		ended(3, 1, 2, "test", "success"),
		ended(4, 1, 1, "", "success"),
	)
	c := Compare(before, before)
	side := c.Before
	if side.NormalJobs != 1 || side.ExcludedOutcome != 1 || side.ExcludedRetries != 1 || side.ExcludedIdentity != 1 || side.AllJobs.Jobs != 4 {
		t.Errorf("side = %+v", side)
	}
	if len(c.Workloads) != 1 || c.Workloads[0].Name != "build" {
		t.Fatalf("workloads = %+v", c.Workloads)
	}
	w := c.Workloads[0]
	if w.RouteChange != Same || w.Runtime.Change != Same || w.Runtime.MedianSeconds.String() != "0" {
		t.Errorf("workload = %+v", w)
	}
	if c.Summary.SharedJobs != 4 {
		t.Errorf("shared jobs = %d, want 4", c.Summary.SharedJobs)
	}
}

func TestCompareEmptySide(t *testing.T) {
	c := Compare(load(t, `{"jobs":[]}`), load(t, ended(1, 1, 1, "build", "success")))
	if c.Summary.AfterOnly != 1 || c.Summary.Compared != 0 || c.Summary.Runtime != (Directions{}) {
		t.Errorf("summary = %+v", c.Summary)
	}
	if d := c.Workloads[0].Runtime; d.Change != Unknown || d.MedianSeconds.known {
		t.Errorf("delta = %+v, want unknown", d)
	}
	if text := marshal(t, c); strings.Contains(text, `"requested_routes":null`) || strings.Contains(text, `"issues":null`) {
		t.Errorf("empty list written as null: %s", text)
	}
}

func TestSecondsFormat(t *testing.T) {
	for ms, want := range map[int64]string{0: "0", 5000: "5", 4500: "4.5", 1: "0.001", -500: "-0.5", -10000: "-10"} {
		if got := (Seconds{ms: ms, known: true}).String(); got != want {
			t.Errorf("%d ms = %s, want %s", ms, got, want)
		}
	}
	if got := marshal(t, Seconds{}); got != "null" {
		t.Errorf("unknown = %s, want null", got)
	}
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
