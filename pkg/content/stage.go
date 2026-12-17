package content

import "slices"

// EffectiveStage is the stage an article shows: agent while one of its
// tasks is taken, published once it is out somewhere, else the stage set
// by hand, else what its texts say (no text: an idea; comments: under
// review; otherwise a draft).
func EffectiveStage(a Article, tasks []Task) Stage {
	if TakenTask(a.ID, tasks) != nil {
		return StageAgent
	}
	if len(a.Publications) > 0 {
		return StagePublished
	}
	if a.Stage.Valid() && a.Stage != StageAgent && a.Stage != StagePublished {
		return a.Stage
	}
	if a.Stage == StagePublished {
		return StagePublished
	}
	hasText := false
	for _, l := range a.Langs {
		if l != LangOpenNet && a.Texts[l] != "" {
			hasText = true
		}
	}
	switch {
	case !hasText:
		return StageIdea
	case len(a.Comments) > 0:
		return StageReview
	}
	return StageDraft
}

// TakenTask is the article's task that someone is working on, if any.
func TakenTask(articleID string, tasks []Task) *Task {
	for i := range tasks {
		if tasks[i].ArticleID == articleID && tasks[i].Status == TaskTaken {
			return &tasks[i]
		}
	}
	return nil
}

// ActiveTask is the article's queued or taken task, if any: an article has
// at most one at a time, as in the dashboard.
func ActiveTask(articleID string, tasks []Task) *Task {
	if t := TakenTask(articleID, tasks); t != nil {
		return t
	}
	for i := range tasks {
		if tasks[i].ArticleID == articleID && tasks[i].Status == TaskQueued {
			return &tasks[i]
		}
	}
	return nil
}

// MarkSent marks the comments a task covers as sent.
func MarkSent(cs []Comment, ids []string) []Comment {
	out := slices.Clone(cs)
	for i := range out {
		if slices.Contains(ids, out[i].ID) && out[i].Status == CommentOpen {
			out[i].Status = CommentSent
		}
	}
	return out
}

// Resolve closes comments (all open and sent ones when ids is empty) with a
// note of how, by whom and when. It returns the comments and how many it
// closed or answered.
func Resolve(cs []Comment, ids []string, note, by, at string) ([]Comment, int) {
	out := slices.Clone(cs)
	n := 0
	for i := range out {
		c := &out[i]
		if len(ids) > 0 && !slices.Contains(ids, c.ID) {
			continue
		}
		if len(ids) == 0 && c.Status == CommentDone {
			continue
		}
		c.Status = CommentDone
		if note != "" {
			c.Reply = note
		}
		c.ResolvedBy, c.ResolvedAt = by, at
		n++
	}
	return out, n
}

// Reopen returns comments sent with a cancelled task to open.
func Reopen(cs []Comment, ids []string) []Comment {
	out := slices.Clone(cs)
	for i := range out {
		if slices.Contains(ids, out[i].ID) && out[i].Status == CommentSent {
			out[i].Status = CommentOpen
		}
	}
	return out
}
