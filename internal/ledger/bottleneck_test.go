package ledger

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// waited returns a completed job of workflow CI, created at 12:00:00, that
// started after the given number of seconds. The extra text adds or overrides
// JSON fields.
func waited(id, seconds int, extra string) string {
	return fmt.Sprintf(`{"id":%d,"run_id":%d,"run_attempt":1,"workflow_name":"CI","name":"job","labels":["linux"],
		"status":"completed","conclusion":"success","created_at":"2026-01-06T12:00:00Z",
		"started_at":"2026-01-06T12:00:%02dZ","completed_at":"2026-01-06T12:30:00Z"%s}`, id, id, seconds, extra)
}

// groupsText shows each group as "name known jobs measured/eligible total".
func groupsText(d Breakdown) string {
	var parts []string
	for _, g := range d.Groups {
		s := g.CreatedToStarted
		parts = append(parts, fmt.Sprintf("%s %t %d %d/%d %s", g.Name, g.Known, g.Jobs, s.Measured, s.Eligible,
			secondsOr(s.TotalSeconds, Unknown)))
	}
	return strings.Join(parts, "; ")
}

func TestBottleneckGroups(t *testing.T) {
	workflow := func(r BottleneckReport) Breakdown { return r.ByWorkflow }
	label := func(r BottleneckReport) Breakdown { return r.ByLabel }
	runner := func(r BottleneckReport) Breakdown { return r.ByRunner }
	tests := []struct {
		name                          string
		docs                          []string
		pick                          func(BottleneckReport) Breakdown
		want                          string
		known, unknown, notApplicable int
	}{
		{"largest total first, unknown last", []string{
			waited(1, 5, ""), waited(2, 9, `,"workflow_name":"Nightly"`), waited(3, 50, `,"workflow_name":""`)},
			workflow, "Nightly true 1 1/1 9; CI true 1 1/1 5; unknown false 1 1/1 50", 2, 1, 0},
		{"ties by name", []string{waited(1, 5, `,"workflow_name":"b"`), waited(2, 5, `,"workflow_name":"a"`)},
			workflow, "a true 1 1/1 5; b true 1 1/1 5", 2, 0, 0},
		{"zero wait before no measurement", []string{
			waited(1, 0, `,"workflow_name":"z"`), waited(2, 5, `,"workflow_name":"a","created_at":null`)},
			workflow, "z true 1 1/1 0; a true 1 0/1 unknown", 2, 0, 0},
		{"run record names the workflow", []string{
			`{"id":1,"run_attempt":1,"name":"Release","status":"completed","conclusion":"success"}`,
			waited(1, 5, `,"workflow_name":""`)},
			workflow, "Release true 1 1/1 5", 1, 0, 0},
		{"job counts under each label once", []string{
			waited(1, 5, `,"labels":["linux","gpu","linux"]`), waited(2, 7, "")},
			label, "linux true 2 2/2 12; gpu true 1 1/1 5", 2, 0, 0},
		{"no label is not a label called unknown", []string{
			waited(1, 5, `,"labels":["unknown"]`), waited(2, 7, `,"labels":[]`), waited(3, 1, `,"labels":[""]`)},
			label, "unknown true 1 1/1 5; unknown false 2 2/2 8", 1, 2, 0},
		{"runner is not inferred", []string{
			waited(1, 5, `,"runner_id":7,"runner_name":"host","runner_group_name":"Pool"`),
			waited(2, 6, `,"runner_id":0,"runner_name":"","runner_group_name":"Pool"`)},
			runner, "host true 1 1/1 5; unknown false 1 1/1 6", 1, 1, 0},
		{"runners sharing a name stay apart", []string{
			waited(1, 5, `,"runner_id":7,"runner_name":"host"`), waited(2, 6, `,"runner_id":8,"runner_name":"host"`)},
			runner, "host true 1 1/1 6; host true 1 1/1 5", 2, 0, 0},
		{"skipped job has no runner", []string{waited(1, 5, `,"conclusion":"skipped"`)},
			runner, "", 0, 0, 1},
		{"skipped job is not eligible", []string{waited(1, 5, `,"conclusion":"skipped"`)},
			workflow, "CI true 1 0/0 unknown", 1, 0, 0},
		{"empty export", []string{`{"jobs":[]}`}, label, "", 0, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := load(t, tt.docs...).Bottlenecks()
			d := tt.pick(r)
			if got := groupsText(d); got != tt.want {
				t.Errorf("groups = %q, want %q", got, tt.want)
			}
			if d.KnownJobs != tt.known || d.UnknownJobs != tt.unknown || d.NotApplicableJobs != tt.notApplicable {
				t.Errorf("coverage = %d known, %d unknown, %d not applicable, want %d, %d, %d",
					d.KnownJobs, d.UnknownJobs, d.NotApplicableJobs, tt.known, tt.unknown, tt.notApplicable)
			}
			for _, d := range []Breakdown{r.ByWorkflow, r.ByLabel, r.ByRunner} {
				if d.KnownJobs+d.UnknownJobs+d.NotApplicableJobs != r.Summary.Jobs {
					t.Errorf("coverage does not add up to %d jobs: %+v", r.Summary.Jobs, d)
				}
			}
			text := marshal(t, r)
			if strings.Contains(text, `"groups":null`) || strings.Contains(text, `"issues":null`) {
				t.Errorf("empty list written as null: %s", text)
			}

			reversed := slices.Clone(tt.docs)
			slices.Reverse(reversed)
			if text != marshal(t, load(t, reversed...).Bottlenecks()) {
				t.Error("output depends on input order")
			}
		})
	}
}

