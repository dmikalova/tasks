# Tasks

One tracker for the user and the agents, at
[tasks.mklv.tech](https://tasks.mklv.tech). It is a Go service with a JSON API,
a CLI for the agents and a page that shows the tasks. The decisions are in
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
tasks add "Try the new idea" --docket Life
tasks initiatives --docket Code
tasks initiative add "Ship it" --docket Code --focus tasks --tier A
tasks tier close Code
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

| Route                                   | Body or query                                                                                   |
| --------------------------------------- | ----------------------------------------------------------------------------------------------- |
| `GET /api/next`                         | `project`, `docket`, `limit` (10)                                                               |
| `GET /api/tasks`                        | `project`, `docket`, `tier`, `initiative`, `status`, `open`, `q`, `limit`, `offset`             |
| `POST /api/tasks`                       | `project` or `docket` or `parent`, `title`, `body`, `status`, `tier`, `initiative`, `source`    |
| `GET /api/tasks/{id}`                   |                                                                                                 |
| `PATCH /api/tasks/{id}`                 | The fields of `POST`, and `before`, `after`, `if_status`                                        |
| `POST /api/tasks/{id}/notes`            | `kind` (`note`, `spec`, `result`), `body`                                                       |
| `POST /api/tasks/{id}/refs`             | `kind` (`commit`, `pr`, `deploy`, `thread`, `url`), `repo`, `ref`, `url`                        |
| `PUT /api/tasks/{id}/costs`             | `thread`, `provider`, `model`, `input_tokens`, `output_tokens`, `cached_tokens`, `usd`          |
| `PUT /api/tasks/{id}/blockers/{by}`     |                                                                                                 |
| `DELETE /api/tasks/{id}/blockers/{by}`  |                                                                                                 |
| `GET /api/dockets`                      | The dockets with their tiers and the counts of each tier                                        |
| `POST /api/dockets`                     | `name`. Owner scope only                                                                        |
| `PATCH /api/dockets/{name}`             | `name`, `tiers` (the number of lettered tiers, 1 to 25). Owner scope only                       |
| `POST /api/dockets/{name}/close-tier`   | Owner scope only. The agent scope gets 403                                                      |
| `GET /api/initiatives`                  | `docket`, `all`                                                                                 |
| `POST /api/initiatives`                 | `title`, `body`, `docket`, `focus`, `tier`, `source`. Owner scope only                          |
| `GET /api/initiatives/{id}`             | The initiative with its tasks                                                                   |
| `PATCH /api/initiatives/{id}`           | `title`, `body`, `focus`, `status` (owner scope only), `tier`, `before`, `after`                |
| `GET /api/projects`                     | `archived`                                                                                      |
| `POST /api/projects`                    | `path`, `name`, `description`, `docket`, `order` (`ranked` or `random`), `visibility`           |
| `PATCH /api/projects/{path}`            | The fields of `POST`, and `archived`. `path` moves the project                                  |

- A project filter includes each project below it.
- A docket has tiers: the letters A to Y, as many as `tiers`, and then the Reserve. A task has
  its own `tier`, or the tier of its nearest parent or of its initiative, or the Reserve. The
  answers show it as `effective_tier`. `"tier": null` in a patch makes a task inherit again.
- `before` and `after` put a task or an initiative just before or after another one, such as
  `"before": "T-9"` or `"after": "I-2"`. The tier follows the other entry.
- `GET /api/next` offers only tasks with the status `ready` and no open blocker. An idea is never
  offered. Tasks that wait for the user or are active show in their own sections.
- A task without a project has a `docket`. An agent sees it only if its source is `agent`.
- An agent sees an initiative only if its focus project is visible to it. The agent scope sets the
  tier and the order of an initiative, and nothing else.
- A patch with `if_status` changes only a task that has this status. If not,
  the answer is 409 with the current `status`. A thread claims a task with
  `{"status": "active", "if_status": "ready"}`.
- `"parent": "T-12"` makes a task a subtask, at any depth. Do not send `project` or
  `docket` with it: a subtask is where its top task is, and moves with it.
  `"parent": null` makes it a task of its own.
- A task with an open subtask cannot get the status `done` or `dropped`. The
  answer is 409.
- `GET /api/next` shows the top task, not its subtasks.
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

## Move from the first model

The first model had projects, milestones and items, with a priority number. The model of the
[ADRs](docs/adr/) has dockets, tiers, initiatives and tasks. `tasks-server` moves the rows when
it starts, in one transaction. A second start changes nothing.

- Each account gets the dockets Code, Life and Work. Code has a tier for each milestone that the
  tasks used, and at least three.
- Each project goes into Code.
- Milestone 1 becomes tier A, milestone 2 becomes tier B, and so on. A task without a milestone
  goes into the Reserve. A subtask has no tier of its own: it follows its top task.
- The old order (project priority, task priority, number) gives the first order in each tier.
- The routes `/api/items` and `/api/milestones`, the command `tasks milestone`, the flags `-m`
  and `--priority`, and the page `/items/{id}` are gone. Use `/api/tasks`, a tier and
  `/tasks/{id}`.
- The columns `milestone` and `priority` and the table `milestones` stay in the database,
  unused. A later step drops them, because CI stops at a plan that drops data.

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

### Test sign-in

`mage dev` runs the site at <http://localhost:8080> against a throwaway Postgres
container (Docker must run) with sample tasks, and reloads it on each change.
It is built with the tag `devsignin`, so it serves `GET /dev/sign-in` on a
loopback host only:

```text
/dev/sign-in?as=roles&next=/      # has the role tasks-user: the pages open
/dev/sign-in?as=user|other|admin  # no role: the pages refuse them
```

The page needs the role `tasks-user` on every route, so only `as=roles` opens
it, and the sample tasks belong to that person. `as=user`, `other` and `admin`
get the no-access page of the login service. `mage ui:check` opens the
overview and a task page signed in, in headless Chrome at two widths. It needs
`chromium` and Docker. The shipped binary and image have no flag, route or code
of the test sign-in: `TestNoTestSignIn` and `TestNoTestSignInFlag` prove it.
