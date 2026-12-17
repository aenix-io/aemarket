package k8sblog

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
)

// Identity is the Git author of the commit: the name and email of the
// CNCF CLA signature (rule 33).
type Identity struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// The commit rules (rule 31).
const (
	CommitSubjectSoft = 50
	CommitSubjectHard = 72
	PRTitleMax        = 50
)

var (
	aiNames      = regexp.MustCompile(`(?i)\b(claude|anthropic|copilot|chatgpt|gpt-?\d*|openai|codex|gemini|llm|ai|bot|cursor|devin|kimi)\b`)
	trailerLine  = regexp.MustCompile(`^([A-Za-z][A-Za-z-]*):\s*(.*)$`)
	aiTrailers   = map[string]bool{"assisted-by": true, "co-developed-by": true, "generated-by": true, "ai-assisted-by": true, "made-with": true}
	ghReference  = regexp.MustCompile(`(^|[\s(])(#\d+|@[A-Za-z0-9][A-Za-z0-9-]*)\b`)
	vagueSubject = regexp.MustCompile(`(?i)^(add(ed)? (a )?(new )?blog( post)?|(add )?draft( post)?|initial commit|wip|update|updates|fix|blog post|new post|first draft)\.?$`)
	pastTense    = regexp.MustCompile(`^[A-Z][a-z]{2,}(ed|ing)$`)
	imperatives  = map[string]bool{"Embed": true, "Need": true, "Feed": true, "Seed": true, "Speed": true, "Proceed": true, "Exceed": true, "Shed": true, "Bring": true, "Ring": true, "String": true}
)

// notImperative guesses a subject's first word that is not in the
// imperative mood: "Added", "Adding", "Adds".
func notImperative(w string) bool {
	if imperatives[w] || !upperFirst(w) {
		return false
	}
	if pastTense.MatchString(w) {
		return true
	}
	return len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is")
}

// CheckCommitMessage checks the owner's commit message (rules 31 and 32):
// written by him, never generated; a short capitalised imperative subject
// without a period; no issue references or mentions; no AI trailers.
func CheckCommitMessage(msg string) []Finding {
	msg = strings.TrimRight(strings.ReplaceAll(msg, "\r\n", "\n"), "\n ")
	if strings.TrimSpace(msg) == "" {
		return []Finding{{Code: "commit_empty", Rule: 31, Level: LevelError,
			Message: "Write the commit message yourself: the Kubernetes AI policy does not allow generated commit messages."}}
	}
	var fs []Finding
	lines := strings.Split(msg, "\n")
	subject := lines[0]
	n := runeLen(subject)
	switch {
	case n > CommitSubjectHard:
		fs = append(fs, Finding{Code: "commit_subject_long", Rule: 31, Level: LevelError,
			Message: fmt.Sprintf("The subject is %d characters; it may not exceed %d.", n, CommitSubjectHard)})
	case n > CommitSubjectSoft:
		fs = append(fs, Finding{Code: "commit_subject_long", Rule: 31, Level: LevelWarning,
			Message: fmt.Sprintf("The subject is %d characters; keep it within %d.", n, CommitSubjectSoft)})
	}
	if !upperFirst(subject) {
		fs = append(fs, Finding{Code: "commit_capital", Rule: 31, Level: LevelError, Message: "Start the subject with a capital letter."})
	}
	if strings.HasSuffix(strings.TrimSpace(subject), ".") {
		fs = append(fs, Finding{Code: "commit_period", Rule: 31, Level: LevelError, Message: "The subject has no period at the end."})
	}
	if f := strings.Fields(subject); len(f) > 0 && notImperative(f[0]) {
		fs = append(fs, Finding{Code: "commit_imperative", Rule: 31, Level: LevelWarning,
			Message: fmt.Sprintf("Write the subject in the imperative mood (\"Add\", not %q).", f[0])})
	}
	if vagueSubject.MatchString(strings.TrimSpace(subject)) {
		fs = append(fs, Finding{Code: "commit_vague", Rule: 31, Level: LevelError,
			Message: "Say what the post is about, as in \"Add blog post on <topic>\"."})
	}
	if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
		fs = append(fs, Finding{Code: "commit_blank", Rule: 31, Level: LevelError, Message: "Leave a blank line after the subject."})
	}
	for i, l := range lines {
		if ghReference.MatchString(l) {
			fs = append(fs, Finding{Code: "commit_reference", Rule: 31, Level: LevelError, Line: i + 1,
				Message: "Commit messages carry no #issue references or @mentions."})
		}
		if i > 0 && runeLen(l) > 72 {
			fs = append(fs, Finding{Code: "commit_body_wrap", Rule: 31, Level: LevelWarning, Line: i + 1,
				Message: "Wrap the body at 72 characters."})
		}
		m := trailerLine.FindStringSubmatch(l)
		if m == nil || i == 0 {
			continue
		}
		key := strings.ToLower(m[1])
		switch {
		case aiTrailers[key]:
			fs = append(fs, Finding{Code: "commit_ai_trailer", Rule: 32, Level: LevelError, Line: i + 1,
				Message: fmt.Sprintf("Remove %q: the Kubernetes AI policy forbids AI trailers in commits.", m[1])})
		case (key == "co-authored-by" || key == "signed-off-by") && aiNames.MatchString(m[2]):
			fs = append(fs, Finding{Code: "commit_ai_trailer", Rule: 32, Level: LevelError, Line: i + 1,
				Message: fmt.Sprintf("Remove %q: an AI may not co-author or sign a commit to Kubernetes.", l)})
		}
	}
	return fs
}

