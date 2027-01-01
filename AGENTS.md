# tasks

The tracker of the user and the agents at `tasks.mklv.tech`. The model and the
access rules are in [docs/adr](docs/adr/). The API is in
[README.md](README.md).

The ADRs describe the model that the tracker moves to: dockets, tiers, tasks
and contexts. The code still has the first model: items, milestones and two
tokens. The rules below and the README describe the code. "State of the build"
in [ADR 0001](docs/adr/0001-one-tracker-for-a-person-and-the-agents.md) says
what is built.

## Validation

Run `mage ci:fix && mage ci:check` before you call work done. It must print
`ALL GREEN`. After a change to a `.templ` file, run `mage templ` and commit the
generated file.

## Layout

| Path               | Role                                                      |
| ------------------ | --------------------------------------------------------- |
| `cmd/tasks`        | The CLI. `go install` gives it the name `tasks`           |
| `cmd/tasks-server` | The Cloud Run server. The Dockerfile builds only this     |
| `internal/task`    | The model, the requests with their checks, and the errors |
| `internal/store`   | The queries, for one viewer each                          |
| `internal/server`  | The routes, the tokens and the session                    |
| `internal/web`     | The templ pages, the themes and the CSS                   |
| `internal/cli`     | The commands of the CLI. It uses only the API             |
| `internal/config`  | The settings of the server                                |
| `db/schema.hcl`    | The Atlas schema, which CI applies                        |

## Rules

- **A private item does not exist for an agent.** `internal/store` drops the
  private projects from the tree, and each query names the visible projects.
  Give each new query that reads items `w.tree.ids()` or a scope of the tree.
  Add each new route to `TestAPrivateItemDoesNotExist` or
  `TestNoAnswerNamesAPrivateItem`.
- **Three answers can still show that something exists.** A path that a private
  project has is "not available" to an agent. An agent cannot move or archive
  a project with a private project below it. The item numbers have gaps.
- **A private item cannot block an item that agents see.** The agent would
  not see why the item waits. Set the item to `waiting`. Run each edit that
  can hide an open blocker in `keepBlockers`.
- **A subtask is where its parent is.** `Store.EditItem` keeps the project and
  the milestone equal, so an agent sees both or neither. Do not write
  `project_id`, `milestone` or `parent` another way.
- **The words of the user stay.** The agent token cannot change the title or
  the body of an item with the source `user`.
- **Notes are append only.** Do not add a route that changes or removes one.
- **Each write takes one lock.** `Store.write` runs the writes one at a time,
  so a claim and a check for a cycle stay true. Do not write outside it.
- **An error has a hint.** Use `task.Error`, and tell the next step.
- **Never log a token.** An error of the configuration names the key only.
- **`/health` does not read the database.**
- **The page renders a limited size of Markdown.** goldmark is quadratic for
  some texts. Render each text of a user or an agent with `prose`.
- **The page changes nothing.** A form that changes data needs the same-origin
  check in `pages`.

## Database

The app role owns the schema `tasks` (`supabase/app-database` in the
infrastructure repository). CI applies `db/schema.hcl` as this role, and stops
at a plan that drops a table or a column. The server uses the transaction
pooler. It keeps no session between statements, so do not turn on prepared
statements, and use an advisory lock only inside a transaction.
