package ledger

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func build(t *testing.T, docs ...string) Report {
	t.Helper()
	var in Input
	for _, d := range docs {
		if err := in.Add([]byte(d)); err != nil {
			t.Fatalf("Add(%s): %v", d, err)
		}
	}
	return in.Build("upload")
}

// timed returns a job in run 1 with the given state and clock times. An empty
// time becomes null.
func timed(id, attempt int, status, conclusion, queued, started, finished string) string {
	at := func(clock string) string {
		if clock == "" {
			return "null"
		}
		return `"2026-01-05T` + clock + `:00Z"`
	}
	return fmt.Sprintf(`{"id":%d,"run_id":1,"run_attempt":%d,"name":"j","status":%q,"conclusion":%q,
		"created_at":%s,"started_at":%s,"completed_at":%s}`,
		id, attempt, status, conclusion, at(queued), at(started), at(finished))
}

func codes(r Report) string {
	var out []string
	for _, i := range r.Issues {
		out = append(out, i.Code)
	}
	return strings.Join(out, ",")
}

func render(t *testing.T, r Report) string {
	t.Helper()
	var b bytes.Buffer
	for _, write := range []func() error{
		func() error { return r.WriteJSON(&b) },
		func() error { return r.WriteCSV(&b) },
		func() error { return r.WriteTable(&b) },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func TestDurations(t *testing.T) {
	tests := []struct {
		name                       string
		job                        string
		queue, queueState          string
		runMinutes, runState, code string
	}{
		{"measured", timed(1, 1, "completed", "success", "10:00", "10:03", "10:08"), "3.00", Measured, "5.00", Measured, ""},
		{"zero", timed(1, 1, "completed", "success", "10:00", "10:00", "10:00"), "0.00", Measured, "0.00", Measured, ""},
		{"missing start", timed(1, 1, "completed", "cancelled", "10:00", "", "10:08"), "", Unknown, "", Unknown, ""},
		{"missing queue", timed(1, 1, "completed", "success", "", "10:03", "10:08"), "", Unknown, "5.00", Measured, ""},
		{"negative queue", timed(1, 1, "completed", "success", "10:04", "10:03", "10:08"), "", Rejected, "5.00", Measured, "negative_queue"},
		{"negative run", timed(1, 1, "completed", "success", "10:00", "10:03", "10:02"), "3.00", Measured, "", Rejected, "negative_run"},
		{"in progress", timed(1, 1, "in_progress", "", "10:00", "10:03", ""), "3.00", Measured, "", Unknown, ""},
		{"queued with placeholder start", timed(1, 1, "queued", "", "10:00", "10:00", ""), "", Unknown, "", Unknown, ""},
		{"skipped", timed(1, 1, "completed", "skipped", "10:00", "10:01", "10:00"), "", NotApplicable, "", NotApplicable, ""},
		{"finish on unfinished job", timed(1, 1, "in_progress", "", "10:00", "10:03", "10:08"), "3.00", Measured, "", Unknown, "inconsistent_status"},
		{"completed without conclusion", timed(1, 1, "completed", "", "10:00", "10:03", "10:08"), "3.00", Measured, "5.00", Measured, "inconsistent_status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := build(t, tt.job)
			j := r.Jobs[0]
			if j.QueueMinutes.String() != tt.queue || j.QueueState != tt.queueState {
				t.Errorf("queue = %q %s, want %q %s", j.QueueMinutes, j.QueueState, tt.queue, tt.queueState)
			}
			if j.RunMinutes.String() != tt.runMinutes || j.RunState != tt.runState {
				t.Errorf("run = %q %s, want %q %s", j.RunMinutes, j.RunState, tt.runMinutes, tt.runState)
			}
			if got := codes(r); got != tt.code {
				t.Errorf("issues = %q, want %q", got, tt.code)
			}
		})
	}
}

func TestTimestampNormalization(t *testing.T) {
	tests := []struct{ in, want, code string }{
		{`"2026-01-05T12:00:00+02:00"`, "2026-01-05T10:00:00Z", ""},
		{`null`, Unknown, ""},
		{`""`, Unknown, ""},
		{`"0001-01-01T00:00:00Z"`, Unknown, ""},
		{`"yesterday"`, Unknown, "invalid_timestamp"},
		{`1767607200`, Unknown, "invalid_timestamp"},
	}
	for _, tt := range tests {
		r := build(t, `{"id":1,"run_id":1,"run_attempt":1,"status":"queued","created_at":`+tt.in+`}`)
		if got := r.Jobs[0].QueuedAt; got != tt.want {
			t.Errorf("%s: queued_at = %q, want %q", tt.in, got, tt.want)
		}
		if got := codes(r); got != tt.code {
			t.Errorf("%s: issues = %q, want %q", tt.in, got, tt.code)
		}
	}
}

func TestDuplicatesAndRetries(t *testing.T) {
	first := timed(1, 1, "completed", "failure", "10:00", "10:03", "10:08")
	retry := timed(2, 2, "completed", "success", "10:10", "10:11", "10:13")
	r := build(t, first, first, retry)
	if len(r.Jobs) != 2 || len(r.Attempts) != 2 || r.Totals.DuplicatesIgnored != 1 {
		t.Fatalf("jobs=%d attempts=%d duplicates=%d, want 2, 2, 1", len(r.Jobs), len(r.Attempts), r.Totals.DuplicatesIgnored)
	}
	if q, m := r.Totals.QueueMinutes.String(), r.Totals.RunMinutes.String(); q != "4.00" || m != "7.00" {
		t.Errorf("totals = %s/%s, want 4.00/7.00", q, m)
	}
	if len(r.Issues) != 0 {
		t.Errorf("unexpected issues: %v", r.Issues)
	}
}

func TestLaterSnapshotWins(t *testing.T) {
	early := timed(1, 1, "in_progress", "", "10:00", "10:03", "")
	late := timed(1, 1, "completed", "success", "10:00", "10:03", "10:08")
	for _, docs := range [][]string{{early, late}, {late, early}} {
		r := build(t, docs...)
		if len(r.Jobs) != 1 || r.Jobs[0].Outcome != "success" || len(r.Issues) != 0 {
			t.Errorf("got %+v, issues %v", r.Jobs, r.Issues)
		}
	}
}

func TestInconsistentMetadata(t *testing.T) {
	run := `{"id":1,"run_attempt":1,"name":"CI","head_sha":"aaaa","status":"completed","conclusion":"success"}`
	tests := []struct {
		name string
		docs []string
		want string
	}{
		{"conflicting job copies", []string{
			timed(1, 1, "completed", "success", "10:00", "10:03", "10:08"),
			timed(1, 1, "completed", "failure", "10:00", "10:03", "10:08"),
		}, "conflicting_duplicate"},
		{"invalid versus missing time", []string{
			timed(1, 1, "completed", "success", "10:00", "", "10:08"),
			strings.Replace(timed(1, 1, "completed", "success", "10:00", "", "10:08"), `"started_at":null`, `"started_at":"bad"`, 1),
		}, "conflicting_duplicate"},
		{"conflicting run copies", []string{run, strings.Replace(run, "CI", "Other", 1)}, "conflicting_duplicate"},
		{"job id in two attempts", []string{
			timed(1, 1, "completed", "success", "10:00", "10:03", "10:08"),
			timed(1, 2, "completed", "success", "10:00", "10:03", "10:08"),
		}, "job_id_reused,job_id_reused"},
		{"job and run commits differ", []string{run,
			`{"id":1,"run_id":1,"run_attempt":1,"head_sha":"bbbb","status":"queued"}`,
		}, "run_metadata_mismatch"},
		{"unfinished run with conclusion", []string{
			strings.Replace(run, "completed", "in_progress", 1),
		}, "inconsistent_status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := build(t, tt.docs...)
			if got := codes(r); got != tt.want {
				t.Errorf("issues = %q, want %q", got, tt.want)
			}
			reversed := make([]string, 0, len(tt.docs))
			for i := len(tt.docs) - 1; i >= 0; i-- {
				reversed = append(reversed, tt.docs[i])
			}
			if render(t, r) != render(t, build(t, reversed...)) {
				t.Error("output depends on input order")
			}
		})
	}
}

