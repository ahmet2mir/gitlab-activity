package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"
)

type ReportOptions struct {
	Out      string
	Since    time.Time
	Until    time.Time
	Loc      *time.Location
	Instance string
	Hidden   string
}

// Report writes one PDF per month and one summary PDF per year.
func Report(d *Dataset, opt ReportOptions) error {
	months := d.Split("2006-01", opt.Since, opt.Until, opt.Loc)
	years := d.Split("2006", opt.Since, opt.Until, opt.Loc)

	keys := make([]string, 0, len(months))
	for k := range months {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if months[k].Empty() {
			continue
		}
		t, _ := time.ParseInLocation("2006-01", k, opt.Loc)
		path := filepath.Join(opt.Out, k[:4], k+".pdf")
		if err := monthReport(d, months[k], t, path, opt); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		log.Printf("wrote %s", path)
	}

	ykeys := make([]string, 0, len(years))
	for k := range years {
		ykeys = append(ykeys, k)
	}
	sort.Strings(ykeys)
	for _, y := range ykeys {
		path := filepath.Join(opt.Out, y, y+"-annual.pdf")
		if err := yearReport(d, years[y], months, y, path, opt); err != nil {
			return fmt.Errorf("%s: %w", y, err)
		}
		log.Printf("wrote %s", path)
	}
	return nil
}

func subtitle(d *Dataset, opt ReportOptions) string {
	return fmt.Sprintf("%s (@%s) - %s", d.User.Name, d.User.Username, opt.Instance)
}

func footer(d *Dataset) string {
	return fmt.Sprintf("@%s - generated %s by gitlab-activity", d.User.Username, time.Now().Format("2006-01-02"))
}

func statTiles(s Stats) []tile {
	return []tile{
		{"commits", s.Commits},
		{"pushes", s.Pushes},
		{"merge requests opened", s.MRsOpened},
		{"merge requests merged", s.MRsMerged},
		{"merge requests to review", s.Reviewed},
		{"approvals", s.Approvals},
		{"comments", s.Comments},
		{"issues opened", s.Issues},
	}
}

func monthReport(d *Dataset, p *Period, month time.Time, path string, opt ReportOptions) error {
	doc := newDoc("GitLab activity - "+month.Format("January 2006"), subtitle(d, opt), footer(d))
	doc.hidden(opt.Hidden)
	s := p.Stats(opt.Loc)
	doc.tiles(statTiles(s), 4)
	doc.note(fmt.Sprintf("%d active day%s this month.", s.ActiveDays, plural(s.ActiveDays)))

	// Daily chart.
	days := month.AddDate(0, 1, -1).Day()
	labels := make([]string, days)
	events, commits := make([]int, days), make([]int, days)
	for i := range labels {
		labels[i] = strconv.Itoa(i + 1)
	}
	for _, e := range p.Events {
		events[e.CreatedAt.In(opt.Loc).Day()-1]++
	}
	for _, c := range p.Commits {
		commits[c.AuthoredDate.In(opt.Loc).Day()-1]++
	}
	doc.section("Daily activity")
	doc.SetFont(font, "", 6.5)
	doc.bars(labels, []series{{"events", colAccent, events}, {"commits", colAccent2, commits}}, 38)

	projectTable(doc, d.ProjectActivity(p), 0)
	mrTable(doc, d, "Merge requests opened", p.MRsOpened, func(m MergeRequest) time.Time { return m.CreatedAt }, opt.Loc)
	mrTable(doc, d, "Merge requests merged", p.MRsMerged, func(m MergeRequest) time.Time { return *m.MergedAt }, opt.Loc)
	mrTable(doc, d, "Merge requests to review", p.MRsReviewed, func(m MergeRequest) time.Time { return m.CreatedAt }, opt.Loc)

	if len(p.Issues) > 0 {
		doc.section(fmt.Sprintf("Issues opened (%d)", len(p.Issues)))
		rows := make([][]cell, 0, len(p.Issues))
		for _, i := range p.Issues {
			rows = append(rows, []cell{
				c(i.CreatedAt.In(opt.Loc).Format("02 Jan")),
				c(d.ProjectName(i.ProjectID)),
				{text: fmt.Sprintf("#%d %s", i.IID, i.Title), link: i.WebURL},
				c(i.State),
			})
		}
		doc.table([]column{{"Date", .09, "L"}, {"Project", .28, "L"}, {"Issue", .51, "L"}, {"State", .12, "L"}}, rows)
	}

	if len(p.Commits) > 0 {
		doc.section(fmt.Sprintf("Commits (%d)", len(p.Commits)))
		rows := make([][]cell, 0, len(p.Commits))
		for _, cm := range p.Commits {
			rows = append(rows, []cell{
				c(cm.AuthoredDate.In(opt.Loc).Format("02 Jan 15:04")),
				c(d.ProjectName(cm.ProjectID)),
				{text: cm.ShortID, link: cm.WebURL},
				c(cm.Title),
			})
		}
		doc.table([]column{{"Date", .13, "L"}, {"Project", .27, "L"}, {"SHA", .1, "L"}, {"Title", .5, "L"}}, rows)
	}

	if len(p.Events) > 0 {
		doc.section(fmt.Sprintf("Activity log (%d events)", len(p.Events)))
		rows := make([][]cell, 0, len(p.Events))
		for _, e := range p.Events {
			rows = append(rows, []cell{
				c(e.CreatedAt.In(opt.Loc).Format("02 Jan 15:04")),
				c(d.ProjectName(e.ProjectID)),
				c(e.Describe()),
			})
		}
		doc.table([]column{{"Date", .13, "L"}, {"Project", .27, "L"}, {"Action", .6, "L"}}, rows)
	}
	return save(doc, path)
}

