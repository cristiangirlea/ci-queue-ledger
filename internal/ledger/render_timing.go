package ledger

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// WriteJSON writes the whole report as indented JSON.
func (r TimingReport) WriteJSON(w io.Writer) error { return writeJSON(w, r) }

// WriteCSV writes one row per job.
func (r TimingReport) WriteCSV(w io.Writer) error {
	rows := [][]string{{
		"run_id", "run_attempt", "job_id", "workflow_id", "workflow", "event", "job", "status", "outcome",
		"requested_labels", "runner_id", "runner_name", "runner_group",
		"created_at", "started_at", "completed_at",
		"created_to_started_seconds", "created_to_started_state", "runtime_seconds", "runtime_state",
	}}
	for _, j := range r.Jobs {
		rows = append(rows, []string{
			id(j.RunID), id(j.RunAttempt), id(j.JobID), optionalText(j.WorkflowID),
			csvText(j.Workflow), csvText(j.Event), csvText(j.Name), csvText(j.Status), csvText(j.Outcome),
			csvText(strings.Join(j.RequestedLabels, "|")),
			optionalText(j.ObservedRunner.ID), csvText(j.ObservedRunner.Name), csvText(j.ObservedRunner.Group),
			j.CreatedAt, j.StartedAt, j.CompletedAt,
			j.CreatedToStarted.String(), j.CreatedToStartedState, j.Runtime.String(), j.RuntimeState,
		})
	}
	return csv.NewWriter(w).WriteAll(rows)
}

// WriteTable writes a compact report for reading in a terminal.
func (r TimingReport) WriteTable(w io.Writer) error {
	var b bytes.Buffer

	b.WriteString("JOBS\n")
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tATT\tJOB_ID\tNAME\tOUTCOME\tCREATED_TO_START_S\tRUNTIME_S\tREQUESTED\tOBSERVED")
	for _, j := range r.Jobs {
		observed := printable(j.ObservedRunner.Name)
		if j.Outcome == "skipped" {
			observed = NotApplicable
		}
		fmt.Fprintf(tw, "%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			j.RunID, j.RunAttempt, j.JobID, printable(j.Name), printable(j.Outcome),
			secondsOr(j.CreatedToStarted, j.CreatedToStartedState), secondsOr(j.Runtime, j.RuntimeState),
			labelText(j.RequestedLabels), observed)
	}
	tw.Flush()

	b.WriteString("\nREQUESTED ROUTES\n")
	tw = tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "REQUESTED\tJOBS\tCREATED_TO_START_S\tRUNTIME_S\tRUNNER_KNOWN\tOBSERVED_GROUPS")
	for _, route := range r.Routes {
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\n",
			labelText(route.RequestedLabels), route.Jobs, medianText(route.CreatedToStarted), medianText(route.Runtime),
			runnerCoverage(route.Sample), groupText(route.RunnerGroups))
	}
	tw.Flush()

	fmt.Fprintf(&b, "\nSAME-RUN RECOVERIES (%d)\n", len(r.Recoveries))
	for _, rec := range r.Recoveries {
		fmt.Fprintf(&b, "run %d %s: attempt %d job %d failed, attempt %d job %d passed\n", rec.RunID, printable(rec.Name),
			rec.FailedAttempt, rec.FailedJobID, rec.RecoveredAttempt, rec.RecoveredJobID)
	}

	s := r.Summary
	b.WriteString("\nCOVERAGE\n")
	fmt.Fprintf(&b, "jobs: %d, run attempts: %d, duplicates ignored: %d\n", s.Jobs, s.RunAttempts, s.DuplicatesIgnored)
	writeStat(&b, "created to start seconds", s.CreatedToStarted)
	writeStat(&b, "runtime seconds", s.Runtime)
	fmt.Fprintf(&b, "observed runner: %s known\n", runnerCoverage(s.Sample))
	fmt.Fprintf(&b, "failed logical jobs: %d (%d recovered, %d not recovered, %d undetermined)\n",
		s.Recovery.Failed, s.Recovery.Recovered, s.Recovery.NotRecovered, s.Recovery.Undetermined)

	writeIssues(&b, "ISSUES", r.Issues)
	b.WriteString("\n" + TimingNote + "\n")

	_, err := w.Write(b.Bytes())
	return err
}

// WriteJSON writes the whole comparison as indented JSON.
func (c Comparison) WriteJSON(w io.Writer) error { return writeJSON(w, c) }

// WriteCSV writes one row per workload.
func (c Comparison) WriteCSV(w io.Writer) error {
	rows := [][]string{{
		"workflow", "job", "status", "route_change", "before_requested_routes", "after_requested_routes",
		"before_jobs", "after_jobs",
		"before_created_to_started_measured", "after_created_to_started_measured",
		"before_created_to_started_median_seconds", "after_created_to_started_median_seconds",
		"created_to_started_delta_seconds", "created_to_started_change",
		"before_runtime_measured", "after_runtime_measured",
		"before_runtime_median_seconds", "after_runtime_median_seconds",
		"runtime_delta_seconds", "runtime_change",
	}}
	for _, l := range c.Workloads {
		row := []string{
			csvText(l.Workflow), csvText(l.Name), l.Status, l.RouteChange,
			csvText(routesText(l.Before.RequestedRoutes)), csvText(routesText(l.After.RequestedRoutes)),
			strconv.Itoa(l.Before.Jobs), strconv.Itoa(l.After.Jobs),
		}
		row = append(row, deltaCells(l.Before.CreatedToStarted, l.After.CreatedToStarted, l.CreatedToStarted)...)
		row = append(row, deltaCells(l.Before.Runtime, l.After.Runtime, l.Runtime)...)
		rows = append(rows, row)
	}
	return csv.NewWriter(w).WriteAll(rows)
}

