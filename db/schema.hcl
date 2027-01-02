// The projects, items and their history. CI applies this schema with Atlas
// before each deploy. The model is in docs/adr/0001.
schema "tasks" {}

// A tree of projects. The address of a project is the slugs from the top,
// such as "keyforge/amasser".
table "projects" {
  schema = schema.tasks

  column "id" {
    type = bigint
    null = false
    identity {
      generated = ALWAYS
    }
  }

  // The account of the login service that owns the row (docs/adr/0002). NULL only
  // for a row that nobody has claimed yet.
  column "owner" {
    type = text
    null = true
  }

  column "parent_id" {
    type = bigint
    null = true
  }

  column "slug" {
    type = text
    null = false
  }

  column "name" {
    type = text
    null = false
  }

  column "description" {
    type    = text
    null    = false
    default = ""
  }

  // 1 is the highest.
  column "priority" {
    type    = smallint
    null    = false
    default = 3
  }

  // private hides the project and every project below it from the agent
  // token (docs/adr/0002).
  column "visibility" {
    type    = text
    null    = false
    default = "private"
  }

  column "archived_at" {
    type = timestamptz
    null = true
  }

  column "created_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  column "updated_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  primary_key {
    columns = [column.id]
  }

  foreign_key "projects_parent_fk" {
    columns     = [column.parent_id]
    ref_columns = [column.id]
    on_delete   = RESTRICT
  }

  index "projects_parent_slug" {
    unique  = true
    columns = [column.parent_id, column.slug]
  }

  // A NULL parent is never equal to another, so the top level has its own
  // index.
  index "projects_top_slug" {
    unique  = true
    columns = [column.owner, column.slug]
    where   = "parent_id IS NULL"
  }

  check "projects_slug_check" {
    expr = "slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'"
  }

  check "projects_priority_check" {
    expr = "priority BETWEEN 1 AND 4"
  }

  check "projects_visibility_check" {
    expr = "visibility IN ('private', 'agents')"
  }

  check "projects_parent_check" {
    expr = "parent_id <> id"
  }
}

// The text of a milestone. An item names its milestone by number, so a
// milestone without a text has no row.
table "milestones" {
  schema = schema.tasks

  column "project_id" {
    type = bigint
    null = false
  }

  column "number" {
    type = integer
    null = false
  }

  column "title" {
    type    = text
    null    = false
    default = ""
  }

  column "description" {
    type    = text
    null    = false
    default = ""
  }

  column "updated_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  primary_key {
    columns = [column.project_id, column.number]
  }

  foreign_key "milestones_project_fk" {
    columns     = [column.project_id]
    ref_columns = [table.projects.column.id]
    on_delete   = CASCADE
  }

  check "milestones_number_check" {
    expr = "number > 0"
  }
}

// One piece of work. People see the number as T-12.
table "items" {
  schema = schema.tasks

  column "number" {
    type = bigint
    null = false
    identity {
      generated = ALWAYS
    }
  }

  column "project_id" {
    type = bigint
    null = false
  }

  column "title" {
    type = text
    null = false
  }

  // The account that owns the item, as on its project.
  column "owner" {
    type = text
    null = true
  }

  column "body" {
    type    = text
    null    = false
    default = ""
  }

  // The item that this one is a subtask of. The store keeps the project and the
  // milestone of a subtask equal to those of its parent.
  column "parent" {
    type = bigint
    null = true
  }

  // NULL is the backlog.
  column "milestone" {
    type = integer
    null = true
  }

  column "status" {
    type    = text
    null    = false
    default = "idea"
  }

  // 1 is the highest.
  column "priority" {
    type    = smallint
    null    = false
    default = 3
  }

  column "source" {
    type = text
    null = false
  }

  column "created_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  column "updated_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  // The first time that the item was active.
  column "started_at" {
    type = timestamptz
    null = true
  }

  column "closed_at" {
    type = timestamptz
    null = true
  }

  primary_key {
    columns = [column.number]
  }

  foreign_key "items_project_fk" {
    columns     = [column.project_id]
    ref_columns = [table.projects.column.id]
    on_delete   = RESTRICT
  }

  foreign_key "items_parent_fk" {
    columns     = [column.parent]
    ref_columns = [column.number]
    on_delete   = RESTRICT
  }

  index "items_parent" {
    columns = [column.parent]
  }

  check "items_parent_check" {
    expr = "parent <> number"
  }

  index "items_project_status" {
    columns = [column.project_id, column.status]
  }

  check "items_title_check" {
    expr = "title <> ''"
  }

  check "items_milestone_check" {
    expr = "milestone > 0"
  }

  check "items_status_check" {
    expr = "status IN ('idea', 'ready', 'active', 'waiting', 'in_review', 'done', 'dropped')"
  }

  check "items_priority_check" {
    expr = "priority BETWEEN 1 AND 4"
  }

  check "items_source_check" {
    expr = "source IN ('user', 'agent', 'system')"
  }

  check "items_closed_check" {
    expr = "(status IN ('done', 'dropped')) = (closed_at IS NOT NULL)"
  }
}

