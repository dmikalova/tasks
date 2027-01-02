package store

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// touch checks that the viewer sees the task, and sets its change time.
func (w work) touch(ctx context.Context, number int64) error {
	tag, err := w.Exec(ctx, `
		UPDATE tasks.items i SET updated_at = now()
		WHERE i.number = $1 AND `+w.seen("i", "$2", "$3"), number, w.tree.ids(), w.viewer.Account)
	if err != nil {
		return fmt.Errorf("find the task: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return task.NoTask(number)
	}

	return nil
}

// AddNote adds a note. The author is the viewer.
func (s *Store) AddNote(
	ctx context.Context,
	v task.Viewer,
	number int64,
	req task.NewNote,
) (task.Note, error) {
	out := task.Note{Author: string(v.Role), Kind: req.Kind, Body: req.Body}

	if err := req.Validate(); err != nil {
		return out, err
	}

	if out.Kind == "" {
		out.Kind = task.NoteKind
	}

	err := s.write(ctx, v, func(w work) error {
		if err := w.touch(ctx, number); err != nil {
			return err
		}

		err := w.QueryRow(ctx, `
			INSERT INTO tasks.item_notes (item, author, kind, body)
			VALUES ($1, $2, $3, $4) RETURNING created_at`,
			number, out.Author, out.Kind, out.Body).Scan(&out.CreatedAt)
		if err != nil {
			return fmt.Errorf("add the note: %w", err)
		}

		return nil
	})

	return out, err
}

func (w work) notes(ctx context.Context, number int64, out *[]task.Note) error {
	rows, err := w.Query(ctx, `
		SELECT author, kind, body, created_at FROM tasks.item_notes
		WHERE item = $1 ORDER BY id`, number)

	if err != nil {
		return fmt.Errorf("read the notes: %w", err)
	}

	*out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (task.Note, error) {
		var n task.Note

		err := row.Scan(&n.Author, &n.Kind, &n.Body, &n.CreatedAt)

		return n, err
	})
	if err != nil {
		return fmt.Errorf("read the notes: %w", err)
	}

	return nil
}

// AddRef adds a ref, and reports whether it is new. A ref with the same kind,
// repo and ref only gets the new URL.
func (s *Store) AddRef(
	ctx context.Context,
	v task.Viewer,
	number int64,
	req task.NewRef,
) (task.Ref, bool, error) {
	req = req.Normalize()
	out := task.Ref{Kind: req.Kind, Repo: req.Repo, Ref: req.Ref}

	if err := req.Validate(); err != nil {
		return out, false, err
	}

	var added bool

	err := s.write(ctx, v, func(w work) error {
		if err := w.touch(ctx, number); err != nil {
			return err
		}

		// xmax is 0 only for a row that this statement inserted.
		err := w.QueryRow(ctx, `
			INSERT INTO tasks.item_refs AS r (item, kind, repo, ref, url)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (item, kind, repo, ref) DO UPDATE
				SET url = COALESCE(NULLIF(EXCLUDED.url, ''), r.url)
			RETURNING url, created_at, xmax = 0`,
			number, req.Kind, req.Repo, req.Ref, req.URL).Scan(&out.URL, &out.CreatedAt, &added)
		if err != nil {
			return fmt.Errorf("add the ref: %w", err)
		}

		return nil
	})

	return out, added, err
}

func (w work) refs(ctx context.Context, number int64, out *[]task.Ref) error {
	rows, err := w.Query(ctx, `
		SELECT kind, repo, ref, url, created_at FROM tasks.item_refs
		WHERE item = $1 ORDER BY id`, number)

	if err != nil {
		return fmt.Errorf("read the refs: %w", err)
	}

	*out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (task.Ref, error) {
		var r task.Ref

		err := row.Scan(&r.Kind, &r.Repo, &r.Ref, &r.URL, &r.CreatedAt)

		return r, err
	})
	if err != nil {
		return fmt.Errorf("read the refs: %w", err)
	}

	return nil
}

// PutCost sets the total of a thread and a model, and returns the totals of
// the task.
func (s *Store) PutCost(
	ctx context.Context,
	v task.Viewer,
	number int64,
	c task.Cost,
) (task.Costs, error) {
	var out task.Costs

	if err := c.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		if err := w.touch(ctx, number); err != nil {
			return err
		}

		_, err := w.Exec(ctx, `
			INSERT INTO tasks.item_costs
				(item, thread, provider, model, input_tokens, output_tokens, cached_tokens, usd)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric)
			ON CONFLICT (item, thread, provider, model) DO UPDATE SET
				input_tokens  = EXCLUDED.input_tokens,
				output_tokens = EXCLUDED.output_tokens,
				cached_tokens = EXCLUDED.cached_tokens,
				usd           = EXCLUDED.usd,
				updated_at    = now()`,
			number, c.Thread, c.Provider, c.Model, c.Input, c.Output, c.Cached, c.USD)
		if err != nil {
			return fmt.Errorf("write the cost: %w", err)
		}

		return w.costs(ctx, number, &out)
	})

	return out, err
}

