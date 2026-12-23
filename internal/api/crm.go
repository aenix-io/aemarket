package api

import (
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The CRM's REST routes; docs/design/crm.md, "REST", lists them.

// MaxUploadBody is the largest request body POST /api/files takes: the
// largest file and room for the form around it.
const MaxUploadBody = service.MaxFileSize + 1<<20

// admin admits a visitor who may administer the sales repository.
func (h *Handler) admin(fn route) http.HandlerFunc {
	return h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if !v.CanAdmin {
			WriteProblem(w, http.StatusForbidden, "adminRequired", "admin access required")
			return
		}
		fn(w, r, v)
	})
}

func (h *Handler) registerCRM(mux Router) {
	h.registerCRMConfig(mux)
	h.registerDeals(mux)
	h.registerActivities(mux)
	h.registerTasks(mux)
	h.registerMailTemplates(mux)
	h.registerFiles(mux)
	h.registerForms(mux)
	h.registerConferences(mux)
	h.registerCampaigns(mux)
	h.registerCompliance(mux)
	h.registerMail(mux)
	h.registerAccounts(mux)
	h.registerViews(mux)
	h.registerSearch(mux)
}

func (h *Handler) registerCRMConfig(mux Router) {
	read, write, admin := h.read, h.write, h.admin

	mux.HandleFunc("GET "+Prefix+"/crm", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.CRM())
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/pipelines", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.PipelineInput
		if decode(w, r, &in) {
			p, err := h.svc.CreatePipeline(v.Login, in)
			reply(w, http.StatusCreated, p, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/pipelines/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.PipelineInput
		if decode(w, r, &in) {
			p, err := h.svc.UpdatePipeline(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/pipelines/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeletePipeline(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/pipelines/{id}/stages", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			service.StageInput
			Position *int `json:"position,omitempty"`
		}
		if decode(w, r, &in) {
			pos := -1
			if in.Position != nil {
				pos = *in.Position
			}
			st, err := h.svc.AddStage(v.Login, r.PathValue("id"), in.StageInput, pos)
			reply(w, http.StatusCreated, st, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/pipelines/{id}/stages/{stage}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.StageInput
		if decode(w, r, &in) {
			st, err := h.svc.UpdateStage(v.Login, r.PathValue("id"), r.PathValue("stage"), in)
			reply(w, http.StatusOK, st, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/pipelines/{id}/stages/{stage}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteStage(v.Login, r.PathValue("id"), r.PathValue("stage")))
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/targets", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in map[string]model.CRMTarget
		if decode(w, r, &in) {
			st, err := h.svc.SetCRMTargets(v.Login, in)
			reply(w, http.StatusOK, st.CRMTargets, err)
		}
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/lists", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.Lists
		if decode(w, r, &in) {
			l, err := h.svc.PutLists(v.Login, in)
			reply(w, http.StatusOK, l, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/fields/{entity}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.FieldInput
		if decode(w, r, &in) {
			f, err := h.svc.CreateField(v.Login, r.PathValue("entity"), in)
			reply(w, http.StatusCreated, f, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/fields/{entity}/{key}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.FieldInput
		if decode(w, r, &in) {
			f, err := h.svc.UpdateField(v.Login, r.PathValue("entity"), r.PathValue("key"), in)
			reply(w, http.StatusOK, f, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/fields/{entity}/{key}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteField(v.Login, r.PathValue("entity"), r.PathValue("key")))
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/layouts/{entity}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.Layout
		if decode(w, r, &in) {
			if in.Entity == "" {
				in.Entity = model.FieldEntity(r.PathValue("entity"))
			}
			if string(in.Entity) != r.PathValue("entity") {
				WriteProblem(w, http.StatusBadRequest, "invalid", "the layout's entity is the one in the path")
				return
			}
			l, err := h.svc.PutLayout(v.Login, in)
			reply(w, http.StatusOK, l, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/values/{entity}/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Fields      map[string]any `json:"fields"`
			BaseVersion string         `json:"base_version"`
		}
		if decode(w, r, &in) {
			vals, ver, err := h.svc.SetFieldsAt(v.Login, r.PathValue("entity"), r.PathValue("id"), service.BaseVersion(r.Header.Get("If-Match"), in.BaseVersion), in.Fields)
			reply(w, http.StatusOK, map[string]any{"fields": vals, "version": ver}, err)
		}
	}))
}

func (h *Handler) registerDeals(mux Router) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/crm/deals", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		list, err := h.svc.Deals(service.DealFilter{Status: q.Get("status"), PipelineID: q.Get("pipeline_id"), StageID: q.Get("stage_id"),
			Owner: q.Get("owner"), CompanyID: q.Get("company_id"), PersonID: q.Get("person_id"), Query: q.Get("q"),
			Stale: q.Get("stale") != "", Due: q.Get("due") != "", Proposals: q.Get("proposals") != "", Limit: limit, IDs: service.SplitList(q["ids"])})
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/deals/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		x, err := h.svc.Deal(r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/deals/{id}/record", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		x, err := h.svc.DealRecord(r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deals", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.DealInput
		if decode(w, r, &in) {
			x, err := h.svc.CreateDeal(v.Login, in)
			reply(w, http.StatusCreated, x, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/deals/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.DealInput
		if decode(w, r, &in) {
			in.BaseVersion = service.BaseVersion(r.Header.Get("If-Match"), in.BaseVersion)
			x, err := h.svc.UpdateDeal(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/deals/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteDeal(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deals/{id}/move", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.DealMoveInput
		if decode(w, r, &in) {
			x, err := h.svc.MoveDeal(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deals/{id}/win", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.WinDeal(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deals/{id}/lose", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.LoseInput
		if decode(w, r, &in) {
			x, err := h.svc.LoseDeal(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deals/{id}/reopen", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.ReopenDeal(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/deals/{id}/convert", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			PipelineID string `json:"pipeline_id"`
			StageID    string `json:"stage_id"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.ConvertLead(v.Login, r.PathValue("id"), in.PipelineID, in.StageID)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/companies/{id}/deal", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.HandoverInput
		if decode(w, r, &in) {
			x, err := h.svc.CreateCompanyDeal(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusCreated, x, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/timeline", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		q := r.URL.Query()
		tl, err := h.svc.Timeline(v, q.Get("company_id"), q.Get("person_id"), q.Get("deal_id"))
		reply(w, http.StatusOK, tl, err)
	}))
}

func (h *Handler) registerActivities(mux Router) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/crm/reminders", read(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Reminders(v.Login))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/activities", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ActivityInput
		if decode(w, r, &in) {
			a, err := h.svc.CreateActivity(v.Login, in)
			reply(w, http.StatusCreated, a, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/activities/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ActivityInput
		if decode(w, r, &in) {
			in.BaseVersion = service.BaseVersion(r.Header.Get("If-Match"), in.BaseVersion)
			a, err := h.svc.UpdateActivity(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, a, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/activities/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteActivity(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/activities/{id}/complete", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		in := struct {
			Done *bool  `json:"done"`
			Note string `json:"note"`
		}{}
		if decode(w, r, &in) {
			done := in.Done == nil || *in.Done
			a, err := h.svc.CompleteActivity(v.Login, r.PathValue("id"), done, in.Note)
			reply(w, http.StatusOK, a, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/activities/{id}/reminded", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		a, err := h.svc.MarkReminded(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, a, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/notes", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.NoteInput
		if decode(w, r, &in) {
			n, err := h.svc.CreateNote(v.Login, in)
			reply(w, http.StatusCreated, n, err)
		}
	}))
	mux.HandleFunc("PATCH "+Prefix+"/crm/notes/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.NoteInput
		if decode(w, r, &in) {
			in.BaseVersion = service.BaseVersion(r.Header.Get("If-Match"), in.BaseVersion)
			n, err := h.svc.UpdateNote(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, n, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/notes/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteNote(v.Login, r.PathValue("id")))
	}))
}

// inlineTypes are the file types a browser may show in place: raster
// images only, nothing that runs or renders markup.
var inlineTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// spoolFailed reports a multipart parse that failed on the server's side:
// a part larger than the memory limit is written to the temporary
// directory, and a directory that cannot be written (a read-only root, a
// full volume) is not the client's fault.
func spoolFailed(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe)
}

func (h *Handler) registerFiles(mux Router) {
	read, write := h.read, h.write

	mux.HandleFunc("POST "+Prefix+"/files", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBody)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				WriteProblem(w, http.StatusRequestEntityTooLarge, "tooLarge", "a file is at most 50 MB")
				return
			}
			if spoolFailed(err) {
				slog.Error("an upload could not be spooled to the temporary directory (AEMARKET_TMP)", "err", err)
				WriteProblem(w, http.StatusServiceUnavailable, "uploadNotStored", "the server could not keep the upload while receiving it: nothing was saved; try again, and if it repeats an admin should check the files volume")
				return
			}
			WriteProblem(w, http.StatusBadRequest, "badForm", "the body is not a multipart form with a file: "+err.Error())
			return
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "badForm", "the form has no file field")
			return
		}
		defer func() { _ = file.Close() }()
		var people []string
		for _, p := range r.MultipartForm.Value["person_ids"] {
			people = append(people, strings.Split(p, ",")...)
		}
		people = append(people, r.MultipartForm.Value["person_id"]...)
		links := service.FileLinks{DealID: r.FormValue("deal_id"), CompanyID: r.FormValue("company_id"), PersonIDs: people}
		f, err := h.svc.UploadFile(v.Login, hdr.Filename, file, links)
		reply(w, http.StatusCreated, f, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/files/{id}", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		f, rd, err := h.svc.OpenFile(v, r.PathValue("id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		defer func() { _ = rd.Close() }()
		typ := f.Type
		if mt, _, err := mime.ParseMediaType(typ); err != nil || typ == "" {
			typ = "application/octet-stream"
		} else {
			typ = mt
		}
		disposition := "attachment"
		if inlineTypes[typ] && r.URL.Query().Get("download") == "" {
			disposition = "inline"
		}
		hd := w.Header()
		hd.Set("Content-Type", typ)
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		hd.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
		hd.Set("Cache-Control", "private, max-age=3600")
		hd.Set("ETag", `"`+f.SHA256+`"`)
		at, _ := time.Parse(time.RFC3339, f.At)
		http.ServeContent(w, r, "", at, rd)
	}))
	mux.HandleFunc("DELETE "+Prefix+"/files/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteFile(v, r.PathValue("id")))
	}))
}
