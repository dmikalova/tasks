package server

import (
	"net/http"
	"testing"
)

// TestASecondAccountSeesNothing: the rows of u1 do not exist for u2, with any
// route and any scope.
func TestASecondAccountSeesNothing(t *testing.T) {
	s := newSite(t)
	id := s.add(ownerToken, s.top, "mine")
	other := secondToken
	otherAgent := signed("u2", "tasks:agents")

	for _, token := range []string{other, otherAgent} {
		s.refused(token, "GET /api/items/"+id, "", http.StatusNotFound)
		s.refused(token, "PATCH /api/items/"+id, `{"title":"x"}`, http.StatusNotFound)
		s.refused(token, "POST /api/items/"+id+"/notes", `{"body":"x"}`, http.StatusNotFound)
		s.refused(
			token,
			"POST /api/items",
			`{"project":"`+s.top+`","title":"x"}`,
			http.StatusNotFound,
		)

		if total := s.must(token, "GET /api/items?q=mine", "").Total; total != 0 {
			t.Errorf("the second account sees %d items", total)
		}
	}

	// The same path is free for the second account.
	s.must(other, "POST /api/projects", `{"path":"`+s.top+`"}`)
	s.refused(ownerToken, "POST /api/projects", `{"path":"`+s.top+`"}`, http.StatusConflict)
}

func TestTheClaimNeedsAToken(t *testing.T) {
	s := newSite(t)
	s.refused("", "POST /api/claim", "", http.StatusUnauthorized)
	s.must(signed("u-claim-empty", "tasks"), "POST /api/claim", "")
}
