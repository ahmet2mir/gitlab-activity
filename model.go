package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type User struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	WebURL   string `json:"web_url"`
}

type Event struct {
	ID          int       `json:"id"`
	ProjectID   int       `json:"project_id"`
	ActionName  string    `json:"action_name"`
	TargetType  string    `json:"target_type"`
	TargetIID   int       `json:"target_iid"`
	TargetTitle string    `json:"target_title"`
	CreatedAt   time.Time `json:"created_at"`
	PushData    *struct {
		CommitCount int    `json:"commit_count"`
		Action      string `json:"action"`
		RefType     string `json:"ref_type"`
		Ref         string `json:"ref"`
		CommitTitle string `json:"commit_title"`
	} `json:"push_data"`
	Note *struct {
		NoteableType string `json:"noteable_type"`
		NoteableIID  int    `json:"noteable_iid"`
	} `json:"note"`
}

type MergeRequest struct {
	ID        int        `json:"id"`
	IID       int        `json:"iid"`
	ProjectID int        `json:"project_id"`
	Title     string     `json:"title"`
	State     string     `json:"state"`
	CreatedAt time.Time  `json:"created_at"`
	MergedAt  *time.Time `json:"merged_at"`
	WebURL    string     `json:"web_url"`
}

type Issue struct {
	ID        int       `json:"id"`
	IID       int       `json:"iid"`
	ProjectID int       `json:"project_id"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	WebURL    string    `json:"web_url"`
}

type Commit struct {
	ID           string    `json:"id"`
	ShortID      string    `json:"short_id"`
	Title        string    `json:"title"`
	AuthoredDate time.Time `json:"authored_date"`
	ProjectID    int       `json:"project_id"`
	WebURL       string    `json:"web_url"`
}

type Project struct {
	ID                int    `json:"id"`
	PathWithNamespace string `json:"path_with_namespace"`
	WebURL            string `json:"web_url"`
}

// Dataset is everything loaded from the store.
type Dataset struct {
	User        User
	Events      []Event
	MRsAuthored []MergeRequest
	MRsReviewed []MergeRequest
	Issues      []Issue
	Commits     []Commit
	Projects    map[int]Project
}

func LoadDataset(st Store) (*Dataset, error) {
	d := &Dataset{Projects: map[int]Project{}}
	data, err := os.ReadFile(st.path("user.json"))
	if err == nil {
		err = json.Unmarshal(data, &d.User)
	}
	if err != nil {
		return nil, fmt.Errorf("no fetched data in %s, run fetch first: %w", st.dir, err)
	}
	if d.Events, err = LoadTyped[Event](st, "events.json"); err != nil {
		return nil, err
	}
	if d.MRsAuthored, err = LoadTyped[MergeRequest](st, "merge_requests_authored.json"); err != nil {
		return nil, err
	}
	if d.MRsReviewed, err = LoadTyped[MergeRequest](st, "merge_requests_reviewed.json"); err != nil {
		return nil, err
	}
	if d.Issues, err = LoadTyped[Issue](st, "issues.json"); err != nil {
		return nil, err
	}
	commits, err := LoadTyped[Commit](st, "commits.json")
	if err != nil {
		return nil, err
	}
	// The same commit can live in several projects (forks, mirrors).
	seen := map[string]bool{}
	for _, c := range commits {
		if !seen[c.ID] {
			seen[c.ID] = true
			d.Commits = append(d.Commits, c)
		}
	}
	projects, err := LoadTyped[Project](st, "projects.json")
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		d.Projects[p.ID] = p
	}
	return d, nil
}

func (d *Dataset) ProjectName(id int) string {
	if p, ok := d.Projects[id]; ok && p.PathWithNamespace != "" {
		return p.PathWithNamespace
	}
	if id == 0 {
		return "-"
	}
	return fmt.Sprintf("project #%d", id)
}

// Period groups the activity of one month or one year.
type Period struct {
	Events      []Event
	Commits     []Commit
	MRsOpened   []MergeRequest
	MRsMerged   []MergeRequest
	MRsReviewed []MergeRequest
	Issues      []Issue
}

type Stats struct {
	Commits, Pushes, MRsOpened, MRsMerged, Reviewed, Approvals, Issues, Comments, ActiveDays int
}

func (p *Period) Stats(loc *time.Location) Stats {
	s := Stats{
		Commits:   len(p.Commits),
		MRsOpened: len(p.MRsOpened),
		MRsMerged: len(p.MRsMerged),
		Reviewed:  len(p.MRsReviewed),
		Issues:    len(p.Issues),
	}
	days := map[string]bool{}
	for _, e := range p.Events {
		days[e.CreatedAt.In(loc).Format(time.DateOnly)] = true
		switch {
		case strings.HasPrefix(e.ActionName, "pushed"):
			s.Pushes++
		case e.ActionName == "commented on":
			s.Comments++
		case e.ActionName == "approved":
			s.Approvals++
		}
	}
	for _, c := range p.Commits {
		days[c.AuthoredDate.In(loc).Format(time.DateOnly)] = true
	}
	s.ActiveDays = len(days)
	return s
}

func (p *Period) Empty() bool {
	return len(p.Events)+len(p.Commits)+len(p.MRsOpened)+len(p.MRsMerged)+len(p.MRsReviewed)+len(p.Issues) == 0
}

// Split groups the dataset by key (for example "2006-01" or "2006"),
// ignoring anything outside [since, until].
func (d *Dataset) Split(layout string, since, until time.Time, loc *time.Location) map[string]*Period {
	out := map[string]*Period{}
	get := func(t time.Time) *Period {
		if t.Before(since) || t.After(until) {
			return nil
		}
		k := t.In(loc).Format(layout)
		if out[k] == nil {
			out[k] = &Period{}
		}
		return out[k]
	}
	for _, e := range d.Events {
		if p := get(e.CreatedAt); p != nil {
			p.Events = append(p.Events, e)
		}
	}
	for _, c := range d.Commits {
		if p := get(c.AuthoredDate); p != nil {
			p.Commits = append(p.Commits, c)
		}
	}
	for _, m := range d.MRsAuthored {
		if p := get(m.CreatedAt); p != nil {
			p.MRsOpened = append(p.MRsOpened, m)
		}
		if m.MergedAt != nil {
			if p := get(*m.MergedAt); p != nil {
				p.MRsMerged = append(p.MRsMerged, m)
			}
		}
	}
	for _, m := range d.MRsReviewed {
		if p := get(m.CreatedAt); p != nil {
			p.MRsReviewed = append(p.MRsReviewed, m)
		}
	}
	for _, i := range d.Issues {
		if p := get(i.CreatedAt); p != nil {
			p.Issues = append(p.Issues, i)
		}
	}
	for _, p := range out {
		sort.Slice(p.Events, func(i, j int) bool { return p.Events[i].CreatedAt.Before(p.Events[j].CreatedAt) })
		sort.Slice(p.Commits, func(i, j int) bool { return p.Commits[i].AuthoredDate.Before(p.Commits[j].AuthoredDate) })
		sortMRs(p.MRsOpened, func(m MergeRequest) time.Time { return m.CreatedAt })
		sortMRs(p.MRsMerged, func(m MergeRequest) time.Time { return *m.MergedAt })
		sortMRs(p.MRsReviewed, func(m MergeRequest) time.Time { return m.CreatedAt })
		sort.Slice(p.Issues, func(i, j int) bool { return p.Issues[i].CreatedAt.Before(p.Issues[j].CreatedAt) })
	}
	return out
}

func sortMRs(mrs []MergeRequest, at func(MergeRequest) time.Time) {
	sort.Slice(mrs, func(i, j int) bool { return at(mrs[i]).Before(at(mrs[j])) })
}

// ProjectActivity counts activity per project, busiest first.
type ProjectActivity struct {
	Name                           string
	Commits, MRs, Events, Comments int
}

func (d *Dataset) ProjectActivity(p *Period) []ProjectActivity {
	m := map[int]*ProjectActivity{}
	get := func(id int) *ProjectActivity {
		if m[id] == nil {
			m[id] = &ProjectActivity{Name: d.ProjectName(id)}
		}
		return m[id]
	}
	for _, c := range p.Commits {
		get(c.ProjectID).Commits++
	}
	for _, mr := range p.MRsOpened {
		get(mr.ProjectID).MRs++
	}
	for _, e := range p.Events {
		if e.ProjectID == 0 {
			continue
		}
		a := get(e.ProjectID)
		a.Events++
		if e.ActionName == "commented on" {
			a.Comments++
		}
	}
	out := make([]ProjectActivity, 0, len(m))
	for _, a := range m {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		ti, tj := out[i].Commits+out[i].MRs+out[i].Events, out[j].Commits+out[j].MRs+out[j].Events
		if ti != tj {
			return ti > tj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Describe renders an event as a short sentence.
func (e Event) Describe() string {
	action := e.ActionName
	if action == "accepted" {
		action = "merged"
	}
	if e.PushData != nil && strings.HasPrefix(e.ActionName, "pushed") {
		s := fmt.Sprintf("%s %s %s", action, e.PushData.RefType, e.PushData.Ref)
		if e.PushData.CommitCount > 0 {
			s += fmt.Sprintf(" (%d commit%s)", e.PushData.CommitCount, plural(e.PushData.CommitCount))
		}
		if e.PushData.CommitTitle != "" {
			s += ": " + e.PushData.CommitTitle
		}
		return s
	}
	target := targetLabel(e.TargetType, e.TargetIID)
	if e.Note != nil {
		target = targetLabel(e.Note.NoteableType, e.Note.NoteableIID)
	}
	s := action
	if target != "" {
		s += " " + target
	}
	if e.TargetTitle != "" {
		s += ": " + e.TargetTitle
	}
	return s
}

func targetLabel(kind string, iid int) string {
	switch kind {
	case "":
		return ""
	case "MergeRequest":
		return fmt.Sprintf("MR !%d", iid)
	case "Issue", "WorkItem":
		return fmt.Sprintf("issue #%d", iid)
	case "Commit":
		return "commit"
	case "Milestone":
		return fmt.Sprintf("milestone %%%d", iid)
	}
	if iid > 0 {
		return fmt.Sprintf("%s %d", strings.ToLower(kind), iid)
	}
	return strings.ToLower(kind)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
