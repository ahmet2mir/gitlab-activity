// Command gitlab-activity exports a user's GitLab activity (events, merge
// requests, reviews, issues, commits) and renders one PDF per month and one
// summary PDF per year.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"
)

// version is set at build time by goreleaser.
var version = "dev"

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	log.SetFlags(log.Ltime)
	var (
		gitlabURL = flag.String("url", envOr("GITLAB_URL", "https://gitlab.com"), "GitLab instance URL (env GITLAB_URL)")
		token     = flag.String("token", "", "API token with read_api scope (default: env GITLAB_TOKEN, then glab's stored token)")
		sinceStr  = flag.String("since", "", "start date YYYY-MM-DD (default: 3 years ago)")
		untilStr  = flag.String("until", "", "end date YYYY-MM-DD, inclusive (default: now)")
		dataDir   = flag.String("data", "data", "directory for the raw JSON cache")
		outDir    = flag.String("out", "reports", "directory for the PDF reports")
		tz        = flag.String("tz", "Local", "time zone used to group activity (e.g. Europe/Paris)")
		parallel  = flag.Int("parallel", 5, "maximum API requests in flight")
		rate      = flag.Float64("rate", 10, "maximum API requests started per second (0: unlimited)")
		batch     = flag.Int("batch", 20, "projects per commit-scan batch (progress is saved after each)")
		noCommits = flag.Bool("no-commits", false, "skip the per-project commit scan")
		rescan    = flag.Bool("rescan", false, "scan commits again in projects already scanned for the same range")
		hidden    = flag.String("add-hidden-text", "", "text embedded invisibly in the PDFs (readable by text extraction, e.g. LLMs)")
		showVer   = flag.Bool("version", false, "print the version and exit")
		authors   listFlag
		groups    listFlag
	)
	flag.Var(&authors, "author", "extra commit author name or email to match (repeatable)")
	flag.Var(&groups, "group", "namespace whose projects (and subgroups) are all scanned; repeatable or comma-separated")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gitlab-activity [flags] [fetch|report|all]\n\n"+
			"  fetch   download activity into the JSON cache (merged with earlier runs)\n"+
			"  report  render PDFs from the cache\n"+
			"  all     fetch then report (default)\n\nFlags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}

	cmd := "all"
	if flag.NArg() > 0 {
		cmd = flag.Arg(0)
	}
	if cmd != "all" && cmd != "fetch" && cmd != "report" {
		flag.Usage()
		os.Exit(2)
	}

	loc, err := time.LoadLocation(*tz)
	if err != nil {
		log.Fatalf("invalid -tz: %v", err)
	}
	since := time.Now().In(loc).AddDate(-3, 0, 0)
	if *sinceStr != "" {
		if since, err = time.ParseInLocation(time.DateOnly, *sinceStr, loc); err != nil {
			log.Fatalf("invalid -since: %v", err)
		}
	}
	until := time.Now().In(loc)
	if *untilStr != "" {
		day, err := time.ParseInLocation(time.DateOnly, *untilStr, loc)
		if err != nil {
			log.Fatalf("invalid -until: %v", err)
		}
		until = day.AddDate(0, 0, 1).Add(-time.Second)
	}
	if !since.Before(until) {
		log.Fatal("-since must be before -until")
	}
	var groupList []string
	for _, g := range groups {
		for _, part := range strings.Split(g, ",") {
			if part = strings.Trim(strings.TrimSpace(part), "/"); part != "" {
				groupList = append(groupList, part)
			}
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	st := Store{dir: *dataDir}

	if cmd == "fetch" || cmd == "all" {
		tok := resolveToken(*token, *gitlabURL)
		if tok == "" {
			log.Fatal("no token: set GITLAB_TOKEN, pass -token, or run `glab auth login`")
		}
		client := NewClient(*gitlabURL, tok, *parallel, *rate)
		err := Fetch(ctx, client, st, FetchOptions{
			Since: since, Until: until, Groups: groupList, Authors: authors,
			Commits: !*noCommits, Rescan: *rescan, BatchSize: *batch,
		})
		if err != nil {
			log.Fatal(err)
		}
	}
	if cmd == "report" || cmd == "all" {
		d, err := LoadDataset(st)
		if err != nil {
			log.Fatal(err)
		}
		host := *gitlabURL
		if u, err := url.Parse(*gitlabURL); err == nil && u.Host != "" {
			host = u.Host
		}
		if err := Report(d, ReportOptions{Out: *outDir, Since: since, Until: until, Loc: loc, Instance: host, Hidden: *hidden}); err != nil {
			log.Fatal(err)
		}
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func resolveToken(flagToken, gitlabURL string) string {
	if flagToken != "" {
		return flagToken
	}
	if t := os.Getenv("GITLAB_TOKEN"); t != "" {
		return t
	}
	host := gitlabURL
	if u, err := url.Parse(gitlabURL); err == nil && u.Host != "" {
		host = u.Host
	}
	out, err := exec.Command("glab", "config", "get", "token", "--host", host).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
