package content

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Chapter is one chapter of a video: its start and title.
type Chapter struct {
	// At is the start, "MM:SS" or "H:MM:SS".
	At    string `yaml:"at" json:"at"`
	Title string `yaml:"title" json:"title"`
}

// Caption is one caption track of a video.
type Caption struct {
	Lang string `yaml:"lang" json:"lang"`
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	SHA  string `yaml:"sha" json:"sha"`
	// Type: application/x-subrip or text/vtt.
	Type string `yaml:"type,omitempty" json:"type,omitempty"`
}

// VideoResult is what YouTube says of the upload.
type VideoResult struct {
	VideoID string `yaml:"video_id,omitempty" json:"video_id,omitempty"`
	URL     string `yaml:"url,omitempty" json:"url,omitempty"`
	// Processing: processing, succeeded, failed, terminated.
	Processing string `yaml:"processing,omitempty" json:"processing,omitempty"`
}

// Video is one video (content/videos/<id>.yaml). Its YouTube upload is a
// variant of destination youtube; its announcements in other networks are
// variants with video_id.
type Video struct {
	ID        string `yaml:"-" json:"id"`
	ArticleID string `yaml:"article_id,omitempty" json:"article_id,omitempty"`
	// File is the video's blob.
	File        Media     `yaml:"file" json:"file"`
	Title       string    `yaml:"title" json:"title"`
	Description string    `yaml:"description,omitempty" json:"description,omitempty"`
	Chapters    []Chapter `yaml:"chapters,omitempty" json:"chapters,omitempty"`
	Tags        []string  `yaml:"tags,omitempty" json:"tags,omitempty"`
	// Category is YouTube's category id (28 Science & Technology).
	Category string `yaml:"category,omitempty" json:"category,omitempty"`
	Lang     string `yaml:"lang,omitempty" json:"lang,omitempty"`
	// Privacy: public, unlisted, private.
	Privacy   string         `yaml:"privacy,omitempty" json:"privacy,omitempty"`
	PublishAt string         `yaml:"publish_at,omitempty" json:"publish_at,omitempty"`
	ForKids   bool           `yaml:"for_kids,omitempty" json:"for_kids"`
	Synthetic bool           `yaml:"synthetic,omitempty" json:"synthetic"`
	Thumbnail *Media         `yaml:"thumbnail,omitempty" json:"thumbnail,omitempty"`
	Captions  []Caption      `yaml:"captions,omitempty" json:"captions,omitempty"`
	Playlist  string         `yaml:"playlist,omitempty" json:"playlist,omitempty"`
	Shorts    bool           `yaml:"shorts,omitempty" json:"shorts"`
	Result    VideoResult    `yaml:"result,omitempty" json:"result,omitempty"`
	CreatedBy string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	CreatedAt string         `yaml:"created_at" json:"created_at"`
	UpdatedAt string         `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	Extra     map[string]any `yaml:",inline" json:"-"`
}

var chapterAt = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})$`)

// ChapterSeconds reads a chapter start; ok is false when it does not parse.
func ChapterSeconds(at string) (int, bool) {
	m := chapterAt.FindStringSubmatch(strings.TrimSpace(at))
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mm, _ := strconv.Atoi(m[2])
	ss, _ := strconv.Atoi(m[3])
	if ss > 59 || (m[1] != "" && mm > 59) {
		return 0, false
	}
	return h*3600 + mm*60 + ss, true
}

// FormatChapter writes seconds as YouTube does: M:SS, or H:MM:SS from an
// hour, with the first chapter written 00:00.
func FormatChapter(sec int) string {
	if sec == 0 {
		return "00:00"
	}
	h, m, s := sec/3600, sec/60%60, sec%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// FullDescription is the description YouTube gets: the text, then the
// chapters as timestamp lines.
func (v Video) FullDescription() string {
	d := strings.TrimRight(v.Description, "\n ")
	if len(v.Chapters) == 0 {
		return d
	}
	var b strings.Builder
	b.WriteString(d)
	if d != "" {
		b.WriteString("\n\n")
	}
	for i, c := range v.Chapters {
		sec, ok := ChapterSeconds(c.At)
		at := c.At
		if ok {
			at = FormatChapter(sec)
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(at + " " + strings.TrimSpace(c.Title))
	}
	return b.String()
}
