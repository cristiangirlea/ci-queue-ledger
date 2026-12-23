package ledger

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"
)

// WriteJSON writes the whole report as indented JSON.
func (r Report) WriteJSON(w io.Writer) error { return writeJSON(w, r) }

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// WriteCSV writes one row per job.
func (r Report) WriteCSV(w io.Writer) error {
	rows := [][]string{{
		"run_id", "run_attempt", "job_id", "workflow", "job", "labels", "status", "outcome",
		"queued_at", "started_at", "finished_at",
		"queue_minutes", "queue_state", "run_minutes", "run_state",
		"upload_outcome", "uploads_success", "uploads_skipped", "uploads_failure", "uploads_other",
	}}
	for _, j := range r.Jobs {
		rows = append(rows, []string{
			id(j.RunID), id(j.RunAttempt), id(j.JobID),
			csvText(j.Workflow), csvText(j.Name), csvText(strings.Join(j.Labels, "|")),
			csvText(j.Status), csvText(j.Outcome),
			j.QueuedAt, j.StartedAt, j.FinishedAt,
			j.QueueMinutes.String(), j.QueueState, j.RunMinutes.String(), j.RunState,
			j.UploadOutcome, strconv.Itoa(j.UploadSteps.Success), strconv.Itoa(j.UploadSteps.Skipped),
			strconv.Itoa(j.UploadSteps.Failure), strconv.Itoa(j.UploadSteps.Other),
		})
	}
	return csv.NewWriter(w).WriteAll(rows)
}

// WriteTable writes a compact report for reading in a terminal.
func (r Report) WriteTable(w io.Writer) error {
	var b bytes.Buffer

	b.WriteString("JOBS\n")
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tATT\tJOB_ID\tNAME\tOUTCOME\tQUEUE\tRUN\tUPLOAD")
	for _, j := range r.Jobs {
		fmt.Fprintf(tw, "%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\n",
			j.RunID, j.RunAttempt, j.JobID, printable(j.Name), printable(j.Outcome),
			orState(j.QueueMinutes, j.QueueState), orState(j.RunMinutes, j.RunState), j.UploadOutcome)
	}
	tw.Flush()

	b.WriteString("\nATTEMPTS\n")
	tw = tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tATT\tWORKFLOW\tSTATUS\tOUTCOME\tJOBS\tQUEUE\tRUN\tUNMEASURED_Q/R")
	for _, a := range r.Attempts {
		fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\t%d\t%s\t%s\t%d/%d\n",
			a.RunID, a.RunAttempt, printable(a.Workflow), printable(a.Status), printable(a.Outcome), a.Jobs,
			orState(a.QueueMinutes, Unknown), orState(a.RunMinutes, Unknown), a.QueueUnmeasured, a.RunUnmeasured)
	}
	tw.Flush()

	t := r.Totals
	b.WriteString("\nTOTALS\n")
	fmt.Fprintf(&b, "jobs: %d, run attempts: %d, duplicates ignored: %d\n", t.Jobs, t.Attempts, t.DuplicatesIgnored)
	fmt.Fprintf(&b, "queue minutes: %s (%d unmeasured)\n", orState(t.QueueMinutes, Unknown), t.QueueUnmeasured)
	fmt.Fprintf(&b, "run minutes: %s (%d unmeasured)\n", orState(t.RunMinutes, Unknown), t.RunUnmeasured)
	outcomes := make([]string, 0, len(t.JobOutcomes))
	for name, n := range t.JobOutcomes {
		outcomes = append(outcomes, fmt.Sprintf(" %s=%d", printable(name), n))
	}
	slices.Sort(outcomes)
	fmt.Fprintf(&b, "job outcomes:%s\n", strings.Join(outcomes, ""))
	fmt.Fprintf(&b, "upload steps: success=%d skipped=%d failure=%d other=%d\n",
		t.UploadSteps.Success, t.UploadSteps.Skipped, t.UploadSteps.Failure, t.UploadSteps.Other)

	writeIssues(&b, "ISSUES", r.Issues)
	b.WriteString("\n" + WallClockNote + "\n")

	_, err := w.Write(b.Bytes())
	return err
}

func writeIssues(b *bytes.Buffer, title string, issues []Issue) {
	fmt.Fprintf(b, "\n%s (%d)\n", title, len(issues))
	for _, i := range issues {
		fmt.Fprintf(b, "run %d attempt %d", i.RunID, i.RunAttempt)
		if i.JobID != 0 {
			fmt.Fprintf(b, " job %d", i.JobID)
		}
		fmt.Fprintf(b, ": %s: %s\n", i.Code, i.Detail)
	}
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

func orState(m Minutes, state string) string {
	if m.known {
		return m.String()
	}
	return state
}

// csvText stops a spreadsheet from running exported text as a formula.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// printable keeps tabs, newlines and terminal escapes in exported names from
// disturbing the table.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}