func TestUploadOutcome(t *testing.T) {
	step := func(name, status, conclusion string) string {
		return fmt.Sprintf(`{"name":%q,"status":%q,"conclusion":%q}`, name, status, conclusion)
	}
	tests := []struct {
		name, jobName, conclusion string
		steps                     []string
		want                      string
		counts                    UploadCounts
	}{
		{"skipped upload in successful job", "build", "success",
			[]string{step("Upload build", "completed", "skipped")}, "skipped", UploadCounts{Skipped: 1}},
		{"successful upload in failed job", "build", "failure",
			[]string{step("Run actions/upload-artifact@v4", "completed", "success"), step("Check", "completed", "failure")},
			"success", UploadCounts{Success: 1}},
		{"failed", "build", "failure",
			[]string{step("Upload build", "completed", "failure")}, "failure", UploadCounts{Failure: 1}},
		{"cancelled", "build", "cancelled",
			[]string{step("Upload build", "completed", "cancelled")}, "other", UploadCounts{Other: 1}},
		{"unfinished", "build", "cancelled",
			[]string{step("Upload build", "in_progress", "")}, "other", UploadCounts{Other: 1}},
		{"mixed", "build", "success",
			[]string{step("Upload a", "completed", "success"), step("Upload b", "completed", "skipped")},
			"mixed", UploadCounts{Success: 1, Skipped: 1}},
		{"post step ignored", "build", "success",
			[]string{step("Post Upload build", "completed", "success")}, "not_found", UploadCounts{}},
		{"skipped upload job", "Upload release", "skipped", nil, "skipped", UploadCounts{Skipped: 1}},
		{"job name alone is no success", "Upload release", "success", nil, "not_found", UploadCounts{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := build(t, fmt.Sprintf(`{"id":1,"run_id":1,"run_attempt":1,"name":%q,"status":"completed","conclusion":%q,"steps":[%s]}`,
				tt.jobName, tt.conclusion, strings.Join(tt.steps, ",")))
			if j := r.Jobs[0]; j.UploadOutcome != tt.want || j.UploadSteps != tt.counts || j.Outcome != tt.conclusion {
				t.Errorf("upload=%s %+v outcome=%s, want %s %+v %s",
					j.UploadOutcome, j.UploadSteps, j.Outcome, tt.want, tt.counts, tt.conclusion)
			}
		})
	}
}

