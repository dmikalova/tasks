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

func TestParseEntry(t *testing.T) {
	for in, want := range map[string]Entry{
		"T-12": {Number: 12}, "12": {Number: 12}, "I-3": {Initiative: true, Number: 3},
		"i-3": {Initiative: true, Number: 3}, "I-0": {Initiative: true}, "x": {}, "": {},
	} {
		got, ok := ParseEntry(in)
		if got != want || ok != (want.Number > 0) {
			t.Errorf("ParseEntry(%q) is %+v, %v", in, got, ok)
		}
	}
}

func TestTiers(t *testing.T) {
	for in, want := range map[string]int{"A": 1, "b": 2, "Y": 25, "reserve": 0, "Reserve": 0} {
		if n, ok := ParseTier(in); !ok || n != want {
			t.Errorf("ParseTier(%q) is %d, %v", in, n, ok)
		}
	}

	for _, in := range []string{"", "Z", "AB", "1", "none"} {
		if _, ok := ParseTier(in); ok {
			t.Errorf("ParseTier(%q) is ok", in)
		}
	}

	if TierName(1) != "A" || TierName(25) != "Y" || TierName(0) != "Reserve" {
		t.Error("TierName gives the wrong letters")
	}

	if got := TierNames(2); len(got) != 3 || got[0] != "A" || got[2] != "Reserve" {
		t.Errorf("TierNames(2) is %v", got)
	}

	if TierRank(Reserve) <= TierRank(MaxTiers) || TierRank(1) >= TierRank(2) {
		t.Error("the Reserve does not sort last")
	}
}

func TestPatchKeepsAbsentAndNullApart(t *testing.T) {
	var p Patch
	if err := json.Unmarshal([]byte(`{"tier":null,"title":"x"}`), &p); err != nil {
		t.Fatal(err)
	}

	if p.Tier != Null[string]() || p.Title != Some("x") || p.Body.Set {
		t.Errorf("the patch is %+v", p)
	}

	raw, err := json.Marshal(p)
	if err != nil || string(raw) != `{"title":"x","tier":null}` {
		t.Errorf("the JSON is %s, %v", raw, err)
	}
}

func TestResolveTier(t *testing.T) {
	if set, tier, err := ResolveTier(Opt[string]{}); set || tier != nil || err != nil {
		t.Errorf("an absent tier is %v %v %v", set, tier, err)
	}

	for _, o := range []Opt[string]{Null[string](), Some("none")} {
		if set, tier, err := ResolveTier(o); !set || tier != nil || err != nil {
			t.Errorf("%+v clears the tier: %v %v %v", o, set, tier, err)
		}
	}

	if _, tier, err := ResolveTier(Some("c")); err != nil || tier == nil || *tier != 3 {
		t.Errorf("c is %v, %v", tier, err)
	}

	if _, _, err := ResolveTier(Some("Z")); err == nil {
		t.Error("Z is a tier")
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

func TestANewTaskHasOnePlace(t *testing.T) {
	for name, n := range map[string]NewTask{
		"none":            {Title: "x"},
		"project, docket": {Title: "x", Project: "a", Docket: "Code"},
		"parent, project": {Title: "x", Parent: "T-1", Project: "a"},
		"bad parent":      {Title: "x", Parent: "I-1"},
		"bad tier":        {Title: "x", Project: "a", Tier: "Z"},
		"bad initiative":  {Title: "x", Project: "a", Initiative: "T-1"},
	} {
		if n.Validate() == nil {
			t.Errorf("%s is valid", name)
		}
	}

	for name, n := range map[string]NewTask{
		"project": {Title: "x", Project: "a"},
		"docket":  {Title: "x", Docket: "Life", Tier: "reserve"},
		"parent":  {Title: "x", Parent: "T-1", Initiative: "I-2"},
	} {
		if err := n.Validate(); err != nil {
			t.Errorf("%s is not valid: %v", name, err)
		}
	}
}

func TestAPatchPlacesOnceAndOrdersOnce(t *testing.T) {
	bad := []Patch{
		{Before: Some("T-1"), After: Some("T-2")},
		{Before: Some("x")},
		{Before: Null[string]()},
		{Project: Some("a"), Docket: Some("Life")},
		{Parent: Some("T-1"), Project: Some("a")},
		{Tier: Some("Z")},
		{Initiative: Some("T-3")},
	}
	for i, p := range bad {
		if p.Validate() == nil {
			t.Errorf("the patch %d is valid: %+v", i, p)
		}
	}

	good := Patch{
		Project: Null[string](),
		Docket:  Some("Life"),
		Tier:    Some("none"),
		Before:  Some("I-4"),
	}
	if err := good.Validate(); err != nil {
		t.Error(err)
	}
}
