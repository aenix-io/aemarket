package mcptools

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
)

// addContentSection adds the Content section's article tools: the owner's Claude
// edits, translates and answers comments through them, and works the task
// queue the editor's buttons fill. There is no publish or approve tool:
// publishing is the owner's action. Design: docs/design/content.md.
func addContentSection(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "content_articles", Description: "List the articles of the Content section, newest change first: title, stage (idea, draft, review, agent, ready, published), language versions with the hash of each, the project, the publications, the people and companies each is written for, the open comments and the active Claude task (who has the article). Filters: stage, project, for (a person's or a company's id), q (a title substring)."}, t.contentArticles)
	mcp.AddTool(s, &mcp.Tool{Name: "content_get", Description: "One article: every language version's Markdown with its hash (pass that hash to content_put), the readiness findings of each version (images without alt text, headings and titles a destination does not take, the owner's forbidden words; findings to weigh, not fixes to apply blindly), the comments on fragments, the pictures, the publications and the tasks. lang narrows the texts to one version."}, t.contentGet)
	mcp.AddTool(s, &mcp.Tool{Name: "content_put", Description: "Save one language version of an article whole (Markdown, as the owner writes it). hash is the hash content_get gave for that version, or empty for a new version; when the text changed since (the owner edits in parallel), the save is refused with textChanged: read the article again and redo the edit on the new text, never overwrite his. session names your Claude session; the save is recorded as claude:<session>, so the owner sees it as a separate change and can undo it. The OpenNet news item is the version opennet."}, t.contentPut)
	mcp.AddTool(s, &mcp.Tool{Name: "content_comment", Description: "Leave a comment on a fragment of an article's version: quote is the exact fragment, text the remark."}, t.contentComment)
	mcp.AddTool(s, &mcp.Tool{Name: "content_resolve", Description: "Close comments of an article (ids; all open and sent ones when empty) with a note of how each was resolved, or what the owner should know about it."}, t.contentResolve)
	mcp.AddTool(s, &mcp.Tool{Name: "content_tasks", Description: "The Claude task queue of the Content section, oldest first: status queued, taken, done, cancelled or all (default: queued and taken), optionally of one article. Each task names its article, kind (comments, translate, draft, opennet, announce, variants, video_meta) and who took it. Take one with content_take before working on it."}, t.contentTasks)
	mcp.AddTool(s, &mcp.Tool{Name: "content_take", Description: "Take a queued task: the first one to take it wins, a taken task is refused. Returns the task's full text (body): what to do, in the owner's words. While it is taken, the article's stage is agent and the editor shows who has it (session)."}, t.contentTake)
	mcp.AddTool(s, &mcp.Tool{Name: "content_done", Description: "Close a task with a short note of what was done; the note is the answer the owner reads. Comments the task carried that were not resolved with content_resolve are open again."}, t.contentDone)
}

type contentArticlesIn struct {
	service.ArticleFilter
}

func (t *tools) contentArticles(ctx context.Context, _ *mcp.CallToolRequest, in contentArticlesIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	list, err := t.svc.ContentArticles(in.ArticleFilter)
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"articles": list}, nil
}

type contentGetIn struct {
	ArticleID string `json:"article_id"`
	Lang      string `json:"lang,omitempty" jsonschema:"one version (ru, en, opennet…); empty for all"`
}

func (t *tools) contentGet(ctx context.Context, _ *mcp.CallToolRequest, in contentGetIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	v, err := t.svc.ContentArticle(in.ArticleID, true)
	if err != nil {
		return nil, nil, err
	}
	if in.Lang != "" {
		for l := range v.Texts {
			if l != in.Lang {
				delete(v.Texts, l)
			}
		}
	}
	return nil, v, nil
}

// claudeActor is who a write through MCP is recorded as: Claude, by its
// session when it names one.
func claudeActor(login, session string) string {
	session = strings.Join(strings.Fields(session), "-")
	if session == "" {
		session = login
	}
	return "claude:" + session
}

type contentPutIn struct {
	ArticleID string `json:"article_id"`
	Lang      string `json:"lang"`
	Text      string `json:"text"`
	Hash      string `json:"hash" jsonschema:"the hash of the version this edit started from (content_get); empty for a new version"`
	Session   string `json:"session,omitempty" jsonschema:"your Claude session or agent name, for the record"`
}

func (t *tools) contentPut(ctx context.Context, _ *mcp.CallToolRequest, in contentPutIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.PutArticleText(claudeActor(v.Login, in.Session), in.ArticleID, in.Lang, in.Text, in.Hash)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

type contentCommentIn struct {
	ArticleID string `json:"article_id"`
	service.CommentInput
	Session string `json:"session,omitempty"`
}

func (t *tools) contentComment(ctx context.Context, _ *mcp.CallToolRequest, in contentCommentIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	c, err := t.svc.AddArticleComment(claudeActor(v.Login, in.Session), in.ArticleID, in.CommentInput)
	if err != nil {
		return nil, nil, err
	}
	return nil, c, nil
}

type contentResolveIn struct {
	ArticleID string   `json:"article_id"`
	IDs       []string `json:"ids,omitempty" jsonschema:"the comments' ids; empty closes all open and sent ones"`
	Note      string   `json:"note,omitempty"`
	Session   string   `json:"session,omitempty"`
}

func (t *tools) contentResolve(ctx context.Context, _ *mcp.CallToolRequest, in contentResolveIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	n, err := t.svc.ResolveArticleComments(claudeActor(v.Login, in.Session), in.ArticleID, in.IDs, in.Note)
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]int{"resolved": n}, nil
}

type contentTasksIn struct {
	Status    string `json:"status,omitempty" jsonschema:"queued, taken, done, cancelled or all; empty for queued and taken"`
	ArticleID string `json:"article_id,omitempty"`
}

func (t *tools) contentTasks(ctx context.Context, _ *mcp.CallToolRequest, in contentTasksIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	list, err := t.svc.ContentTasks(in.Status, in.ArticleID)
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"tasks": list}, nil
}

type contentTakeIn struct {
	TaskID  string `json:"task_id"`
	Session string `json:"session,omitempty" jsonschema:"your Claude session or agent name: the editor shows it as who has the article"`
}

func (t *tools) contentTake(ctx context.Context, _ *mcp.CallToolRequest, in contentTakeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	session := strings.TrimSpace(in.Session)
	if session == "" {
		session = "claude"
	}
	task, err := t.svc.TakeContentTask(v.Login, in.TaskID, session, "mcp")
	if err != nil {
		return nil, nil, err
	}
	return nil, task, nil
}

type contentDoneIn struct {
	TaskID string `json:"task_id"`
	Note   string `json:"note"`
}

func (t *tools) contentDone(ctx context.Context, _ *mcp.CallToolRequest, in contentDoneIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	task, err := t.svc.DoneContentTask(v.Login, in.TaskID, in.Note)
	if err != nil {
		return nil, nil, err
	}
	return nil, task, nil
}