func TestInputShapes(t *testing.T) {
	a := timed(1, 1, "completed", "success", "10:00", "10:03", "10:08")
	b := timed(2, 1, "completed", "success", "10:00", "10:03", "10:08")
	for name, doc := range map[string]string{
		"array":                  "[" + a + "," + b + "]",
		"envelope":               `{"jobs":[` + a + "," + b + "]}",
		"concatenated envelopes": `{"jobs":[` + a + `]}{"jobs":[` + b + "]}",
		"array of envelopes":     `[{"jobs":[` + a + `]},{"jobs":[` + b + "]}]",
		"byte order mark":        "\ufeff[" + b + "," + a + "]",
	} {
		if r := build(t, doc); len(r.Jobs) != 2 || r.Jobs[0].JobID != 1 {
			t.Errorf("%s: got jobs %+v", name, r.Jobs)
		}
	}
	if r := build(t, `{"jobs":[]}`); len(r.Jobs) != 0 || r.Totals.QueueMinutes.String() != "" {
		t.Errorf("empty export: got %+v", r)
	}
}

func TestRejectedInput(t *testing.T) {
	for name, doc := range map[string]string{
		"empty":            "",
		"truncated":        `{"jobs":[`,
		"scalar":           "42",
		"null":             "null",
		"unrelated object": `{"hello":"world"}`,
		"null jobs":        `{"jobs":null}`,
		"null job":         `{"jobs":[null]}`,
		"missing id":       `{"run_id":1,"run_attempt":1}`,
		"missing attempt":  `{"id":1,"run_id":1}`,
		"text id":          `{"id":"1","run_id":1,"run_attempt":1}`,
		"run without id":   `{"workflow_runs":[{"run_attempt":1}]}`,
		"utf-16":           "\xff\xfe[\x00]\x00",
	} {
		var in Input
		if err := in.Add([]byte(doc)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestUntrustedNames(t *testing.T) {
	r := build(t, `{"id":1,"run_id":1,"run_attempt":1,"name":"=1+1\u001b[31m","status":"queued"}`)
	var csv, table bytes.Buffer
	if err := r.WriteCSV(&csv); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteTable(&table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(csv.String(), ",'=1+1") {
		t.Errorf("formula not neutralized: %q", csv.String())
	}
	if strings.Contains(table.String(), "\x1b") {
		t.Errorf("terminal escape in table: %q", table.String())
	}
}

func TestMinutesRounding(t *testing.T) {
	for ms, want := range map[int64]string{0: "0.00", 299: "0.00", 300: "0.01", 20000: "0.33", 40000: "0.67", 330000: "5.50"} {
		if got := (Minutes{ms: ms, known: true}).String(); got != want {
			t.Errorf("%d ms = %s, want %s", ms, got, want)
		}
	}
}