// blocker must be done or dropped before item can start.
table "item_blockers" {
  schema = schema.tasks

  column "item" {
    type = bigint
    null = false
  }

  column "blocker" {
    type = bigint
    null = false
  }

  column "created_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  primary_key {
    columns = [column.item, column.blocker]
  }

  foreign_key "item_blockers_item_fk" {
    columns     = [column.item]
    ref_columns = [table.items.column.number]
    on_delete   = CASCADE
  }

  foreign_key "item_blockers_blocker_fk" {
    columns     = [column.blocker]
    ref_columns = [table.items.column.number]
    on_delete   = CASCADE
  }

  index "item_blockers_blocker" {
    columns = [column.blocker]
  }

  check "item_blockers_self_check" {
    expr = "item <> blocker"
  }
}

// Append only: the service never updates or deletes a note.
table "item_notes" {
  schema = schema.tasks

  column "id" {
    type = bigint
    null = false
    identity {
      generated = ALWAYS
    }
  }

  column "item" {
    type = bigint
    null = false
  }

  // The token that wrote the note: user is the owner token.
  column "author" {
    type = text
    null = false
  }

  column "kind" {
    type    = text
    null    = false
    default = "note"
  }

  column "body" {
    type = text
    null = false
  }

  column "created_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  primary_key {
    columns = [column.id]
  }

  foreign_key "item_notes_item_fk" {
    columns     = [column.item]
    ref_columns = [table.items.column.number]
    on_delete   = RESTRICT
  }

  index "item_notes_item" {
    columns = [column.item]
  }

  check "item_notes_author_check" {
    expr = "author IN ('user', 'agent')"
  }

  check "item_notes_kind_check" {
    expr = "kind IN ('note', 'spec', 'result')"
  }

  check "item_notes_body_check" {
    expr = "body <> ''"
  }
}

// The commits, pull requests, deploys, threads and pages of an item.
table "item_refs" {
  schema = schema.tasks

  column "id" {
    type = bigint
    null = false
    identity {
      generated = ALWAYS
    }
  }

  column "item" {
    type = bigint
    null = false
  }

  column "kind" {
    type = text
    null = false
  }

  column "repo" {
    type    = text
    null    = false
    default = ""
  }

  column "ref" {
    type = text
    null = false
  }

  column "url" {
    type    = text
    null    = false
    default = ""
  }

  column "created_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  primary_key {
    columns = [column.id]
  }

  foreign_key "item_refs_item_fk" {
    columns     = [column.item]
    ref_columns = [table.items.column.number]
    on_delete   = CASCADE
  }

  index "item_refs_unique" {
    unique  = true
    columns = [column.item, column.kind, column.repo, column.ref]
  }

  check "item_refs_kind_check" {
    expr = "kind IN ('commit', 'pr', 'deploy', 'thread', 'url')"
  }

  check "item_refs_ref_check" {
    expr = "ref <> ''"
  }
}

// The total cost of an item for each thread and model. A thread sends its new
// total, and it replaces the old one.
table "item_costs" {
  schema = schema.tasks

  column "item" {
    type = bigint
    null = false
  }

  column "thread" {
    type = text
    null = false
  }

  column "provider" {
    type = text
    null = false
  }

  column "model" {
    type = text
    null = false
  }

  column "input_tokens" {
    type    = bigint
    null    = false
    default = 0
  }

  column "output_tokens" {
    type    = bigint
    null    = false
    default = 0
  }

  column "cached_tokens" {
    type    = bigint
    null    = false
    default = 0
  }

  column "usd" {
    type    = numeric(12, 6)
    null    = false
    default = 0
  }

  column "updated_at" {
    type    = timestamptz
    null    = false
    default = sql("now()")
  }

  primary_key {
    columns = [column.item, column.thread, column.provider, column.model]
  }

  foreign_key "item_costs_item_fk" {
    columns     = [column.item]
    ref_columns = [table.items.column.number]
    on_delete   = CASCADE
  }

  check "item_costs_positive_check" {
    expr = "input_tokens >= 0 AND output_tokens >= 0 AND cached_tokens >= 0 AND usd >= 0"
  }
}
