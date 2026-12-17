package server

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/service"
)

// pipedriveHook takes Pipedrive's deal webhooks (v2 change, or v1 updated)
// to learn a handed-over deal's stage. The route is guarded by the webhook's
// HTTP basic auth (AEMARKET_PIPEDRIVE_WEBHOOK_USER and _PASSWORD) and is off
// without them.
func (s *Server) pipedriveHook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.HookPassword == "" {
		api.WriteProblem(w, http.StatusNotFound, "unknownRoute", "Pipedrive webhooks are not switched on")
		return
	}
	user, pass, ok := r.BasicAuth()
	if !ok || subtle.ConstantTimeCompare([]byte(user), []byte(s.cfg.HookUser)) != 1 ||
		subtle.ConstantTimeCompare([]byte(pass), []byte(s.cfg.HookPassword)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="aemarket"`)
		api.WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "the webhook's credentials do not match")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		api.WriteProblem(w, http.StatusBadRequest, "badBody", "the body could not be read")
		return
	}
	changed, err := s.svc.PipedriveWebhook(raw)
	if err != nil {
		if e, ok := service.AsError(err); ok {
			api.WriteProblemDebug(w, e.Status, e.Code, e.Detail, e.Debug)
			return
		}
		s.cfg.Logger.Warn("pipedrive webhook", "err", err)
		api.WriteProblem(w, http.StatusInternalServerError, "internal", "the change could not be recorded")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"changed": changed})
}

// backupHook takes the backup job's report (aemarket-ops/backup.sh): a
// good backup sets the backup's age in the status, a failure notifies the
// admins. The route is guarded by a bearer token, AEMARKET_OPS_TOKEN, and
// is off without it.
func (s *Server) backupHook(w http.ResponseWriter, r *http.Request) {
	token := s.svc.Ops.Token
	if token == "" {
		api.WriteProblem(w, http.StatusNotFound, "unknownRoute", "backup reports are not switched on (AEMARKET_OPS_TOKEN)")
		return
	}
	scheme, got, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(token)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="aemarket"`)
		api.WriteProblem(w, http.StatusUnauthorized, "notAuthenticated", "the token does not match AEMARKET_OPS_TOKEN")
		return
	}
	var in service.BackupReport
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		api.WriteProblem(w, http.StatusBadRequest, "badBody", "the body is not a JSON backup report")
		return
	}
	if err := s.svc.ReportBackup(in); err != nil {
		if e, ok := service.AsError(err); ok {
			api.WriteProblem(w, e.Status, e.Code, e.Detail)
			return
		}
		s.cfg.Logger.Warn("backup report", "err", err)
		api.WriteProblem(w, http.StatusInternalServerError, "internal", "the report could not be recorded")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"recorded": true})
}
