package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// node is one project of the tree.
type node struct {
	id       int64
	parentID *int64
	slug     string
	name     string
	desc     string
	priority int
	// visibility is the value of the project itself.
	visibility string
	archivedAt bool

	path string
	// private and archived also count the projects above.
	private  bool
	archived bool
	// hides is true if the viewer does not see every project below.
	hides bool
}

// project returns the node in the form of the API.
func (n *node) project() task.Project {
	v := task.Agents
	if n.private {
		v = task.Private
	}

	return task.Project{
		Path:        n.path,
		Name:        n.name,
		Description: n.desc,
		Priority:    n.priority,
		Visibility:  v,
		Archived:    n.archived,
	}
}

// tree holds the projects that one viewer sees, and no others.
type tree struct {
	byPath map[string]*node
	byID   map[int64]*node
}

func loadTree(ctx context.Context, tx pgx.Tx, v task.Viewer) (*tree, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, parent_id, slug, name, description, priority, visibility, archived_at IS NOT NULL
		FROM tasks.projects WHERE owner = $1`, v.Account)
	if err != nil {
		return nil, fmt.Errorf("read the projects: %w", err)
	}

	nodes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*node, error) {
		var n node

		err := row.Scan(
			&n.id,
			&n.parentID,
			&n.slug,
			&n.name,
			&n.desc,
			&n.priority,
			&n.visibility,
			&n.archivedAt,
		)

		return &n, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the projects: %w", err)
	}

	return newTree(nodes, v), nil
}

func newTree(nodes []*node, v task.Viewer) *tree {
	children := map[int64][]*node{}
	for _, n := range nodes {
		children[deref(n.parentID)] = append(children[deref(n.parentID)], n)
	}

	t := &tree{byPath: map[string]*node{}, byID: map[int64]*node{}}

	var add func(above *node)

	// hides is set on the way up, after the projects below are known.
	add = func(above *node) {
		for _, n := range children[above.id] {
			n.path = strings.TrimPrefix(above.path+"/"+n.slug, "/")
			n.private = above.private || n.visibility == task.Private
			n.archived = above.archived || n.archivedAt

			if n.private && v.Role != task.Owner {
				above.hides = true

				continue
			}

			t.byPath[n.path], t.byID[n.id] = n, n
			add(n)
			above.hides = above.hides || n.hides
		}
	}
	add(&node{})

	return t
}

// deref returns 0 for nil. No row has the ID 0.
func deref(id *int64) int64 {
	if id == nil {
		return 0
	}

	return *id
}

// find returns the project at path, or the same error for a project that
// does not exist and one that the viewer must not see.
func (t *tree) find(path string) (*node, error) {
	n, ok := t.byPath[path]
	if !ok {
		return nil, task.NoProject(path)
	}

	return n, nil
}

// archivedAt returns the highest project at or above path that is archived
// itself, or nil.
func (t *tree) archivedAt(path string) *node {
	for i, r := range path + "/" {
		if r != '/' {
			continue
		}

		if n := t.byPath[path[:i]]; n != nil && n.archivedAt {
			return n
		}
	}

	return nil
}

// byVisibility returns the private projects and the ones that agents see.
func (t *tree) byVisibility() (private, visible []int64) {
	private, visible = []int64{}, []int64{}

	for id, n := range t.byID {
		if n.private {
			private = append(private, id)
		} else {
			visible = append(visible, id)
		}
	}

	return private, visible
}

// all returns the visible projects by path.
func (t *tree) all() []*node {
	out := make([]*node, 0, len(t.byPath))
	for _, n := range t.byPath {
		out = append(out, n)
	}

	slices.SortFunc(out, func(a, b *node) int { return cmp.Compare(a.path, b.path) })

	return out
}

// ids returns every visible project.
func (t *tree) ids() []int64 {
	out := make([]int64, 0, len(t.byID))
	for id := range t.byID {
		out = append(out, id)
	}

	return out
}

// scope returns the projects at and below path. An empty path is every
// project that is not archived.
func (t *tree) scope(path string) ([]int64, error) {
	var root *node

	if path != "" {
		n, err := t.find(path)
		if err != nil {
			return nil, err
		}

		root = n
	}

	out := []int64{}

	for _, n := range t.byPath {
		if n.within(root) {
			out = append(out, n.id)
		}
	}

	return out, nil
}

// within reports whether a list of root shows the project. An archived
// project shows only below an archived root.
func (n *node) within(root *node) bool {
	if root == nil {
		return !n.archived
	}

	if n != root && !strings.HasPrefix(n.path, root.path+"/") {
		return false
	}

	return !n.archived || root.archived
}

// split returns the path of the project above, or "", and the last slug.
func split(path string) (string, string) {
	i := strings.LastIndexByte(path, '/')
	if i < 0 {
		return "", path
	}

	return path[:i], path[i+1:]
}