func deltaCells(before, after Stat, d Delta) []string {
	return []string{
		strconv.Itoa(before.Measured), strconv.Itoa(after.Measured),
		before.MedianSeconds.String(), after.MedianSeconds.String(),
		d.MedianSeconds.String(), d.Change,
	}
}

// WriteTable writes a compact comparison for reading in a terminal.
func (c Comparison) WriteTable(w io.Writer) error {
	var b bytes.Buffer

	b.WriteString("EXPORTS\n")
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SIDE\tJOBS\tNORMAL\tRETRY\tNOT_SUCCESS\tNO_IDENTITY\tSTART_MEASURED\tRUNTIME_MEASURED\tRUNNER_KNOWN\tFAILED\tRECOVERED")
	for _, side := range []struct {
		name string
		Side
	}{{"before", c.Before}, {"after", c.After}} {
		all := side.AllJobs
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d/%d\t%d/%d\t%s\t%d\t%d\n",
			side.name, all.Jobs, side.NormalJobs, side.ExcludedRetries, side.ExcludedOutcome, side.ExcludedIdentity,
			all.CreatedToStarted.Measured, all.CreatedToStarted.Eligible, all.Runtime.Measured, all.Runtime.Eligible,
			runnerCoverage(all.Sample), all.Recovery.Failed, all.Recovery.Recovered)
	}
	tw.Flush()

	b.WriteString("\nNORMAL WORKLOADS\n")
	tw = tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKFLOW\tJOB\tSTATUS\tROUTE\tCREATED_TO_START_S\tRUNTIME_S")
	for _, l := range c.Workloads {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			printable(l.Workflow), printable(l.Name), l.Status, l.RouteChange,
			deltaText(l.Before.CreatedToStarted, l.After.CreatedToStarted, l.CreatedToStarted),
			deltaText(l.Before.Runtime, l.After.Runtime, l.Runtime))
	}
	tw.Flush()

	s := c.Summary
	b.WriteString("\nSUMMARY\n")
	fmt.Fprintf(&b, "workloads: %d compared, %d before only, %d after only\n", s.Compared, s.BeforeOnly, s.AfterOnly)
	writeDirections(&b, "created to start", s.CreatedToStarted)
	writeDirections(&b, "runtime", s.Runtime)
	fmt.Fprintf(&b, "jobs present in both exports: %d\n", s.SharedJobs)

	writeIssues(&b, "ISSUES BEFORE", c.Before.Issues)
	writeIssues(&b, "ISSUES AFTER", c.After.Issues)
	b.WriteString("\n" + CompareNote + "\n")

	_, err := w.Write(b.Bytes())
	return err
}

func writeStat(b *bytes.Buffer, name string, s Stat) {
	fmt.Fprintf(b, "%s: %d/%d measured (%d unknown, %d rejected, %d not applicable), total %s, median %s\n",
		name, s.Measured, s.Eligible, s.Unknown, s.Rejected, s.NotApplicable,
		secondsOr(s.TotalSeconds, Unknown), secondsOr(s.MedianSeconds, Unknown))
}

func writeDirections(b *bytes.Buffer, name string, d Directions) {
	fmt.Fprintf(b, "%s: %d faster, %d slower, %d same, %d unknown\n", name, d.Faster, d.Slower, d.Same, d.Unknown)
}

// medianText shows a median with its denominator, as in "4.5 [2/3]".
func medianText(s Stat) string {
	if s.Eligible == 0 {
		return "none"
	}
	return fmt.Sprintf("%s [%d/%d]", secondsOr(s.MedianSeconds, Unknown), s.Measured, s.Eligible)
}

func deltaText(before, after Stat, d Delta) string {
	text := medianText(before) + " -> " + medianText(after)
	if !d.MedianSeconds.known {
		return text
	}
	sign := ""
	if d.MedianSeconds.ms > 0 {
		sign = "+"
	}
	return text + " (" + sign + d.MedianSeconds.String() + ")"
}

func runnerCoverage(s Sample) string {
	return fmt.Sprintf("%d/%d", s.RunnerObserved, s.RunnerObserved+s.RunnerUnknown)
}

func groupText(groups map[string]int) string {
	if len(groups) == 0 {
		return Unknown
	}
	parts := make([]string, 0, len(groups))
	for _, name := range sortedNames(groups) {
		parts = append(parts, fmt.Sprintf("%s=%d", printable(name), groups[name]))
	}
	return strings.Join(parts, ", ")
}

func labelText(labels []string) string {
	if len(labels) == 0 {
		return Unknown
	}
	return printable(strings.Join(labels, "|"))
}

func routesText(routes [][]string) string {
	parts := make([]string, 0, len(routes))
	for _, labels := range routes {
		parts = append(parts, strings.Join(labels, "|"))
	}
	return strings.Join(parts, ";")
}

func secondsOr(s Seconds, state string) string {
	if s.known {
		return s.String()
	}
	return state
}

func optionalText(n *int64) string {
	if n == nil {
		return ""
	}
	return id(*n)
}
