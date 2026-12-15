package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// workflowJob is what the test reads of one job of a workflow file.
type workflowJob struct {
	name   string
	writes []string // permissions with the value write
	cond   string   // the job's if
}

// readWorkflow reads the triggers and jobs of a workflow file. It knows
// only the layout the repository's workflows use: two spaces per level, the
// triggers under a top-level on:, the jobs under jobs:.
func readWorkflow(text string) (triggers []string, jobs []workflowJob) {
	section := ""
	inPerms := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			section = strings.TrimSuffix(trimmed, ":")
			continue
		}
		key, value, _ := strings.Cut(trimmed, ":")
		value = strings.TrimSpace(value)
		switch {
		case section == "on" && indent == 2:
			triggers = append(triggers, key)
		case section == "jobs" && indent == 2:
			jobs = append(jobs, workflowJob{name: key})
			inPerms = false
		case section == "jobs" && indent == 4 && len(jobs) > 0:
			inPerms = key == "permissions"
			if key == "if" {
				jobs[len(jobs)-1].cond = value
			}
			if inPerms && value == "write-all" {
				jobs[len(jobs)-1].writes = append(jobs[len(jobs)-1].writes, "all")
			}
		case section == "jobs" && indent == 6 && inPerms && value == "write":
			jobs[len(jobs)-1].writes = append(jobs[len(jobs)-1].writes, key)
		}
	}
	return triggers, jobs
}

var onMainOnly = regexp.MustCompile(`github\.ref == 'refs/heads/main'`)

// A workflow that pull requests start runs the pull request's own code. A
// job of it that may write to the repository or the registry runs on main
// only, so a pull request never holds a token that can write (#261).
func TestPullRequestsGetNoTokenThatWrites(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repoRoot(t), ".github", "workflows", "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if problems := workflowWritesOnPullRequests(string(data)); len(problems) > 0 {
			t.Errorf("%s: %s", filepath.Base(f), strings.Join(problems, "; "))
		}
	}
}

func workflowWritesOnPullRequests(text string) []string {
	triggers, jobs := readWorkflow(text)
	pr := false
	for _, tr := range triggers {
		if tr == "pull_request" || tr == "pull_request_target" {
			pr = true
		}
	}
	if !pr {
		return nil
	}
	var problems []string
	for _, j := range jobs {
		for _, w := range j.writes {
			if !onMainOnly.MatchString(j.cond) {
				problems = append(problems, "job "+j.name+" gets "+w+": write on pull requests")
			}
		}
	}
	return problems
}

// The reader finds a job that writes without the main-only condition, and
// accepts it with the condition.
func TestWorkflowWritesOnPullRequestsIsFound(t *testing.T) {
	bad := `name: x
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: write
      packages: write
      issues: write
    steps:
      - run: echo
`
	if got := workflowWritesOnPullRequests(bad); len(got) != 3 {
		t.Errorf("found %q, want contents, packages and issues of build", got)
	}
	good := strings.Replace(bad, "    runs-on:", "    if: github.ref == 'refs/heads/main'\n    runs-on:", 1)
	if got := workflowWritesOnPullRequests(good); len(got) != 0 {
		t.Errorf("found %q in a job that runs on main only", got)
	}
	noPR := strings.Replace(bad, "  pull_request:\n", "", 1)
	if got := workflowWritesOnPullRequests(noPR); len(got) != 0 {
		t.Errorf("found %q in a workflow pull requests do not start", got)
	}
}
