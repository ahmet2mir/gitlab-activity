package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type FetchOptions struct {
	Since, Until time.Time
	Groups       []string // namespaces whose projects are all scanned
	Authors      []string // extra commit author names or emails
	Commits      bool
	Rescan       bool // scan commits again in projects already scanned for this range
	BatchSize    int
}

// Fetch downloads the authenticated user's activity into the store.
func Fetch(ctx context.Context, c *Client, st Store, opt FetchOptions) error {
	var user Item
	if _, err := c.get(ctx, "/user", nil, &user); err != nil {
		return fmt.Errorf("authenticate: %w", err)
	}
	if err := st.Write("user.json", user); err != nil {
		return err
	}
	uid := str(user, "id")
	log.Printf("user @%s (%s), id %s, from %s to %s", str(user, "username"), str(user, "name"), uid,
		opt.Since.Format(time.DateOnly), opt.Until.Format(time.DateOnly))

	// Day-granular "after"/"before" are exclusive.
	afterDay := opt.Since.AddDate(0, 0, -1).Format(time.DateOnly)
	beforeDay := opt.Until.AddDate(0, 0, 1).Format(time.DateOnly)
	sinceTS, untilTS := opt.Since.UTC().Format(time.RFC3339), opt.Until.UTC().Format(time.RFC3339)
	created := func(extra url.Values) url.Values {
		q := url.Values{"scope": {"all"}, "state": {"all"}, "created_after": {sinceTS}, "created_before": {untilTS}}
		for k, v := range extra {
			q[k] = v
		}
		return q
	}

	type step struct {
		label, file, path string
		q                 url.Values
	}
	// Events first: they are the ones GitLab prunes after three years.
	steps := []step{
		{"events", "events.json", "/users/" + uid + "/events", url.Values{"after": {afterDay}, "before": {beforeDay}, "sort": {"asc"}}},
		{"merge requests authored", "merge_requests_authored.json", "/merge_requests", created(url.Values{"author_id": {uid}})},
		{"merge requests to review", "merge_requests_reviewed.json", "/merge_requests", created(url.Values{"reviewer_id": {uid}})},
		{"issues authored", "issues.json", "/issues", created(url.Values{"author_id": {uid}})},
	}
	for _, g := range opt.Groups {
		gp := "/groups/" + url.PathEscape(g)
		steps = append(steps,
			step{g + ": merge requests authored", "merge_requests_authored.json", gp + "/merge_requests", created(url.Values{"author_id": {uid}})},
			step{g + ": merge requests to review", "merge_requests_reviewed.json", gp + "/merge_requests", created(url.Values{"reviewer_id": {uid}})},
			step{g + ": issues authored", "issues.json", gp + "/issues", created(url.Values{"author_id": {uid}})},
		)
	}
	stored := map[string][]Item{}
	for _, s := range steps {
		log.Printf("fetching %s...", s.label)
		items, err := c.collect(ctx, s.path, s.q)
		if err != nil {
			return fmt.Errorf("%s: %w", s.label, err)
		}
		merged, added, err := st.Merge(s.file, items, byID)
		if err != nil {
			return err
		}
		stored[s.file] = merged
		log.Printf("  %d fetched, %d new, %d stored", len(items), added, len(merged))
	}

	// Every project of the namespaces: candidates for the commit scan.
	scan := map[string]bool{}
	for _, g := range opt.Groups {
		log.Printf("listing projects of %s (with subgroups)...", g)
		projects, err := c.collect(ctx, "/groups/"+url.PathEscape(g)+"/projects", url.Values{
			"include_subgroups": {"true"}, "with_shared": {"false"}, "order_by": {"id"}, "sort": {"asc"},
		})
		if err != nil {
			return fmt.Errorf("projects of %s: %w", g, err)
		}
		skipped := 0
		for _, p := range projects {
			if worthScanning(p, opt.Since) {
				scan[str(p, "id")] = true
			} else {
				skipped++
			}
		}
		if _, _, err := st.Merge("projects.json", projects, byID); err != nil {
			return err
		}
		log.Printf("  %d projects, %d skipped (empty repository or no activity since %s)",
			len(projects), skipped, opt.Since.Format(time.DateOnly))
	}

	// Projects referenced by events, merge requests and issues.
	all := map[string]bool{}
	for _, ev := range stored["events.json"] {
		if pid := str(ev, "project_id"); pid != "" {
			all[pid] = true
			if strings.HasPrefix(str(ev, "action_name"), "pushed") {
				scan[pid] = true
			}
		}
	}
	for _, mr := range stored["merge_requests_authored.json"] {
		for _, k := range []string{"project_id", "source_project_id"} {
			if pid := str(mr, k); pid != "" {
				all[pid] = true
				scan[pid] = true
			}
		}
	}
	for _, f := range []string{"merge_requests_reviewed.json", "issues.json"} {
		for _, it := range stored[f] {
			if pid := str(it, "project_id"); pid != "" {
				all[pid] = true
			}
		}
	}
	if err := fetchProjects(ctx, c, st, sortedKeys(all)); err != nil {
		return err
	}

	if !opt.Commits {
		return nil
	}
	return scanCommits(ctx, c, st, user, sortedKeys(scan), opt)
}

// worthScanning skips projects that cannot hold commits in the range: an
// empty repository, or no activity at all since the start date.
func worthScanning(p Item, since time.Time) bool {
	if p["empty_repo"] == true {
		return false
	}
	if last, err := time.Parse(time.RFC3339, str(p, "last_activity_at")); err == nil && last.Before(since) {
		return false
	}
	return true
}

