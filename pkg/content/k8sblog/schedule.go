package k8sblog

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Pacific is the fixed offset of the dates the blog uses (observed:
// "2026-05-26T09:30:00-08:00").
var Pacific = time.FixedZone("-08:00", -8*3600)

// DateLayout is the form of the front matter's date.
const DateLayout = "2006-01-02T15:04:05-07:00"

// ScheduleInput is what the second, "schedule" PR needs (rule 43): the
// merged file, the agreed time, the dates of the blog's other posts and,
// for a mirror, the original's publication time.
type ScheduleInput struct {
	Index        string      `json:"index"`
	Date         time.Time   `json:"date"`
	Now          time.Time   `json:"now"`
	Taken        []time.Time `json:"taken,omitempty"`
	OriginalDate time.Time   `json:"original_date,omitempty"`
}

// ScheduleResult is the changed file with the findings on the date.
type ScheduleResult struct {
	Index    string    `json:"index"`
	Date     string    `json:"date"`
	Findings []Finding `json:"findings"`
}

var (
	draftLine = regexp.MustCompile(`(?m)^draft:\s*true\s*(#.*)?$`)
	dateLine  = regexp.MustCompile(`(?m)^date:`)
)

// SplitIndex returns the front matter and the body of a post file.
func SplitIndex(index string) (frontMatter, body string, ok bool) {
	index = strings.ReplaceAll(index, "\r\n", "\n")
	if !strings.HasPrefix(index, "---\n") {
		return "", index, false
	}
	rest := index[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return rest[:len(rest)-3], "", true
		}
		return "", index, false
	}
	return rest[:end+1], strings.TrimLeft(rest[end+5:], "\n"), true
}

// PostDate returns the date of a post file's front matter, if it has one.
func PostDate(index string) (time.Time, bool) {
	fm, _, ok := SplitIndex(index)
	if !ok {
		return time.Time{}, false
	}
	var v struct {
		Date any `yaml:"date"`
	}
	if yaml.Unmarshal([]byte(fm), &v) != nil || v.Date == nil {
		return time.Time{}, false
	}
	switch d := v.Date.(type) {
	case time.Time:
		return d, true
	case string:
		for _, l := range []string{DateLayout, "2006-01-02T15:04:05", "2006-01-02"} {
			if t, err := time.Parse(l, d); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// Schedule replaces draft: true with the date and checks the date: in the
// future, on a weekday, on a day with no other post, and for a mirror on
// the original's date at most 12 hours after it (rule 20).
func Schedule(in ScheduleInput) ScheduleResult {
	var r ScheduleResult
	d := in.Date.In(Pacific)
	r.Date = d.Format(DateLayout)
	fm, _, ok := SplitIndex(in.Index)
	switch {
	case !ok:
		r.Findings = append(r.Findings, Finding{Code: "schedule_no_front_matter", Rule: 43, Level: LevelError, Message: "The file has no front matter."})
	case dateLine.MatchString(fm):
		r.Findings = append(r.Findings, Finding{Code: "schedule_has_date", Rule: 43, Level: LevelError, Message: "The post already has a date."})
	case !draftLine.MatchString(fm):
		r.Findings = append(r.Findings, Finding{Code: "schedule_no_draft", Rule: 43, Level: LevelError, Message: "The post has no draft: true line to replace."})
	default:
		newFM := draftLine.ReplaceAllString(fm, "date: "+r.Date)
		r.Index = strings.Replace(strings.ReplaceAll(in.Index, "\r\n", "\n"), fm, newFM, 1)
	}
	if in.Date.IsZero() {
		r.Findings = append(r.Findings, Finding{Code: "schedule_no_date", Rule: 43, Level: LevelError, Message: "Choose the publication date."})
		return r
	}
	if !in.Now.IsZero() && !d.After(in.Now) {
		r.Findings = append(r.Findings, Finding{Code: "schedule_past", Rule: 43, Level: LevelError, Message: "The date must be in the future."})
	}
	if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
		r.Findings = append(r.Findings, Finding{Code: "schedule_weekend", Rule: 43, Level: LevelError,
			Message: fmt.Sprintf("%s is a %s; posts go out on weekdays.", d.Format("2006-01-02"), wd)})
	}
	day := d.Format("2006-01-02")
	for _, t := range in.Taken {
		if t.In(Pacific).Format("2006-01-02") == day {
			r.Findings = append(r.Findings, Finding{Code: "schedule_taken", Rule: 43, Level: LevelError,
				Message: fmt.Sprintf("Another post is scheduled on %s; choose a day with no other post.", day)})
			break
		}
	}
	if !in.OriginalDate.IsZero() {
		o := in.OriginalDate.In(Pacific)
		diff := d.Sub(o)
		if o.Format("2006-01-02") != day || diff < 0 || diff > 12*time.Hour {
			r.Findings = append(r.Findings, Finding{Code: "schedule_mirror_date", Rule: 20, Level: LevelError,
				Message: fmt.Sprintf("A mirror goes out on the original's date, %s, at most 12 hours after %s.", o.Format("2006-01-02"), o.Format("15:04 -07:00"))})
		}
	}
	SortFindings(r.Findings)
	return r
}

// ScheduleTitle is the title of the schedule PR: "Schedule <topic> blog post".
func ScheduleTitle(title string) string { return topic(title, "Schedule ", " blog post", PRTitleMax) }

// ScheduleBody is the description of the schedule PR.
func ScheduleBody(title, date, submitPR string) string {
	var s strings.Builder
	s.WriteString("### Description\n\n")
	fmt.Fprintf(&s, "This PR schedules the blog post %q for %s by replacing `draft: true` with the date.", title, date)
	if submitPR != "" {
		fmt.Fprintf(&s, " The post was merged in %s.", submitPR)
	}
	s.WriteString("\n\n" + AIDisclosure + "\n\n### Issue\n\nThere is no issue for this post.\n")
	return s.String()
}

// CanonicalURL is the public URL of a post: the blog's permalink
// /blog/YYYY/MM/DD/<slug>/ by the post's date.
func CanonicalURL(blog Blog, slug string, date time.Time) string {
	return fmt.Sprintf("%s/blog/%s/%s/", blog.Site(), date.In(Pacific).Format("2006/01/02"), slug)
}
