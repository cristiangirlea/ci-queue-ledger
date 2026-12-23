package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func TestGoldenOutput(t *testing.T) {
	jobs := filepath.Join("testdata", "jobs.json")
	duplicate := filepath.Join("testdata", "jobs-duplicate.json")
	runs := filepath.Join("testdata", "runs.json")
	timingJobs := filepath.Join("testdata", "timing-jobs.json")
	timingRuns := filepath.Join("testdata", "timing-runs.json")
	before := filepath.Join("testdata", "before.json")
	after := filepath.Join("testdata", "after.json")
	bottleneckJobs := filepath.Join("testdata", "bottleneck-jobs.json")
	tests := []struct {
		golden string
		args   []string
	}{
		{"demo.txt", []string{jobs, duplicate, runs}},
		{"demo.txt", []string{runs, duplicate, jobs}},
		{"demo.csv", []string{"-format", "csv", jobs, duplicate, runs}},
		{"single.json", []string{"-format", "json", duplicate}},
		{"timing.txt", []string{"timing", timingJobs, timingRuns}},
		{"timing.txt", []string{"timing", timingRuns, timingJobs}},
		{"timing.csv", []string{"timing", "-format", "csv", timingJobs, timingRuns}},
		{"compare.txt", []string{"compare", "-before", before, "-after", after}},
		{"compare.txt", []string{"compare", "-after", after, "-before", before}},
		{"compare.csv", []string{"compare", "-format", "csv", "-before", before, "-after", after}},
		{"bottlenecks.txt", []string{"bottlenecks", bottleneckJobs}},
		{"bottlenecks.csv", []string{"bottlenecks", "-format", "csv", bottleneckJobs}},
		{"bottlenecks-single.json", []string{"bottlenecks", "-format", "json", duplicate}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
			}
			want := readText(t, filepath.Join("testdata", "golden", tt.golden))
			if stdout.String() != want {
				t.Errorf("got:\n%s\nwant:\n%s", stdout.String(), want)
			}
		})
	}
}

func TestReadmeShowsGoldenTable(t *testing.T) {
	readme := readText(t, "README.md")
	for _, name := range []string{"demo.txt", "timing.txt", "compare.txt", "bottlenecks.txt"} {
		if !strings.Contains(readme, readText(t, filepath.Join("testdata", "golden", name))) {
			t.Errorf("README.md does not contain testdata/golden/%s", name)
		}
	}
}

// TestJSONFields guards the documented top-level fields of the versioned JSON.
func TestJSONFields(t *testing.T) {
	jobs := filepath.Join("testdata", "timing-jobs.json")
	tests := []struct {
		report string
		args   []string
		fields []string
	}{
		{"timing", []string{"timing", "-format", "json", jobs},
			[]string{"issues", "jobs", "note", "recoveries", "report", "routes", "schema_version", "summary"}},
		{"comparison", []string{"compare", "-format", "json", "-before", jobs, "-after", jobs},
			[]string{"after", "before", "note", "report", "schema_version", "summary", "workloads"}},
		{"bottlenecks", []string{"bottlenecks", "-format", "json", jobs},
			[]string{"by_observed_runner", "by_requested_label", "by_workflow", "issues", "note", "report", "schema_version", "summary"}},
	}
	for _, tt := range tests {
		t.Run(tt.report, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 0 {
				t.Fatalf("exit code %d, stderr: %s", code, stderr.String())
			}
			var doc map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
				t.Fatal(err)
			}
			var fields []string
			for name := range doc {
				fields = append(fields, name)
			}
			slices.Sort(fields)
			if !slices.Equal(fields, tt.fields) {
				t.Errorf("fields = %v, want %v", fields, tt.fields)
			}
			if doc["report"] != tt.report || doc["schema_version"] != 1.0 {
				t.Errorf("report = %v version %v, want %s version 1", doc["report"], doc["schema_version"], tt.report)
			}
		})
	}
}

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || stdout.String() != "ci-queue-ledger "+version+"\n" {
		t.Errorf("exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(readText(t, "CHANGELOG.md"), "\n## "+version+" ") {
		t.Errorf("CHANGELOG.md has no section for %s", version)
	}
}

func TestExitCodes(t *testing.T) {
	jobs := filepath.Join("testdata", "jobs.json")
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"no files", nil, 2},
		{"unknown flag", []string{"-nope"}, 2},
		{"unknown format", []string{"-format", "xml", jobs}, 2},
		{"empty upload match", []string{"-upload-match", "", jobs}, 2},
		{"missing file", []string{filepath.Join(t.TempDir(), "absent.json")}, 1},
		{"one bad file", []string{jobs, bad}, 1},
		{"help", []string{"-h"}, 0},
		{"timing without files", []string{"timing"}, 2},
		{"timing rejects upload match", []string{"timing", "-upload-match", "x", jobs}, 2},
		{"timing unknown format", []string{"timing", "-format", "xml", jobs}, 2},
		{"timing bad file", []string{"timing", jobs, bad}, 1},
		{"timing help", []string{"timing", "-h"}, 0},
		{"compare without files", []string{"compare"}, 2},
		{"compare without after", []string{"compare", "-before", jobs}, 2},
		{"compare unnamed file", []string{"compare", "-before", jobs, "-after", jobs, jobs}, 2},
		{"compare empty file name", []string{"compare", "-before", "", "-after", jobs}, 2},
		{"compare unknown format", []string{"compare", "-format", "xml", "-before", jobs, "-after", jobs}, 2},
		{"compare bad after file", []string{"compare", "-before", jobs, "-after", bad}, 1},
		{"compare help", []string{"compare", "-h"}, 0},
		{"bottlenecks without files", []string{"bottlenecks"}, 2},
		{"bottlenecks unknown format", []string{"bottlenecks", "-format", "xml", jobs}, 2},
		{"bottlenecks bad file", []string{"bottlenecks", jobs, bad}, 1},
		{"bottlenecks help", []string{"bottlenecks", "-h"}, 0},
		{"version with argument", []string{"version", "x"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(tt.args, &stdout, &stderr); got != tt.want {
				t.Errorf("exit code %d, want %d", got, tt.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("unexpected stdout: %s", stdout.String())
			}
			if stderr.Len() == 0 {
				t.Error("expected a message on stderr")
			}
		})
	}
}
