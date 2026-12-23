package service

import (
	"strings"
	"time"
	"unicode/utf8"
)

// nextStamp is a stamp a second later, so two saves within one second are
// still told apart.
func nextStamp(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return at + "+"
	}
	return t.Add(time.Second).Format(time.RFC3339)
}

// ScheduleCalendar is the schedule as an iCalendar file (RFC 5545), the
// times in UTC: calendars show them in the reader's own zone. It holds what
// the caller sees in ConferenceSchedule and no more; a talk that is no
// longer accepted is left out.
func (s *Service) ScheduleCalendar(v Visitor, ref string) ([]byte, string, error) {
	view, err := s.ConferenceSchedule(v, ref)
	if err != nil {
		return nil, "", err
	}
	c, err := s.conferenceFor(s.store.Data(), v, ref)
	if err != nil {
		return nil, "", err
	}
	var b strings.Builder
	line := func(name, value string) { foldICS(&b, name+":"+value) }
	line("BEGIN", "VCALENDAR")
	line("VERSION", "2.0")
	line("PRODID", "-//aemarket//conference schedule//EN")
	line("CALSCALE", "GREGORIAN")
	line("X-WR-CALNAME", escapeICS(view.Conference))
	stamp := s.Now().UTC().Format("20060102T150405Z")
	for _, x := range view.Sessions {
		if x.Problem != "" {
			continue
		}
		from, err1 := time.Parse(time.RFC3339, x.StartsAt)
		to, err2 := time.Parse(time.RFC3339, x.EndsAt)
		if err1 != nil || err2 != nil {
			continue
		}
		line("BEGIN", "VEVENT")
		line("UID", x.ID+"."+c.ID+"@aemarket")
		line("DTSTAMP", stamp)
		line("DTSTART", from.UTC().Format("20060102T150405Z"))
		line("DTEND", to.UTC().Format("20060102T150405Z"))
		title := x.Title
		if len(x.Speakers) > 0 {
			title += " (" + strings.Join(x.Speakers, ", ") + ")"
		}
		line("SUMMARY", escapeICS(title))
		var where []string
		for _, w := range []string{x.Track, view.Place} {
			if w != "" {
				where = append(where, w)
			}
		}
		if len(where) > 0 {
			line("LOCATION", escapeICS(strings.Join(where, ", ")))
		}
		if view.URL != "" {
			line("URL", strings.Map(dropControl, view.URL))
		}
		line("END", "VEVENT")
	}
	line("END", "VCALENDAR")
	return []byte(b.String()), c.Slug + ".ics", nil
}

func dropControl(r rune) rune {
	if r < ' ' || r == 0x7f {
		return -1
	}
	return r
}

// escapeICS writes a text value (RFC 5545, 3.3.11).
func escapeICS(s string) string {
	s = strings.NewReplacer("\\", `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`).Replace(s)
	return strings.Map(dropControl, s)
}

// foldICS writes a content line, folded at 75 bytes between characters.
func foldICS(b *strings.Builder, s string) {
	limit := 75
	for len(s) > limit {
		n := limit
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		b.WriteString(s[:n] + "\r\n ")
		s, limit = s[n:], 74
	}
	b.WriteString(s + "\r\n")
}
