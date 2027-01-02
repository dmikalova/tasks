//go:build !devsignin

package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestNoTestSignIn proves that the shipped build does not serve /dev/sign-in:
// the path falls to the closed page, which sends a visitor to the login
// service and sets no cookie. Only the build with the tag devsignin has the
// route (devsignin_test.go).
func TestNoTestSignIn(t *testing.T) {
	h := New(Options{})

	for _, as := range []string{"", "?as=roles", "?as=admin&next=/tasks/1"} {
		r := httptest.NewRequest(http.MethodGet, "http://localhost:8080/dev/sign-in"+as, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if c := w.Result().Cookies(); len(c) > 0 {
			t.Errorf("GET /dev/sign-in%s set the cookies %v", as, c)
		}

		if w.Code == http.StatusOK || (w.Code == http.StatusSeeOther &&
			w.Header().Get("Location") == "/") {
			t.Errorf("GET /dev/sign-in%s = %d, want the closed page", as, w.Code)
		}
	}
}
