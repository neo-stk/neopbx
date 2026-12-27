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
	own    bool     // the job sets permissions itself
}

// readWorkflow reads the triggers and jobs of a workflow file. It knows
// only the layout the repository's workflows use: two spaces per level, the
// triggers under a top-level on: or beside it, the jobs under jobs:. A job
// without permissions of its own has the workflow's.
func readWorkflow(text string) (triggers []string, jobs []workflowJob) {
	section := ""
	var top []string // the workflow's own permissions with the value write
	inPerms := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			key, value := workflowKey(trimmed)
			section = key
			if key == "on" && value != "" {
				triggers = append(triggers, strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune("[]{}:, '\"", r) })...)
			}
			if key == "permissions" {
				top = append(top, inlineWrites(value)...)
			}
			continue
		}
		key, value := workflowKey(strings.TrimPrefix(trimmed, "- "))
		switch {
		case section == "on" && indent == 2:
			triggers = append(triggers, key)
		case section == "permissions" && value == "write":
			top = append(top, key)
		case section == "jobs" && indent == 2:
			jobs = append(jobs, workflowJob{name: key})
			inPerms = false
		case section == "jobs" && indent == 4 && len(jobs) > 0:
			inPerms = key == "permissions"
			if key == "if" {
				jobs[len(jobs)-1].cond = value
			}
			if inPerms {
				jobs[len(jobs)-1].own = true
				jobs[len(jobs)-1].writes = inlineWrites(value)
			}
		case section == "jobs" && indent == 6 && inPerms && value == "write":
			jobs[len(jobs)-1].writes = append(jobs[len(jobs)-1].writes, key)
		}
	}
	for i := range jobs {
		if !jobs[i].own {
			jobs[i].writes = top
		}
	}
	return triggers, jobs
}

// workflowKey splits a line into its key and value, without the key's
// quotes and the comment behind them.
func workflowKey(line string) (key, value string) {
	line, _, _ = strings.Cut(line, " #")
	key, value, _ = strings.Cut(line, ":")
	return strings.Trim(strings.TrimSpace(key), `"'`), strings.TrimSpace(value)
}

// inlineWrites reads permissions written on one line: write-all, or a map
// in braces.
func inlineWrites(value string) (writes []string) {
	if value == "write-all" {
		return []string{"all"}
	}
	for _, p := range strings.Split(strings.Trim(value, "{} "), ",") {
		if k, v := workflowKey(p); v == "write" {
			writes = append(writes, k)
		}
	}
	return writes
}

// writesByDesign are the workflows that write on pull requests and run no
// code of them. cla.yml checks nothing out: its one step is a pinned action
// that reads the commit authors and answers in the pull request.
var writesByDesign = map[string]bool{"cla.yml": true}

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
		if writesByDesign[filepath.Base(f)] {
			if strings.Contains(string(data), "actions/checkout") || strings.Contains(string(data), "run:") {
				t.Errorf("%s runs more than its pinned action", filepath.Base(f))
			}
			continue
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
	// A job without permissions of its own has the workflow's
	own := "    permissions:\n      contents: write\n      packages: write\n      issues: write\n"
	inherits := strings.Replace(strings.Replace(bad, own, "", 1), "  contents: read\n", "  contents: write\n", 1)
	if got := workflowWritesOnPullRequests(inherits); len(got) != 1 {
		t.Errorf("found %q, want the workflow's contents", got)
	}
	if got := workflowWritesOnPullRequests(strings.Replace(inherits, "    runs-on:", "    permissions:\n      contents: read\n    runs-on:", 1)); len(got) != 0 {
		t.Errorf("found %q in a job with reading permissions of its own", got)
	}
	// The short forms say the same
	on := "on:\n  pull_request:\n  push:\n    branches: [main]\n"
	for _, short := range []string{"on: pull_request\n", "on: [push, pull_request]\n", "on:\n  - push\n  - pull_request\n", "'on': {pull_request: {}}\n"} {
		if got := workflowWritesOnPullRequests(strings.Replace(inherits, on, short, 1)); len(got) != 1 {
			t.Errorf("found %q with %q", got, short)
		}
	}
	for _, short := range []string{"permissions: write-all\n", "permissions: {contents: write}\n", "permissions: # all\n  contents: write # push\n"} {
		if got := workflowWritesOnPullRequests(strings.Replace(inherits, "permissions:\n  contents: write\n", short, 1)); len(got) != 1 {
			t.Errorf("found %q with %q", got, short)
		}
	}
}
