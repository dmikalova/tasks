package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/dmikalova/login/idtoken"
)

// accountDataTimeout bounds one export or delete.
const accountDataTimeout = 20 * time.Second

// accountDataSite names this site in the data export of the login service.
const accountDataSite = "tasks.mklv.tech"

// userID is the form of an account ID of the login service.
var userID = regexp.MustCompile(`^[0-9a-zA-Z-]{1,64}$`)

// AccountDataVerifier returns the check of the calls of the login service to
// the account data endpoints. The token must be for this site and name a
// service account of callers. No callers turns every call away.
func AccountDataVerifier(callers []string) *idtoken.Verifier {
	return &idtoken.Verifier{Audience: origin, Allowed: callers}
}

// accountDataRoutes are the endpoints that the login service calls when a
// person exports or deletes their account (login ADR 0004). They are outside
// the API and the pages: only a Google ID token of the login service opens
// them.
func (s *server) accountDataRoutes(mux *http.ServeMux) {
	mux.Handle("GET /internal/users/{id}/export", s.loginOnly(s.exportUser))
	mux.Handle("DELETE /internal/users/{id}", s.loginOnly(s.deleteUser))
}

func (s *server) loginOnly(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		caller, err := s.accountData.Check(r.Context(), r)

		switch {
		case errors.Is(err, idtoken.ErrNotAllowed):
			s.log.Warn("account data: the caller is not allowed", "caller", caller)
			http.Error(w, "the caller is not allowed", http.StatusForbidden)

			return
		case err != nil:
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "a Google ID token is needed", http.StatusUnauthorized)

			return
		}

		if !userID.MatchString(r.PathValue("id")) {
			http.Error(w, "not a valid user ID", http.StatusBadRequest)

			return
		}

		h(w, r)
	})
}

func (s *server) exportUser(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), accountDataTimeout)
	defer cancel()

	data, err := s.store.Export(ctx, r.PathValue("id"))
	if err != nil {
		s.log.Error("account data: export", "error", err)
		http.Error(w, "the export failed", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"site": accountDataSite, "data": data})
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), accountDataTimeout)
	defer cancel()

	if err := s.store.DeleteAccount(ctx, r.PathValue("id")); err != nil {
		s.log.Error("account data: delete", "error", err)
		http.Error(w, "the delete failed", http.StatusInternalServerError)

		return
	}

	s.log.Info("account data: deleted the data of an account")
	w.WriteHeader(http.StatusNoContent)
}
