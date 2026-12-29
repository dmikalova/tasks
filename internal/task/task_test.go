package task

import (
	"encoding/json"
	"testing"
)

func TestParseID(t *testing.T) {
	for in, want := range map[string]int64{
		"T-12": 12, "t-12": 12, "12": 12, "12\n": 12, "T-0": 0, "T--1": 0, "-1": 0, "+1": 0, "T-+1": 0, "": 0,
		"T-": 0, "x": 0, "99999999999999999999": 0,
	} {
		if n, ok := ParseID(in); n != want || ok != (want > 0) {
			t.Errorf("ParseID(%q) is %d, %v", in, n, ok)
		}
	}
}

func TestPatchKeepsAbsentAndNullApart(t *testing.T) {
	var p ItemPatch
	if err := json.Unmarshal([]byte(`{"milestone":null,"title":"x"}`), &p); err != nil {
		t.Fatal(err)
	}

	if p.Milestone != Null[int]() || p.Title != Some("x") || p.Body.Set {
		t.Errorf("the patch is %+v", p)
	}

	raw, err := json.Marshal(p)
	if err != nil || string(raw) != `{"title":"x","milestone":null}` {
		t.Errorf("the JSON is %s, %v", raw, err)
	}
}

func TestCheckPath(t *testing.T) {
	for path, ok := range map[string]bool{
		"den": true, "keyforge/amasser": true, "a/b-2/c": true,
		"": false, "/den": false, "den/": false, "a//b": false, "Den": false, "a_b": false, "-a": false,
		"a/../b": false, "den\n": false,
	} {
		if err := CheckPath(path); (err == nil) != ok {
			t.Errorf("CheckPath(%q) is %v", path, err)
		}
	}
}