// CheckIdentity is rule 33: the author's name and email are set and, when
// the CLA email is known, equal to it.
func CheckIdentity(id Identity, claEmail string) []Finding {
	var fs []Finding
	if strings.TrimSpace(id.Name) == "" {
		fs = append(fs, Finding{Code: "identity_name", Rule: 33, Level: LevelError, Message: "Set the Git author name, as signed in the CNCF CLA."})
	}
	if a, err := mail.ParseAddress(id.Email); err != nil || a.Address != id.Email {
		fs = append(fs, Finding{Code: "identity_email", Rule: 33, Level: LevelError, Message: "Set the Git author email, as signed in the CNCF CLA."})
	} else if claEmail != "" && !strings.EqualFold(claEmail, id.Email) {
		fs = append(fs, Finding{Code: "identity_cla", Rule: 33, Level: LevelError,
			Message: fmt.Sprintf("The commit email %s differs from the CLA email %s; the EasyCLA check will fail.", id.Email, claEmail)})
	}
	return fs
}

// topic is the title shortened to fit after prefix within max characters,
// cut at a word.
func topic(title, prefix, suffix string, max int) string {
	ws := strings.Fields(strings.TrimRight(title, ".!?"))
	for len(ws) > 1 && runeLen(prefix+strings.Join(ws, " ")+suffix) > max {
		ws = ws[:len(ws)-1]
		for len(ws) > 1 && smallWords[strings.ToLower(ws[len(ws)-1])] {
			ws = ws[:len(ws)-1]
		}
	}
	return prefix + strings.Join(ws, " ") + suffix
}

// PRTitle is the title of the submission PR (rule 34).
func PRTitle(b Bundle) string { return topic(b.Title, "Add blog post on ", "", PRTitleMax) }

// AIDisclosure is the sentence the Kubernetes AI policy requires in the
// description of a PR prepared with AI help.
const AIDisclosure = "This PR was written in part with the assistance of generative AI: AI tools helped edit the text of the post. I reviewed every change, I understand all of the content, and I will answer the reviews myself."

// Summary is the paragraph that tells what the post is about: the given
// summary, or the body's first paragraph.
func Summary(in Input, b Bundle) string {
	if s := strings.TrimSpace(in.Summary); s != "" {
		return strings.Join(strings.Fields(s), " ")
	}
	var para []string
	for _, l := range scan(b.Body) {
		t := strings.TrimSpace(l.Text)
		lvl, _ := heading(l.Text)
		if !l.prose() || lvl > 0 || strings.HasPrefix(t, "{{") {
			if len(para) > 0 {
				break
			}
			continue
		}
		if t == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, t)
	}
	return strings.Join(para, " ")
}

