# Tasks

One tracker for the user and the agents, at
[tasks.mklv.tech](https://tasks.mklv.tech). It is a Go service with a JSON API,
a CLI for the agents and a page that shows the items. The decisions are in
[docs/adr](docs/adr/).

## The page

The page uses the accounts of the
[login service](https://github.com/dmikalova/login). Sign in at
`login.mklv.tech`. The user needs the site role `tasks-user`. An admin of the
login service has the role. An admin gives it to another user on the admin
hub, and it has an effect after 15 minutes at most.

Each project and task has an owner: the account of the login service. A user or a
token sees only the rows of its own account. The login service calls
`GET /internal/users/{id}/export` and `DELETE /internal/users/{id}` with a Google ID
token, so the export and the delete of the account cover this site.

- The server checks the session offline with the public keys of the login
  service. It needs no secret for this.
- The menu of the header has the link to the account and "Sign out".
- These routes are public: `/health`, `/robots.txt`, `/favicon.svg` and
  `/static/`. All other paths need the role, or a token for `/api`.
- A token of the API does not open the page. The session of the page does not
  open the API.

## The CLI

```bash
go install github.com/dmikalova/tasks/cmd/tasks@latest
```

| Variable           | Use                                                         |
| ------------------ | ----------------------------------------------------------- |
| `TASKS_TOKEN`      | A personal token                                            |
| `TASKS_TOKEN_FILE` | A file with the token, if `TASKS_TOKEN` is not set          |
| `TASKS_URL`        | The service. The default is `https://tasks.mklv.tech`       |
| `TASKS_LOGIN_URL`  | The login service. The default is `https://login.mklv.tech` |

Make a personal token on `login.mklv.tech/account`. It starts with `mklv_pat_`.

- The scope `tasks:agents` shows only the projects that agents can see. The
  scope `tasks` shows all the data.
- The CLI trades the personal token for an access token of 15 minutes. It keeps
  the access token in the cache directory of the user, in a file with the mode
  1. It does not write the personal token.
- A revoke on the account page has an effect after 15 minutes at most.

```bash
tasks next keyforge
tasks status T-12 active --if ready
tasks add "Add the retry" --parent T-12
tasks note T-12 "The API returns 429 after 100 requests."
```

Run `tasks help` for the commands. The exit code is 0 for a success, 1 for an
error, 2 for a wrong command line, and 3 if `--if` does not match the status.

## The API

Each request has the header `Authorization: Bearer TOKEN`. TOKEN is an access
token with a scope. The API does not accept a personal token:
trade it first, as the
[login service](https://github.com/dmikalova/login#personal-tokens) tells. A body is one JSON
object. An unknown field is an error. An error is `{"error", "hint"}`. The
hint tells the next step.

| Route                                  | Body or query                                                                                                |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `GET /api/next`                        | `project`, `limit` (10)                                                                                      |
| `GET /api/items`                       | `project`, `milestone` (a number or `none`), `status` (`ready,active`), `open`, `q`, `limit` (200), `offset` |
| `POST /api/items`                      | `project`, `title`, `body`, `milestone`, `status`, `priority`, `source`, `parent`                            |
| `GET /api/items/{id}`                  |                                                                                                              |
| `PATCH /api/items/{id}`                | The fields of `POST`, and `if_status`                                                                        |
| `POST /api/items/{id}/notes`           | `kind` (`note`, `spec`, `result`), `body`                                                                    |
| `POST /api/items/{id}/refs`            | `kind` (`commit`, `pr`, `deploy`, `thread`, `url`), `repo`, `ref`, `url`                                     |
| `PUT /api/items/{id}/costs`            | `thread`, `provider`, `model`, `input_tokens`, `output_tokens`, `cached_tokens`, `usd`                       |
| `PUT /api/items/{id}/blockers/{by}`    |                                                                                                              |
| `DELETE /api/items/{id}/blockers/{by}` |                                                                                                              |
| `GET /api/projects`                    | `archived`                                                                                                   |
| `POST /api/projects`                   | `path`, `name`, `description`, `priority`, `visibility`                                                      |
| `PATCH /api/projects/{path}`           | The fields of `POST`, and `archived`. `path` moves the project                                               |
| `GET /api/milestones`                  | `project`                                                                                                    |
| `PUT /api/milestones`                  | `project`, `number`, `title`, `description`                                                                  |

- A project filter includes each project below it.
- `"milestone": null` moves an item to the backlog.
- A patch with `if_status` changes only an item that has this status. If not,
  the answer is 409 with the current `status`. A thread claims an item with
  `{"status": "active", "if_status": "ready"}`.
- `"parent": "T-12"` makes an item a subtask. Do not send `project` or
  `milestone` with it: a subtask has those of its parent, and moves with it.
  `"parent": null` makes it an item of its own.
- An item with an open subtask cannot get the status `done` or `dropped`. The
  answer is 409.
- `GET /api/next` shows the parent in `next`, not its subtasks. A subtask that
  waits for the user or that is active shows in its own section.
- A cost is the total of the thread. A new total replaces the old one.
- A ref with the same `kind`, `repo` and `ref` is not added again.

## Settings of the server

The server reads the mounted secret `/secrets/config.json`. An environment
variable wins over it. The server does not start without the database.

| Key in the secret          | Environment variable   | Use                                                   |
| -------------------------- | ---------------------- | ----------------------------------------------------- |
| `DATABASE_URL_TRANSACTION` | `TASKS_DATABASE_URL`   | The transaction pooler of Supabase                    |
|                            | `ACCOUNT_DATA_CALLERS` | Emails of the login service accounts, with commas     |

CI also reads `DATABASE_URL_SESSION` from the secret to apply `db/schema.hcl`.
`PORT` sets the port. The default is 8080.

## Move from the old schema

The old app has other tables with the same names. Atlas cannot change them, so
the deploy fails until they are gone.

**Warning:** this SQL deletes all the data of the old app.

Run it one time, before the first deploy, as the role `tasks-role`:

```sql
BEGIN;
DROP TABLE tasks.user_settings, tasks.user_next_selection, tasks.task_contexts,
  tasks.project_contexts, tasks.task_history, tasks.saved_filters,
  tasks.recurrence_rules, tasks.tasks, tasks.context_time_windows,
  tasks.contexts, tasks.projects;
DROP TYPE tasks.schedule_type, tasks.frequency, tasks.task_action;
COMMIT;
```

## Development

```bash
mage ci:fix && mage ci:check
```

The store tests and the API tests start a Postgres container. To use another
empty database with the schema, set `TASKS_TEST_DATABASE_URL`.
