package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/providers"
)

// providerDocs is "provider-docs": the table of the products in the
// catalogue in docs/provider-templates.md, generated from the templates.
// --write puts it in, --check fails when the page holds another one.
// The providers package's tests check the same, so CI fails on a stale
// page; --write is how to fix it.
func providerDocs(root string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "--write" && args[0] != "--check") {
		fmt.Fprintln(stderr, "usage: repotool provider-docs --check | --write")
		return 2
	}
	path := filepath.Join(root, filepath.FromSlash(providers.DocsPath))
	page, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	generated, err := providers.CatalogueMarkdown()
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	want, err := providers.ReplaceCatalogue(string(page), generated)
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	if want == string(page) {
		fmt.Fprintln(stdout, providers.DocsPath, "lists every template.")
		return 0
	}
	if args[0] == "--check" {
		fmt.Fprintf(stderr, "%s does not list the templates as they are: run go run ./cmd/repotool provider-docs --write\n", providers.DocsPath)
		return 1
	}
	if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	fmt.Fprintln(stdout, "Wrote", providers.DocsPath)
	return 0
}

// providerSources is "provider-sources": it fetches every source a
// template cites and fails when one is gone: 404 or 410, also at the end
// of redirects, or a permanent redirect that ends on a site's home page. A
// page that moved for good and answers at its new address is listed and
// does not fail the run (providers publish stable short links that
// redirect to their document store). A page that refuses the check (401,
// 403, 429) or does not answer is listed too: it says nothing about the
// page. --summary FILE appends the
// report as Markdown (the job summary of the scheduled workflow
// provider-sources.yml). It is not part of a pull request's CI: it asks
// the providers' web servers.
func providerSources(root string, args []string, stdout, stderr io.Writer) int {
	summary := ""
	switch {
	case len(args) == 0:
	case len(args) == 2 && args[0] == "--summary":
		summary = args[1]
	default:
		fmt.Fprintln(stderr, "usage: repotool provider-sources [--summary FILE]")
		return 2
	}
	urls, err := providers.SourceURLs()
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	results := checkSources(context.Background(), sourceClient(), urls, 8)
	report, failed := sourceReport(results)
	fmt.Fprint(stdout, report)
	if summary != "" {
		f, err := os.OpenFile(summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, err = io.WriteString(f, report)
			err = errors.Join(err, f.Close())
		}
		if err != nil {
			fmt.Fprintln(stderr, "Error:", err)
			return 1
		}
	}
	if failed {
		return 1
	}
	return 0
}

// sourceState is what the check found at a source.
type sourceState string

const (
	sourceOK        sourceState = "ok"
	sourceGone      sourceState = "gone"
	sourceMoved     sourceState = "moved"
	sourceUnchecked sourceState = "not checked"
)

type sourceResult struct {
	URL    string
	State  sourceState
	Status int
	// Location is where a moved page went.
	Location string
	Err      string
}

// sourceClient follows no redirect itself: the check looks at each one.
func sourceClient() *http.Client {
	return &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func checkSources(ctx context.Context, client *http.Client, urls []string, parallel int) []sourceResult {
	results := make([]sourceResult, len(urls))
	work := make(chan int)
	var wg sync.WaitGroup
	for range max(parallel, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				results[i] = checkSource(ctx, client, urls[i])
			}
		}()
	}
	for i := range urls {
		work <- i
	}
	close(work)
	wg.Wait()
	return results
}

// checkSource follows up to five redirects. A temporary redirect (302,
// 303, 307) counts as the page; a permanent one (301, 308) to another
// address is a move, except one that only adds or drops a trailing slash,
// a "www." or changes http to https. A move that ends on a site's home page
// means the page is gone.
func checkSource(ctx context.Context, client *http.Client, raw string) sourceResult {
	r := sourceResult{URL: raw}
	current := raw
	for range 5 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			r.State, r.Err = sourceUnchecked, err.Error()
			return r
		}
		req.Header.Set("User-Agent", "NeoPBX provider source check")
		req.Header.Set("Accept", "text/html,application/pdf,*/*")
		resp, err := client.Do(req)
		if err != nil {
			r.State, r.Err = sourceUnchecked, err.Error()
			return r
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		r.Status = resp.StatusCode
		switch {
		case resp.StatusCode == http.StatusAccepted:
			// A bot check (Telekom's answers 202 with a script) says
			// nothing about the page
			r.State, r.Err = sourceUnchecked, "a bot check answered"
			return r
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			r.State = sourceOK
			if r.Location != "" {
				r.State = sourceMoved
				if strings.Trim(req.URL.Path, "/") == "" {
					r.State, r.Err = sourceGone, "moved to the home page "+req.URL.String()
					r.Location = ""
				}
			}
			return r
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
			r.State = sourceGone
			return r
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			next, err := req.URL.Parse(resp.Header.Get("Location"))
			if err != nil || resp.Header.Get("Location") == "" {
				r.State, r.Err = sourceUnchecked, "redirect without a location"
				return r
			}
			permanent := resp.StatusCode == http.StatusMovedPermanently || resp.StatusCode == http.StatusPermanentRedirect
			if permanent && !sameAddress(req.URL, next) && r.Location == "" {
				r.Location = next.String()
			}
			current = next.String()
		default:
			r.State = sourceUnchecked
			return r
		}
	}
	r.State, r.Err = sourceUnchecked, "too many redirects"
	return r
}

// sameAddress is true when b is a with https for http, a trailing slash
// added or dropped, or a "www." added or dropped.
func sameAddress(a, b *url.URL) bool {
	norm := func(u *url.URL) string {
		host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
		return host + strings.TrimSuffix(u.EscapedPath(), "/") + "?" + u.RawQuery
	}
	return norm(a) == norm(b)
}

func sourceReport(results []sourceResult) (string, bool) {
	var b strings.Builder
	counts := map[sourceState]int{}
	for _, r := range results {
		counts[r.State]++
	}
	fmt.Fprintf(&b, "## Provider template sources\n\n%d sources: %d reachable, %d gone, %d moved, %d not checked.\n",
		len(results), counts[sourceOK], counts[sourceGone], counts[sourceMoved], counts[sourceUnchecked])
	failed := counts[sourceGone] > 0
	if len(results) == counts[sourceOK] {
		return b.String(), false
	}
	b.WriteString("\n| Source | Found | Detail |\n|---|---|---|\n")
	for _, state := range []sourceState{sourceGone, sourceMoved, sourceUnchecked} {
		for _, r := range results {
			if r.State != state {
				continue
			}
			detail := r.Err
			switch {
			case r.Location != "":
				detail = "now at " + r.Location
			case detail == "" && r.Status != 0:
				detail = fmt.Sprintf("HTTP %d", r.Status)
			}
			fmt.Fprintf(&b, "| %s | %s | %s |\n", r.URL, r.State, strings.ReplaceAll(detail, "|", "\\|"))
		}
	}
	return b.String(), failed
}