func (w work) costs(ctx context.Context, number int64, out *task.Costs) error {
	rows, err := w.Query(ctx, `
		SELECT provider, model, count(*), sum(input_tokens)::bigint, sum(output_tokens)::bigint,
		       sum(cached_tokens)::bigint, sum(usd)::float8
		FROM tasks.item_costs WHERE item = $1
		GROUP BY provider, model ORDER BY sum(usd) DESC, provider, model`, number)

	if err != nil {
		return fmt.Errorf("read the costs: %w", err)
	}

	out.Models, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (task.ModelCost, error) {
		var m task.ModelCost

		err := row.Scan(&m.Provider, &m.Model, &m.Threads, &m.Input, &m.Output, &m.Cached, &m.USD)

		return m, err
	})
	if err != nil {
		return fmt.Errorf("read the costs: %w", err)
	}

	for _, m := range out.Models {
		out.USD += m.USD
	}

	// The column has six decimals. A sum of floats can have more.
	out.USD = math.Round(out.USD*1e6) / 1e6

	return nil
}

// Block makes blocker block the task, and returns the task.
func (s *Store) Block(
	ctx context.Context,
	v task.Viewer,
	number, blocker int64,
) (task.Task, error) {
	return s.link(ctx, v, number, blocker, func(w work, blocked, by trow) error {
		if err := w.mayBlock(ctx, blocked, by); err != nil {
			return err
		}

		_, err := w.Exec(ctx, `
			INSERT INTO tasks.item_blockers (item, blocker) VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, number, blocker)

		return err
	})
}

// Unblock removes a blocker, and returns the task.
func (s *Store) Unblock(
	ctx context.Context,
	v task.Viewer,
	number, blocker int64,
) (task.Task, error) {
	return s.link(ctx, v, number, blocker, func(w work, _, _ trow) error {
		_, err := w.Exec(ctx,
			`DELETE FROM tasks.item_blockers WHERE item = $1 AND blocker = $2`, number, blocker)

		return err
	})
}

// link runs change on two tasks that the viewer sees.
func (s *Store) link(
	ctx context.Context,
	v task.Viewer,
	number, blocker int64,
	change func(w work, blocked, by trow) error,
) (task.Task, error) {
	var out task.Task

	err := s.write(ctx, v, func(w work) error {
		blocked, err := w.task(ctx, number)
		if err != nil {
			return err
		}

		by, err := w.task(ctx, blocker)
		if err != nil {
			return err
		}

		if err := change(w, blocked, by); err != nil {
			return err
		}

		if err := w.touch(ctx, number); err != nil {
			return err
		}

		r, err := w.task(ctx, number)
		out = r.Task

		return err
	})

	return out, err
}

// hiddenFromAgents reports whether agents do not see the task: it is in a
// private project, or it has no project and the user wrote it.
func (w work) hiddenFromAgents(t trow) bool {
	if t.projectID == nil {
		return t.Source != task.SourceAgent
	}

	return w.tree.byID[*t.projectID].private
}

// mayBlock refuses a blocker that would make a cycle, one that is above the
// task, or one that an agent cannot see on a task that it can.
func (w work) mayBlock(ctx context.Context, blocked, by trow) error {
	if blocked.Number == by.Number {
		return &task.Error{
			Kind:    task.Invalid,
			Message: blocked.ID + " cannot block itself",
			Hint:    "Give another task with --by",
		}
	}

	var above bool

	err := w.QueryRow(ctx, `
		WITH RECURSIVE up(number) AS (
			SELECT $1::bigint
			UNION
			SELECT t.parent FROM tasks.items t JOIN up ON t.number = up.number
			WHERE t.parent IS NOT NULL
		)
		SELECT EXISTS (SELECT FROM up WHERE number = $2::bigint)`,
		blocked.Number, by.Number).Scan(&above)
	if err != nil {
		return fmt.Errorf("read the parents: %w", err)
	}

	if above {
		return parentBlocks(blocked.ID, by.ID)
	}

	if w.hiddenFromAgents(by) && !w.hiddenFromAgents(blocked) {
		return &task.Error{
			Kind:    task.Invalid,
			Message: "the private task " + by.ID + " cannot block " + blocked.ID + ", which agents see",
			Hint:    "Agents would not see the blocker. Set the task to waiting: tasks edit " + blocked.ID + " --status waiting",
		}
	}

	var cycle bool

	err = w.QueryRow(ctx, `
		WITH RECURSIVE up(number) AS (
			SELECT $1::bigint
			UNION
			SELECT b.blocker FROM up
			JOIN tasks.item_blockers b ON b.item = up.number
			JOIN tasks.items x ON x.number = b.blocker AND `+w.seen("x", "$3", "$4")+`
		)
		SELECT EXISTS (SELECT FROM up WHERE number = $2::bigint)`,
		by.Number, blocked.Number, w.tree.ids(), w.viewer.Account).Scan(&cycle)
	if err != nil {
		return fmt.Errorf("look for a cycle: %w", err)
	}

	if cycle {
		return &task.Error{
			Kind:    task.Conflict,
			Message: blocked.ID + " already blocks " + by.ID + ", so this would make a cycle",
			Hint:    "Read the blockers with: tasks show " + by.ID,
		}
	}

	return nil
}
