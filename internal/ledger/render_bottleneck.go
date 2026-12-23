package ledger

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

// WriteJSON writes the whole report as indented JSON.
func (r BottleneckReport) WriteJSON(w io.Writer) error { return writeJSON(w, r) }

// WriteCSV writes one row per group, in report order.
func (r BottleneckReport) WriteCSV(w io.Writer) error {
	rows := [][]string{{
		"dimension", "known", "name", "runner_id", "runner_group", "jobs",
		"eligible", "measured", "unknown", "rejected", "not_applicable",
		"total_seconds", "median_seconds", "longest_seconds",
	}}
	for _, d := range []struct {
		name string
		Breakdown
	}{{"workflow", r.ByWorkflow}, {"requested_label", r.ByLabel}, {"observed_runner", r.ByRunner}} {
		for _, g := range d.Groups {
			var runnerID, runnerGroup string
			if g.Runner != nil {
				runnerID, runnerGroup = optionalText(g.Runner.ID), csvText(g.Runner.Group)
			}
			s := g.CreatedToStarted
			rows = append(rows, []string{
				d.name, strconv.FormatBool(g.Known), csvText(g.Name), runnerID, runnerGroup, strconv.Itoa(g.Jobs),
				strconv.Itoa(s.Eligible), strconv.Itoa(s.Measured), strconv.Itoa(s.Unknown),
				strconv.Itoa(s.Rejected), strconv.Itoa(s.NotApplicable),
				s.TotalSeconds.String(), s.MedianSeconds.String(), g.Longest.String(),
			})
		}
	}
	return csv.NewWriter(w).WriteAll(rows)
}

// WriteTable writes a compact report for reading in a terminal.
func (r BottleneckReport) WriteTable(w io.Writer) error {
	var b bytes.Buffer

	writeBreakdown(&b, "WORKFLOWS", "WORKFLOW", r.ByWorkflow)
	b.WriteString("\n")
	writeBreakdown(&b, "REQUESTED LABELS", "LABEL", r.ByLabel)
	b.WriteString("\n")
	writeBreakdown(&b, "OBSERVED RUNNERS", "RUNNER\tRUNNER_ID\tGROUP", r.ByRunner)

	s := r.Summary
	b.WriteString("\nCOVERAGE\n")
	fmt.Fprintf(&b, "jobs: %d, run attempts: %d, duplicates ignored: %d\n", s.Jobs, s.RunAttempts, s.DuplicatesIgnored)
	writeStat(&b, "created to start seconds", s.CreatedToStarted)
	fmt.Fprintf(&b, "longest created to start seconds: %s\n", secondsOr(s.Longest, Unknown))

	writeIssues(&b, "ISSUES", r.Issues)
	b.WriteString("\n" + BottleneckNote + "\n")

	_, err := w.Write(b.Bytes())
	return err
}

func writeBreakdown(b *bytes.Buffer, title, heading string, d Breakdown) {
	fmt.Fprintf(b, "%s (jobs: %d known, %d unknown, %d not applicable)\n",
		title, d.KnownJobs, d.UnknownJobs, d.NotApplicableJobs)
	tw := tabwriter.NewWriter(b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, heading+"\tJOBS\tMEASURED\tTOTAL_S\tMEDIAN_S\tLONGEST_S\tUNKNOWN\tREJECTED\tSKIPPED")
	for _, g := range d.Groups {
		name := printable(g.Name)
		if g.Runner != nil {
			runnerID := Unknown
			if g.Runner.ID != nil {
				runnerID = id(*g.Runner.ID)
			}
			name += "\t" + runnerID + "\t" + printable(g.Runner.Group)
		}
		s := g.CreatedToStarted
		missing := Unknown
		if s.Eligible == 0 {
			missing = "none"
		}
		fmt.Fprintf(tw, "%s\t%d\t%d/%d\t%s\t%s\t%s\t%d\t%d\t%d\n",
			name, g.Jobs, s.Measured, s.Eligible,
			secondsOr(s.TotalSeconds, missing), secondsOr(s.MedianSeconds, missing), secondsOr(g.Longest, missing),
			s.Unknown, s.Rejected, s.NotApplicable)
	}
	tw.Flush()
}
