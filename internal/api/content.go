package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/content"
)

// The Content section's REST routes (docs/design/content.md, "REST"):
// articles, their versions, comments, pictures and history, and the Claude
// task queue. view reads, edit writes.

// ContentPrefix is where the Content section's routes live.
const ContentPrefix = Prefix + "/content/"

// IsContentUpload reports the request that uploads an article's picture,
// which takes a larger body than the rest.
func IsContentUpload(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, ContentPrefix+"articles/") && strings.HasSuffix(r.URL.Path, "/images")
}

func (h *Handler) registerContent(mux *http.ServeMux) {
	h.registerArticleRoutes(mux)
	h.registerArticleWorkRoutes(mux)
	h.registerArticleImageRoutes(mux)
	h.registerTaskQueueRoutes(mux)
}

// registerArticleRoutes serves the articles and their language versions.
func (h *Handler) registerArticleRoutes(mux *http.ServeMux) {
	read, write := h.read, h.write
	art := Prefix + "/content/articles"

	mux.HandleFunc("GET "+art, read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		list, err := h.svc.ContentArticles(service.ArticleFilter{Stage: q.Get("stage"), Project: q.Get("project"), For: q.Get("for"), Q: q.Get("q")})
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("POST "+art, write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ArticleInput
		if decode(w, r, &in) {
			a, err := h.svc.CreateArticle(v.Login, in)
			reply(w, http.StatusCreated, a, err)
		}
	}))
	mux.HandleFunc("GET "+art+"/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		a, err := h.svc.ContentArticle(r.PathValue("id"), r.URL.Query().Get("text") != "0")
		reply(w, http.StatusOK, a, err)
	}))
	mux.HandleFunc("PATCH "+art+"/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ArticlePatch
		if decode(w, r, &in) {
			a, err := h.svc.UpdateArticle(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, a, err)
		}
	}))
	mux.HandleFunc("DELETE "+art+"/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteArticle(v.Login, r.PathValue("id")))
	}))

	// the language versions
	mux.HandleFunc("PUT "+art+"/{id}/texts/{lang}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Text string `json:"text"`
			Base string `json:"base"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.PutArticleText(v.Login, r.PathValue("id"), r.PathValue("lang"), in.Text, in.Base)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("DELETE "+art+"/{id}/texts/{lang}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteArticleText(v.Login, r.PathValue("id"), r.PathValue("lang"), r.URL.Query().Get("base")))
	}))
	mux.HandleFunc("GET "+art+"/{id}/texts/{lang}/history", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		hist, err := h.svc.ArticleHistory(r.PathValue("id"), r.PathValue("lang"), limit)
		reply(w, http.StatusOK, hist, err)
	}))
	mux.HandleFunc("GET "+art+"/{id}/texts/{lang}/history/{commit}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		text, err := h.svc.ArticleVersionText(r.PathValue("id"), r.PathValue("lang"), r.PathValue("commit"))
		reply(w, http.StatusOK, map[string]string{"text": text, "hash": content.Hash(text)}, err)
	}))
}

// registerArticleWorkRoutes serves the comments, publications and tasks of
// an article.
func (h *Handler) registerArticleWorkRoutes(mux *http.ServeMux) {
	write := h.write
	art := Prefix + "/content/articles"

	// comments
	mux.HandleFunc("POST "+art+"/{id}/comments", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.CommentInput
		if decode(w, r, &in) {
			c, err := h.svc.AddArticleComment(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusCreated, c, err)
		}
	}))
	mux.HandleFunc("DELETE "+art+"/{id}/comments/{cid}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteArticleComment(v.Login, r.PathValue("id"), r.PathValue("cid")))
	}))
	mux.HandleFunc("POST "+art+"/{id}/resolve", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			IDs  []string `json:"ids"`
			Note string   `json:"note"`
		}
		if decode(w, r, &in) {
			n, err := h.svc.ResolveArticleComments(v.Login, r.PathValue("id"), in.IDs, in.Note)
			reply(w, http.StatusOK, map[string]int{"resolved": n}, err)
		}
	}))
	mux.HandleFunc("POST "+art+"/{id}/publications", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.PublicationInput
		if decode(w, r, &in) {
			a, err := h.svc.SetArticlePublication(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, a, err)
		}
	}))

	// tasks of one article
	mux.HandleFunc("POST "+art+"/{id}/tasks", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in content.TaskInput
		if decode(w, r, &in) {
			t, err := h.svc.CreateContentTask(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusCreated, t, err)
		}
	}))
}

// registerArticleImageRoutes serves the pictures of an article.
func (h *Handler) registerArticleImageRoutes(mux *http.ServeMux) {
	read, write := h.read, h.write
	art := Prefix + "/content/articles"

	// pictures
	mux.HandleFunc("POST "+art+"/{id}/images", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		r.Body = http.MaxBytesReader(w, r.Body, service.MaxImageSize+1<<20)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				WriteProblem(w, http.StatusRequestEntityTooLarge, "tooLarge", "a picture is at most 20 MB")
				return
			}
			if spoolFailed(err) {
				slog.Error("an upload could not be spooled to the temporary directory (AEMARKET_TMP)", "err", err)
				WriteProblem(w, http.StatusServiceUnavailable, "uploadNotStored", "the server could not keep the upload while receiving it: nothing was saved; try again, and if it repeats an admin should check the files volume")
				return
			}
			WriteProblem(w, http.StatusBadRequest, "badForm", "the body is not a multipart form with a picture: "+err.Error())
			return
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		file, _, err := r.FormFile("file")
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "badForm", "the form has no file field")
			return
		}
		defer func() { _ = file.Close() }()
		name, im, err := h.svc.AddArticleImage(v.Login, r.PathValue("id"), r.FormValue("name"), r.FormValue("alt"), file)
		reply(w, http.StatusCreated, map[string]any{"name": name, "image": im}, err)
	}))
	// A picture is addressed by its name in the path, or by ?name= on
	// /image: names that climb out of the article's folder (../img/a.png,
	// as the owner's older articles share pictures) do not survive a path.
	imageName := func(r *http.Request) string {
		if n := r.PathValue("name"); n != "" {
			return n
		}
		return r.URL.Query().Get("name")
	}
	getImage := read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		im, rd, err := h.svc.OpenArticleImage(r.PathValue("id"), imageName(r))
		if err != nil {
			writeErr(w, err)
			return
		}
		defer func() { _ = rd.Close() }()
		hd := w.Header()
		hd.Set("Content-Type", im.Type)
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		hd.Set("Cache-Control", "private, max-age=60")
		hd.Set("ETag", `"`+im.SHA256+`"`)
		http.ServeContent(w, r, "", time.Time{}, rd)
	})
	mux.HandleFunc("GET "+art+"/{id}/images/{name...}", getImage)
	mux.HandleFunc("GET "+art+"/{id}/image", getImage)
	setAlt := write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Alt string `json:"alt"`
		}
		if decode(w, r, &in) {
			im, err := h.svc.SetArticleImageAlt(v.Login, r.PathValue("id"), imageName(r), in.Alt)
			reply(w, http.StatusOK, im, err)
		}
	})
	mux.HandleFunc("PATCH "+art+"/{id}/images/{name...}", setAlt)
	mux.HandleFunc("PATCH "+art+"/{id}/image", setAlt)
}

// registerTaskQueueRoutes serves the Claude task queue.
func (h *Handler) registerTaskQueueRoutes(mux *http.ServeMux) {
	read, write := h.read, h.write

	// the Claude task queue
	tasks := Prefix + "/content/tasks"
	mux.HandleFunc("GET "+tasks, read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		list, err := h.svc.ContentTasks(r.URL.Query().Get("status"), r.URL.Query().Get("article"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("GET "+tasks+"/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		t, err := h.svc.ContentTask(r.PathValue("id"))
		reply(w, http.StatusOK, t, err)
	}))
	taskMove := func(name string, run func(v Visitor, id string, in taskMoveInput) (service.ContentTaskView, error)) {
		mux.HandleFunc("POST "+tasks+"/{id}/"+name, write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
			var in taskMoveInput
			if decode(w, r, &in) {
				t, err := run(v, r.PathValue("id"), in)
				reply(w, http.StatusOK, t, err)
			}
		}))
	}
	taskMove("take", func(v Visitor, id string, in taskMoveInput) (service.ContentTaskView, error) {
		return h.svc.TakeContentTask(v.Login, id, in.Session, in.Via)
	})
	taskMove("release", func(v Visitor, id string, _ taskMoveInput) (service.ContentTaskView, error) {
		return h.svc.ReleaseContentTask(v.Login, id)
	})
	taskMove("done", func(v Visitor, id string, in taskMoveInput) (service.ContentTaskView, error) {
		return h.svc.DoneContentTask(v.Login, id, in.Note)
	})
	taskMove("cancel", func(v Visitor, id string, in taskMoveInput) (service.ContentTaskView, error) {
		return h.svc.CancelContentTask(v.Login, id, in.Note)
	})
}

// taskMoveInput is the body of a task's take, release, done or cancel.
type taskMoveInput struct {
	Session string `json:"session,omitempty"`
	Via     string `json:"via,omitempty"`
	Note    string `json:"note,omitempty"`
}