func fetchProjects(ctx context.Context, c *Client, st Store, pids []string) error {
	existing, err := st.Load("projects.json")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, p := range existing {
		known[str(p, "id")] = true
	}
	var todo []string
	for _, pid := range pids {
		if !known[pid] {
			todo = append(todo, pid)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	log.Printf("fetching %d project details (%d already known)...", len(todo), len(pids)-len(todo))
	results := parallel(todo, func(pid string) ([]Item, error) {
		var p Item
		_, err := c.get(ctx, "/projects/"+url.PathEscape(pid), url.Values{"simple": {"true"}}, &p)
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Status == http.StatusNotFound || apiErr.Status == http.StatusForbidden) {
			return []Item{{"id": json.Number(pid), "path_with_namespace": "(inaccessible project #" + pid + ")"}}, nil
		}
		if err != nil {
			return nil, err
		}
		return []Item{p}, nil
	})
	var projects []Item
	for _, r := range results {
		if r.err != nil {
			return r.err
		}
		projects = append(projects, r.items...)
	}
	_, _, err = st.Merge("projects.json", projects, byID)
	return err
}

// scanCommits looks for the user's commits project by project, in small
// batches. Each batch is saved, with the list of projects already scanned
// for this date range, so an interrupted run resumes where it stopped.
func scanCommits(ctx context.Context, c *Client, st Store, user Item, pids []string, opt FetchOptions) error {
	rangeKey := opt.Since.Format(time.DateOnly) + ".." + opt.Until.Format(time.DateOnly)
	scanned := map[string]bool{}
	if !opt.Rescan {
		done, err := st.Load("commit_scans.json")
		if err != nil {
			return err
		}
		for _, s := range done {
			scanned[str(s, "id")] = true
		}
	}
	var todo []string
	for _, pid := range pids {
		if !scanned[pid+"@"+rangeKey] {
			todo = append(todo, pid)
		}
	}
	ids := commitIdentities(ctx, c, user, opt.Authors)
	log.Printf("scanning commits in %d projects (%d already scanned for %s), authors: %s",
		len(todo), len(pids)-len(todo), rangeKey, strings.Join(ids.queries, ", "))

	batch := max(1, opt.BatchSize)
	total, found := len(todo), 0
	for start := 0; start < total; start += batch {
		chunk := todo[start:min(start+batch, total)]
		results := parallel(chunk, func(pid string) ([]Item, error) {
			return projectCommits(ctx, c, pid, ids, opt.Since, opt.Until)
		})
		var commits, marks []Item
		for i, r := range results {
			if r.err != nil {
				return r.err
			}
			commits = append(commits, r.items...)
			marks = append(marks, Item{"id": chunk[i] + "@" + rangeKey})
		}
		if _, _, err := st.Merge("commits.json", commits, byProjectAndID); err != nil {
			return err
		}
		if _, _, err := st.Merge("commit_scans.json", marks, byID); err != nil {
			return err
		}
		found += len(commits)
		log.Printf("  [%d/%d projects] %d commits found in this batch, %d in total",
			start+len(chunk), total, len(commits), found)
	}
	return nil
}

func projectCommits(ctx context.Context, c *Client, pid string, ids identities, since, until time.Time) ([]Item, error) {
	seen := map[string]bool{}
	var out []Item
	for _, author := range ids.queries {
		items, err := c.collect(ctx, "/projects/"+url.PathEscape(pid)+"/repository/commits", url.Values{
			"since":  {since.UTC().Format(time.RFC3339)},
			"until":  {until.UTC().Format(time.RFC3339)},
			"author": {author},
			"all":    {"true"},
		})
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status/100 == 4 {
			return out, nil // no repository access, empty or deleted repository
		}
		if err != nil {
			return nil, fmt.Errorf("commits of project %s: %w", pid, err)
		}
		for _, it := range items {
			sha := str(it, "id")
			if seen[sha] || !ids.match(it) {
				continue
			}
			seen[sha] = true
			it["project_id"] = json.Number(pid)
			out = append(out, it)
		}
	}
	return out, nil
}

type identities struct {
	queries []string        // values sent as the commits API "author" filter
	emails  map[string]bool // lower-cased, exact match on author_email
	names   map[string]bool // lower-cased, exact match on author_name
}

func commitIdentities(ctx context.Context, c *Client, user Item, extra []string) identities {
	ids := identities{emails: map[string]bool{}, names: map[string]bool{}}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		set := ids.names
		if strings.Contains(v, "@") {
			set = ids.emails
		}
		if !set[strings.ToLower(v)] {
			set[strings.ToLower(v)] = true
			ids.queries = append(ids.queries, v)
		}
	}
	add(str(user, "name"))
	add(str(user, "username"))
	for _, k := range []string{"email", "commit_email", "public_email"} {
		add(str(user, k))
	}
	var emails []Item
	if _, err := c.get(ctx, "/user/emails", nil, &emails); err == nil {
		for _, e := range emails {
			add(str(e, "email"))
		}
	}
	for _, a := range extra {
		add(a)
	}
	return ids
}

func (ids identities) match(commit Item) bool {
	return ids.emails[strings.ToLower(str(commit, "author_email"))] ||
		ids.names[strings.ToLower(str(commit, "author_name"))]
}

type result struct {
	items []Item
	err   error
}

// parallel runs fn over keys concurrently. Concurrency and pace are bounded
// by the client's limiter, not here.
func parallel(keys []string, fn func(string) ([]Item, error)) []result {
	out := make([]result, len(keys))
	var wg sync.WaitGroup
	for i, k := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := fn(k)
			out[i] = result{items, err}
		}()
	}
	wg.Wait()
	return out
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
