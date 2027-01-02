package store

import (
	"slices"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

// seedOld writes a row of the first model with plain SQL: no docket, no tier
// and no order.
func (f *fixture) seedOld(
	project string,
	title string,
	milestone *int,
	itemPriority int,
	parent *int64,
) int64 {
	f.t.Helper()

	var number int64

	err := f.pool.QueryRow(f.t.Context(), `
		INSERT INTO tasks.items (project_id, title, owner, milestone, priority, parent, status, source)
		SELECT p.id, $2, $3, $4::int, $5, $6::bigint, 'ready', 'user'
		FROM tasks.projects p WHERE p.owner = $3 AND p.slug = $1
		RETURNING number`, project, title, f.user.Account, milestone, itemPriority, parent).Scan(&number)
	if err != nil {
		f.t.Fatal(err)
	}

	return number
}

func TestMigrationMovesTheFirstModel(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	acct := f.user.Account

	// The fixture made a project and the default dockets. Take them away, so
	// the account is an account of the first model.
	for _, q := range []string{
		`DELETE FROM tasks.projects WHERE owner = $1`,
		`DELETE FROM tasks.dockets WHERE owner = $1`,
	} {
		if _, err := f.pool.Exec(ctx, q, acct); err != nil {
			t.Fatal(err)
		}
	}

	forgetMigration(t, f)

	for slug, priority := range map[string]int{"high": 1, "low": 4} {
		_, err := f.pool.Exec(ctx, `
			INSERT INTO tasks.projects (slug, name, owner, priority) VALUES ($1, $1, $2, $3)`,
			slug, acct, priority)
		if err != nil {
			t.Fatal(err)
		}
	}

	two, five := 2, 5
	inLow := f.seedOld("low", "low, no milestone", nil, 1, nil)
	second := f.seedOld("high", "high, milestone 2", &two, 2, nil)
	first := f.seedOld("high", "high, milestone 5", &five, 1, nil)
	sub := f.seedOld("high", "sub of the second", &two, 3, &second)

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	ds, err := f.Dockets(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, d := range ds {
		names = append(names, d.Name)
	}

	expect(t, "the dockets", names, []string{"Code", "Life", "Work"})

	// Code has a tier for the highest milestone. The others have three.
	if len(ds[0].Tiers) != 6 || len(ds[1].Tiers) != 4 {
		t.Errorf("the tiers are %v and %v", ds[0].Tiers, ds[1].Tiers)
	}

	tier := func(number int64) (string, string) {
		d := f.detailAs(f.user, number)
		own := "none"

		if d.Tier != nil {
			own = *d.Tier
		}

		return own, d.EffectiveTier
	}

	for _, c := range []struct {
		number  int64
		own, in string
	}{
		{first, "E", "E"}, {second, "B", "B"},
		// A subtask keeps no tier of its own. It follows its top task.
		{sub, "none", "B"},
		// No milestone: the Reserve.
		{inLow, "none", "Reserve"},
	} {
		if own, eff := tier(c.number); own != c.own || eff != c.in {
			t.Errorf(
				"%s has the tier %s and %s, want %s and %s",
				task.ID(c.number),
				own,
				eff,
				c.own,
				c.in,
			)
		}
	}

	ps, err := f.Projects(ctx, f.user, false)
	if err != nil || len(ps) != 2 || ps[0].Docket != "Code" || ps[1].Docket != "Code" {
		t.Errorf("the projects are %+v, %v", ps, err)
	}

	// The old order gives the first order: project priority, then task
	// priority, then number. Here it is also the order of the entries.
	var ords []int64

	for _, n := range []int64{first, second, sub, inLow} {
		var ord float64
		if err := f.pool.QueryRow(ctx, `SELECT ord FROM tasks.items WHERE number = $1`, n).
			Scan(&ord); err != nil {
			t.Fatal(err)
		}

		ords = append(ords, int64(ord))
	}

	if !slices.Equal(ords, []int64{1, 2, 3, 4}) {
		t.Errorf("the orders are %v", ords)
	}

	// A second run changes nothing, and keeps what the user set after the
	// first one.
	f.edit2(f.user, inLow, task.Patch{Tier: task.Some("a"), Before: task.Some(task.ID(first))})
	f.edit2(f.user, first, task.Patch{Tier: task.Null[string]()})

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if own, _ := tier(inLow); own != "A" {
		t.Errorf("the second run set the tier to %s", own)
	}

	if own, _ := tier(first); own != "none" {
		t.Errorf("the second run brought back the milestone: tier %s", own)
	}

	got := f.listed(f.user, task.Filter{})
	expect(
		t,
		"the order after the second run",
		got,
		[]string{
			"low, no milestone",
			"high, milestone 2",
			"sub of the second",
			"high, milestone 5",
		},
	)
}

// forgetMigration lets the test run the move from the first model, which the
// server runs one time.
func forgetMigration(t *testing.T, f *fixture) {
	t.Helper()

	if _, err := f.pool.Exec(t.Context(), `DELETE FROM tasks.migrations`); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) ownTier(number int64) string {
	f.t.Helper()

	if d := f.detailAs(f.user, number); d.Tier != nil {
		return *d.Tier
	}

	return "none"
}

func (f *fixture) ordOf(number int64) string {
	f.t.Helper()

	var ord string
	if err := f.pool.QueryRow(f.t.Context(), `SELECT ord::text FROM tasks.items WHERE number = $1`, number).
		Scan(&ord); err != nil {
		f.t.Fatal(err)
	}

	return ord
}

// TestTheBackfillRunsOnce: the order 0 and a task without a tier are what
// normal use makes, so they do not mean "not migrated".
func TestTheBackfillRunsOnce(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	forgetMigration(t, f)

	three := 3
	cleared := f.seedOld(f.top, "a cleared tier", &three, 1, nil)
	other := f.seedOld(f.top, "the second", &three, 2, nil)

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if own := f.ownTier(cleared); own != "C" || f.ordOf(cleared) == "0" {
		t.Fatalf("the first run left tier %s and order %s", own, f.ordOf(cleared))
	}

	// The user clears the tier, and an edit leaves an order of 0.
	if _, err := f.pool.Exec(ctx, `UPDATE tasks.items SET tier = NULL, ord = 0 WHERE number = $1`,
		cleared); err != nil {
		t.Fatal(err)
	}

	before := f.ordOf(other)

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if own := f.ownTier(
		cleared,
	); own != "none" || f.ordOf(cleared) != "0" ||
		f.ordOf(other) != before {
		t.Errorf(
			"the second run changed: tier %s, orders %s and %s",
			own,
			f.ordOf(cleared),
			f.ordOf(other),
		)
	}

	var marks int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM tasks.migrations WHERE name = 'model-v1'`).
		Scan(&marks); err != nil || marks != 1 {
		t.Errorf("the marker has %d rows, %v", marks, err)
	}
}

// TestAProjectWithoutADocketIsFixedAtEachStart: the old revision can add a
// project after the marker. The next start gives it a docket, and a task in
// it does not fail.
func TestAProjectWithoutADocketIsFixedAtEachStart(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := f.pool.Exec(ctx, `UPDATE tasks.projects SET docket_id = NULL WHERE owner = $1`,
		f.user.Account); err != nil {
		t.Fatal(err)
	}

	// Before the next start, a task in the project and a change of it work.
	it := f.add(task.NewTask{Project: f.top})
	if _, err := f.EditTask(
		ctx,
		f.user,
		it.Number,
		task.Patch{Title: task.Some("changed")},
	); err != nil {
		t.Fatalf("a project without a docket gives: %v", err)
	}

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM tasks.projects
		WHERE owner = $1 AND docket_id IS NULL`, f.user.Account).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d projects have no docket, %v", n, err)
	}
}

// TestARenamedDocketIsNotMadeAgain: an owner with a docket gets no default
// ones in the move, as in ensureDockets.
func TestARenamedDocketIsNotMadeAgain(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	forgetMigration(t, f)

	for _, q := range []string{
		`UPDATE tasks.dockets SET name = 'Home' WHERE owner = $1 AND name = 'Code'`,
		`DELETE FROM tasks.dockets WHERE owner = $1 AND name <> 'Home'`,
	} {
		if _, err := f.pool.Exec(ctx, q, f.user.Account); err != nil {
			t.Fatal(err)
		}
	}

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var names []string

	rows, err := f.pool.Query(
		ctx,
		`SELECT name FROM tasks.dockets WHERE owner = $1`,
		f.user.Account,
	)
	if err != nil {
		t.Fatal(err)
	}

	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}

		names = append(names, n)
	}

	if !slices.Equal(names, []string{"Home"}) {
		t.Errorf("the dockets are %v", names)
	}
}