func yearReport(d *Dataset, p *Period, months map[string]*Period, year, path string, opt ReportOptions) error {
	doc := newDoc("GitLab activity - "+year, subtitle(d, opt), footer(d))
	doc.hidden(opt.Hidden)
	s := p.Stats(opt.Loc)
	doc.tiles(statTiles(s), 4)
	note := fmt.Sprintf("%d active day%s this year.", s.ActiveDays, plural(s.ActiveDays))
	if y, _ := strconv.Atoi(year); y == opt.Since.In(opt.Loc).Year() {
		note += " Data starts on " + opt.Since.In(opt.Loc).Format("2 January 2006") + "."
	}
	if u := opt.Until.In(opt.Loc); atoi(year) == u.Year() && (u.Month() != time.December || u.Day() != 31) {
		note += " Data ends on " + opt.Until.In(opt.Loc).Format("2 January 2006") + "."
	}
	doc.note(note)

	labels := make([]string, 12)
	events, commits, mrs := make([]int, 12), make([]int, 12), make([]int, 12)
	var rows [][]cell
	for m := range 12 {
		t := time.Date(atoi(year), time.Month(m+1), 1, 0, 0, 0, 0, opt.Loc)
		labels[m] = t.Format("Jan")
		mp := months[t.Format("2006-01")]
		if mp == nil {
			mp = &Period{}
		}
		ms := mp.Stats(opt.Loc)
		events[m], commits[m], mrs[m] = len(mp.Events), ms.Commits, ms.MRsOpened
		rows = append(rows, []cell{
			c(t.Format("January")),
			c(strconv.Itoa(ms.Commits)), c(strconv.Itoa(ms.Pushes)),
			c(strconv.Itoa(ms.MRsOpened)), c(strconv.Itoa(ms.MRsMerged)), c(strconv.Itoa(ms.Reviewed)),
			c(strconv.Itoa(ms.Comments)), c(strconv.Itoa(ms.Issues)), c(strconv.Itoa(ms.ActiveDays)),
		})
	}
	doc.section("Monthly activity")
	doc.SetFont(font, "", 7.5)
	doc.bars(labels, []series{
		{"events", colAccent, events},
		{"commits", colAccent2, commits},
		{"merge requests", rgb{46, 160, 110}, mrs},
	}, 45)
	doc.Ln(2)
	n := .1
	doc.table([]column{
		{"Month", .2, "L"}, {"Commits", n, "R"}, {"Pushes", n, "R"}, {"MRs opened", n, "R"}, {"MRs merged", n, "R"},
		{"To review", n, "R"}, {"Comments", n, "R"}, {"Issues", n, "R"}, {"Active days", n, "R"},
	}, rows)

	projectTable(doc, d.ProjectActivity(p), 25)
	mrTable(doc, d, "Merge requests opened", p.MRsOpened, func(m MergeRequest) time.Time { return m.CreatedAt }, opt.Loc)
	return save(doc, path)
}

func projectTable(doc *doc, projects []ProjectActivity, limit int) {
	if len(projects) == 0 {
		return
	}
	title := fmt.Sprintf("Projects (%d)", len(projects))
	if limit > 0 && len(projects) > limit {
		title = fmt.Sprintf("Top %d projects (of %d)", limit, len(projects))
		projects = projects[:limit]
	}
	doc.section(title)
	rows := make([][]cell, 0, len(projects))
	for _, a := range projects {
		rows = append(rows, []cell{
			c(a.Name), c(strconv.Itoa(a.Commits)), c(strconv.Itoa(a.MRs)), c(strconv.Itoa(a.Comments)), c(strconv.Itoa(a.Events)),
		})
	}
	doc.table([]column{{"Project", .56, "L"}, {"Commits", .11, "R"}, {"MRs", .11, "R"}, {"Comments", .11, "R"}, {"Events", .11, "R"}}, rows)
}

func mrTable(doc *doc, d *Dataset, title string, mrs []MergeRequest, at func(MergeRequest) time.Time, loc *time.Location) {
	if len(mrs) == 0 {
		return
	}
	doc.section(fmt.Sprintf("%s (%d)", title, len(mrs)))
	rows := make([][]cell, 0, len(mrs))
	for _, m := range mrs {
		rows = append(rows, []cell{
			c(at(m).In(loc).Format("02 Jan")),
			c(d.ProjectName(m.ProjectID)),
			{text: fmt.Sprintf("!%d %s", m.IID, m.Title), link: m.WebURL},
			c(m.State),
		})
	}
	doc.table([]column{{"Date", .09, "L"}, {"Project", .28, "L"}, {"Merge request", .51, "L"}, {"State", .12, "L"}}, rows)
}

func save(doc *doc, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return doc.OutputFileAndClose(path)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