// PRBody is the description of the submission PR by the repository's
// template (rule 35).
func PRBody(in Input, b Bundle) string {
	var s strings.Builder
	s.WriteString("### Description\n\n")
	fmt.Fprintf(&s, "This PR adds a new blog post, %q, for the %s.\n\n", b.Title, blogName(b.Blog))
	if sum := Summary(in, b); sum != "" {
		s.WriteString(sum + "\n\n")
	}
	s.WriteString("The post is marked `draft: true` and has no publication date; the date goes in a separate PR once the blog team agrees on it.\n\n")
	if in.PitchURL != "" {
		fmt.Fprintf(&s, "Slack pitch: %s\n\n", in.PitchURL)
	}
	s.WriteString("The article is original and has not been published elsewhere.\n\n")
	s.WriteString(AIDisclosure + "\n\n")
	s.WriteString("### Issue\n\nThere is no issue for this post.\n")
	return s.String()
}

func blogName(b Blog) string {
	if b == BlogContributor {
		return "Kubernetes contributor blog"
	}
	return "Kubernetes blog"
}

var aiDisclosed = regexp.MustCompile(`(?i)(generative ai|assistance of ai|ai tools?|ai-assisted|large language model|llm)`)

// CheckPR checks the PR title and body, edited or not (rules 34 and 35).
func CheckPR(title, body string) []Finding {
	var fs []Finding
	if n := runeLen(strings.TrimSpace(title)); n == 0 || n > PRTitleMax {
		fs = append(fs, Finding{Code: "pr_title", Rule: 34, Level: LevelError,
			Message: fmt.Sprintf("The PR title has %d characters; it needs 1 to %d.", n, PRTitleMax)})
	}
	need := []struct{ code, text, msg string }{
		{"pr_description", "### Description", "The PR body follows the template: a \"### Description\" heading."},
		{"pr_issue", "### Issue", "The PR body follows the template: an \"### Issue\" heading."},
		{"pr_draft", "draft: true", "Say that the post is marked draft: true and has no publication date."},
		{"pr_original", "not been published elsewhere", "Say that the article is original and has not been published elsewhere."},
	}
	for _, n := range need {
		if !strings.Contains(body, n.text) {
			fs = append(fs, Finding{Code: n.code, Rule: 35, Level: LevelError, Message: n.msg})
		}
	}
	if !aiDisclosed.MatchString(body) {
		fs = append(fs, Finding{Code: "pr_ai_disclosure", Rule: 35, Level: LevelError,
			Message: "The Kubernetes AI policy requires a sentence in the PR description saying that generative AI helped prepare it."})
	}
	return fs
}

// Pitch is the draft message for the blog's Slack channel (rule 38), for
// the owner to post himself.
func Pitch(in Input, b Bundle) string {
	channel, _ := b.Blog.SlackChannel()
	var s strings.Builder
	fmt.Fprintf(&s, "Hi %s team! I would like to pitch a post for the %s: \"%s\".\n\n", channel, blogName(b.Blog), b.Title)
	if sum := Summary(in, b); sum != "" {
		s.WriteString(sum + "\n\n")
	}
	if in.DraftURL != "" {
		fmt.Fprintf(&s, "The draft is here, open for comments: %s\n\n", in.DraftURL)
	} else {
		s.WriteString("The draft is ready, and I can share it as a Google Doc or HackMD.\n\n")
	}
	s.WriteString("The article is original and has not been published anywhere else. AI tools helped me edit the text, and I wrote and checked all of it myself. ")
	s.WriteString("I have signed the CNCF CLA, and I am happy to work with a writing buddy and to review another author's post in return.\n")
	return s.String()
}

// ChecklistItem is a step the owner does himself before and after the
// submission (section 7.6); the tool shows it and cannot check it.
type ChecklistItem struct {
	Rule int    `json:"rule"`
	Text string `json:"text"`
}

// Checklist returns the owner's steps for the blog.
func Checklist(blog Blog) []ChecklistItem {
	channel, _ := blog.SlackChannel()
	repo := blog.Repository()
	return []ChecklistItem{
		{37, "Sign the CNCF CLA through EasyCLA with the same email as the commit."},
		{38, "Post the pitch in " + channel + " and save the link to the thread for the PR."},
		{39, "Share the draft as a Google Doc or HackMD with the writing buddy and the editor."},
		{40, "Build the preview with make container-serve in " + repo + " and open the post at /blog/<YYYY>/<MM>/<DD>/<slug>/."},
		{41, "After the PR is open, wait for the EasyCLA and deploy/netlify checks and note the Netlify preview link."},
		{42, "Expect up to four weeks of review and answer the reviewers yourself."},
		{43, "After the merge, agree the date with the editors; the schedule PR then sets it."},
	}
}
