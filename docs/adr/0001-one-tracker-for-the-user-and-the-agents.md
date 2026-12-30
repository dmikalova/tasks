# 0001: One tracker for the user and the agents

Status: accepted (2026-12-28).

## Context

The user wants one place that replaces Linear and Todoist: personal tasks, and the work that agents
do across the repos. GitHub issues belong to one repo. The Notion Roadmap is a table without order.

The first version of this repo was a personal to-do app in Deno, with Supabase in the browser. The
user never moved to it, so its data has no value. Its login, login.mklv.tech, is gone.

## Decision

**This repo becomes a Go service with one Postgres database and one JSON API. Agents use a CLI. A
person uses the page.**

- The stack is Go, templ, Datastar and mklv-ui, as in the other sites. The old code and data go.
- The specs in `openspec/specs` stay. They say how the personal side must work later: one next task
  at a time, from the active context and the priority, and stable until it is done or deferred.
- The first version has the API, the tokens, the CLI and one page that shows the items. The personal
  features (contexts, recurrence, defer) come later.

### Model

- **Project**: a tree, such as `keyforge/amasser`. A project has a priority.
- **Milestone**: a number in a project. It is a priority tier: finish 1 before 2 starts. Milestone 1
  of a project includes milestone 1 of each project below it.
- **Item**: a title, a long Markdown body, a project, a milestone or none, a status, a priority, a
  source, and the items that block it. An item without a milestone is backlog.
- **Subtask**: an item with a parent. It has the project and the milestone of its parent. There is
  one level: a subtask has no subtasks. A parent closes after all its subtasks.
- **Note**: dated text on an item. Notes are never changed or removed.
- **Ref**: a commit, pull request, deploy or thread of an item.
- **Cost**: tokens and USD of an item, for each thread and model.

### Status

| Status      | Meaning                                                    |
| ----------- | ---------------------------------------------------------- |
| `idea`      | A reminder. An agent must ask what it means before work    |
| `ready`     | The user and an agent agree on what it means               |
| `active`    | A thread works on it                                       |
| `waiting`   | It waits for the user                                      |
| `in_review` | It waits for a review                                      |
| `done`      | Merged, deployed and checked                               |
| `dropped`   | The user does not want it                                  |

### Order of the next items

Open items that nothing blocks, by: project priority, milestone (none is last), item priority, then
number. A subtask is not in this list. Its parent stands for it.

## Consequences

- An API client can add personal features later without a new database.
- The service scales to zero, so a client polls. It does not hold a connection open.
