package server

import (
	"github.com/nixys/nxs-anomaly/internal/authz"
	"github.com/nixys/nxs-anomaly/internal/utils"
	"net/http"
)

func (srv *Server) handleDTMF(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if r.ParseForm() != nil || r.PostForm.Get("digit") != "1" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ticket := r.PostForm.Get("ticket")
	n, ok := srv.eng.CallRecipient(r.Context(), ticket)
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	user, err := srv.store.GetItem(r.Context(), "users", n.UserID())
	if err != nil || user == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	actor := userActor(user, authz.ParseRole(utils.StrVal(user, "role")))
	if !actor.Can(authz.ActionRespond) || srv.applyTeamScope(r.Context(), &actor) != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if _, err = srv.eng.AcknowledgeCall(authz.NewContext(r.Context(), actor), n, ticket); err != nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusOK)
}