func TestBottleneckCoverage(t *testing.T) {
	r := load(t,
		waited(1, 4, ""),
		waited(2, 9, ""),
		waited(3, 5, `,"created_at":null`),
		waited(4, 5, `,"created_at":"2026-01-06T12:10:00Z"`),
		waited(5, 5, `,"conclusion":"skipped"`),
		// Still queued: its placeholder start time must not look like no wait.
		waited(6, 0, `,"status":"queued","conclusion":"","completed_at":null`),
		waited(1, 4, ""),
	).Bottlenecks()
	if r.Summary.DuplicatesIgnored != 1 || r.Summary.RunAttempts != 6 {
		t.Errorf("summary = %+v", r.Summary)
	}
	for name, w := range map[string]Wait{
		"summary": r.Summary.Wait, "workflow": r.ByWorkflow.Groups[0].Wait, "label": r.ByLabel.Groups[0].Wait,
	} {
		s := w.CreatedToStarted
		if w.Jobs != 6 || s.Eligible != 5 || s.Measured != 2 || s.Unknown != 2 || s.Rejected != 1 || s.NotApplicable != 1 {
			t.Errorf("%s coverage = %+v", name, w)
		}
		if s.TotalSeconds.String() != "13" || s.MedianSeconds.String() != "6.5" || w.Longest.String() != "9" {
			t.Errorf("%s total %s, median %s, longest %s, want 13, 6.5, 9", name, s.TotalSeconds, s.MedianSeconds, w.Longest)
		}
	}
}

func TestBottleneckUntrustedNames(t *testing.T) {
	r := load(t, waited(1, 5, `,"workflow_name":"=1+1","labels":["a\tb\u001b[31m"],"runner_name":"@x","runner_group_name":"-y"`)).Bottlenecks()
	var table, csv bytes.Buffer
	if err := r.WriteTable(&table); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteCSV(&csv); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(table.String(), "\t\x1b") {
		t.Errorf("control character in table: %q", table.String())
	}
	for _, want := range []string{"workflow,true,'=1+1,", "observed_runner,true,'@x,,'-y,"} {
		if !strings.Contains(csv.String(), want) {
			t.Errorf("CSV lacks %q:\n%s", want, csv.String())
		}
	}
}
