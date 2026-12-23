// Package ledger turns exported GitHub Actions run and job JSON into a
// deterministic report of queue time, run time and upload step conclusions.
// It performs no file or network access.
package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

// Input accumulates the records found in one or more exported documents.
type Input struct {
	jobs []rawJob
	runs []rawRun
}

// stamp is a normalized timestamp: "" when missing, invalidStamp when it was
// present but unusable, otherwise RFC 3339 text in UTC.
type stamp string

const invalidStamp stamp = "invalid"

type rawJob struct {
	ID         int64     `json:"id"`
	RunID      int64     `json:"run_id"`
	RunAttempt int64     `json:"run_attempt"`
	Workflow   string    `json:"workflow_name"`
	HeadBranch string    `json:"head_branch"`
	HeadSHA    string    `json:"head_sha"`
	Name       string    `json:"name"`
	Labels     []string  `json:"labels"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	CreatedAt  stamp     `json:"created_at"`
	StartedAt  stamp     `json:"started_at"`
	FinishedAt stamp     `json:"completed_at"`
	Steps      []rawStep `json:"steps"`

	// The runner that took the job, as opposed to Labels, which it asked for.
	RunnerID    int64  `json:"runner_id"`
	RunnerName  string `json:"runner_name"`
	RunnerGroup string `json:"runner_group_name"`
}

type rawStep struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

type rawRun struct {
	ID         int64  `json:"id"`
	RunAttempt int64  `json:"run_attempt"`
	Name       string `json:"name"`
	Event      string `json:"event"`
	HeadBranch string `json:"head_branch"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	WorkflowID int64  `json:"workflow_id"`
}

// UnmarshalJSON never fails: a bad timestamp makes one value unknown, it does
// not make the rest of the export unreadable.
func (s *stamp) UnmarshalJSON(b []byte) error {
	*s = ""
	if string(b) == "null" {
		return nil
	}
	var text string
	if err := json.Unmarshal(b, &text); err != nil {
		*s = invalidStamp
		return nil
	}
	if text == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		*s = invalidStamp
		return nil
	}
	if t.Year() <= 1 { // "0001-01-01T00:00:00Z" is a zero value, not a time
		return nil
	}
	*s = stamp(t.UTC().Format(time.RFC3339Nano))
	return nil
}

func (s stamp) time() (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, string(s))
	return t, err == nil
}

// label is the reported form: the timestamp, or "unknown".
func (s stamp) label() string {
	if s == "" || s == invalidStamp {
		return Unknown
	}
	return string(s)
}

// Add reads every JSON document in data. A file may hold several concatenated
// documents, which is what paginated exports often look like.
func (in *Input) Add(data []byte) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(data, []byte("\xff\xfe")) || bytes.HasPrefix(data, []byte("\xfe\xff")) {
		return errors.New("file is UTF-16; re-save it as UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	for n := 1; ; n++ {
		var doc json.RawMessage
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			if n == 1 {
				return errors.New("file contains no JSON")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("document %d: invalid JSON: %w", n, err)
		}
		if err := in.addDocument(doc); err != nil {
			return fmt.Errorf("document %d: %w", n, err)
		}
	}
}

func (in *Input) addDocument(doc json.RawMessage) error {
	if doc = bytes.TrimSpace(doc); len(doc) > 0 && doc[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(doc, &items); err != nil {
			return err
		}
		for i, item := range items {
			if err := in.addDocument(item); err != nil {
				return fmt.Errorf("item %d: %w", i+1, err)
			}
		}
		return nil
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(doc, &fields); err != nil || fields == nil {
		return errors.New("expected a JSON object or array")
	}
	if list, ok := fields["workflow_runs"]; ok {
		return addList(list, "workflow_runs", in.addRun)
	}
	if list, ok := fields["jobs"]; ok {
		return addList(list, "jobs", in.addJob)
	}
	if _, ok := fields["run_id"]; ok {
		return in.addJob(doc)
	}
	if _, ok := fields["run_attempt"]; ok {
		return in.addRun(doc)
	}
	return errors.New("not a GitHub REST workflow run or job export")
}

func addList(list json.RawMessage, name string, add func(json.RawMessage) error) error {
	var items []json.RawMessage
	if err := json.Unmarshal(list, &items); err != nil || items == nil {
		return fmt.Errorf("%q is not an array", name)
	}
	for i, item := range items {
		if err := add(item); err != nil {
			return fmt.Errorf("%s[%d]: %w", name, i, err)
		}
	}
	return nil
}

func (in *Input) addJob(doc json.RawMessage) error {
	var j rawJob
	if err := json.Unmarshal(doc, &j); err != nil {
		return err
	}
	if j.ID <= 0 || j.RunID <= 0 || j.RunAttempt <= 0 {
		return errors.New("job needs positive id, run_id and run_attempt")
	}
	slices.Sort(j.Labels)
	in.jobs = append(in.jobs, j)
	return nil
}

func (in *Input) addRun(doc json.RawMessage) error {
	var r rawRun
	if err := json.Unmarshal(doc, &r); err != nil {
		return err
	}
	if r.ID <= 0 || r.RunAttempt <= 0 {
		return errors.New("run needs positive id and run_attempt")
	}
	in.runs = append(in.runs, r)
	return nil
}
