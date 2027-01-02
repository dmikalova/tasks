# tasks

The tracker of the user and the agents at `tasks.mklv.tech`. The model and the
access rules are in [docs/adr](docs/adr/). The API is in
[README.md](README.md).

The code has the model of the ADRs: dockets, tiers, initiatives and tasks, with
subtasks at any depth and tasks without a project. Contexts and the Next screen are not
built. The rules below and the README describe the code. "State of the build" in [ADR
0001](docs/adr/0001-one-tracker-for-a-person-and-the-agents.md) says what is built.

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
| `internal/server`  | The routes, the tokens of the API and the sign-in         |
| `internal/web`     | The templ pages and the CSS. mklv-ui gives the themes     |
| `internal/cli`     | The commands of the CLI. It uses only the API             |
| `internal/config`  | The settings of the server                                |
| `db/schema.hcl`    | The Atlas schema, which CI applies                        |

## Rules

- **Use a new browser feature as an enhancement.** A Baseline Newly available
  feature is allowed if the page still works without it. Do not add a
  polyfill. Do not use a feature that only one browser engine has.
- **A private task does not exist for an agent.** `internal/store` drops the
  private projects from the tree, and each query names the visible projects.
  Give each new query that reads tasks `w.seen(alias, ids, account)`. A task
  without a project is visible to an agent only if its source is `agent`: the
  words of the user stay private. An initiative is visible to an agent only if
  its focus project is (`w.seenInitiative`). Add each new route to
  `TestAPrivateTaskDoesNotExist` or `TestNoAnswerNamesAPrivateTask`.
- **Three answers can still show that something exists.** A path that a private
  project has is "not available" to an agent. An agent cannot move or archive
  a project with a private project below it. The task numbers have gaps.
- **A private task cannot block a task that agents see.** The agent would
  not see why the task waits. Set the task to `waiting`. Run each edit that
  can hide an open blocker in `keepBlockers`.
- **A subtask is where its top task is, at any depth.** `Store.EditTask` keeps the
  project and the docket of all the tasks below equal, so an agent sees all or
  none. Do not write `project_id`, `docket_id` or `parent` another way.
- **A tier is one of three things.** A task has its own tier, or it follows its nearest
  parent, or its initiative, or it is in the Reserve. `store/order.go` computes the order in
  Go from one graph. Each write that changes a tier, an order or a parent ends with
  `checkDockets`. Closing a tier and a change of `tiers` are owner only.
- **The words of the user stay.** The agent token cannot change the title or
  the body of a task with the source `user`.
- **Notes are append only.** Do not add a route that changes or removes one.
- **Each write takes one lock.** `Store.write` runs the writes one at a time,
  so a claim and a check for a cycle stay true. Do not write outside it.
- **An error has a hint.** Use `task.Error`, and tell the next step.
- **A token gives the viewer.** `scopeRoles` maps `tasks` to `task.Owner` and
  `tasks:agents` to `task.Agent`, and the `sub` of the token is the account. The login
  service checks the role of the user at each trade.
- **Every query shows one account.** `loadTree` reads only the projects of
  `Viewer.Account`, and each query names the visible projects. An insert writes
  the owner. `TestASecondAccountSeesNothing` proves it. Do not read a row of a
  table by its number alone.
- **Never log a token.** An error of the configuration names the key only.
- **`/health` does not read the database.**
- **The page renders a limited size of Markdown.** goldmark is quadratic for
  some texts. Render each text of a user or an agent with `prose`.
- **The page is closed by default.** `server.signedIn` is around all of
  `pageRoutes`. It checks the origin, the session of login.mklv.tech and the
  role `tasks-user`. Add a page or an action of a page to `pageRoutes`, and
  give `TestThePageIsClosed` a value for each new path parameter. Add a route
  to `publicRoutes` only if each person can see it.
- **The page and the API have separate credentials.** A session does not open
  the API. No token of the API opens the page.
- **The page shows the data of the user of the session.** `pageViewer` gives
  the account of the session.
- **The login service calls `/internal/users/{id}`.** Only its Google ID token opens
  these routes (`accountdata.go`). Add each new table of an account to `Export` and
  `DeleteAccount`.
- **The page changes nothing.** It has no form that changes data.
- **The test sign-in is in the tag `devsignin` only.** `cmd/tasks-server/devsignin.go`
  has the flag `-dev-sign-in`, and `mage dev` and `mage ui:check` build with the tag.
  Nothing outside a file with the tag may import `clienttest`, and the shipped
  binary has no flag, route or code of it. Only `as=roles` has the role `tasks-user`.
- **Only the tests set `Options.LoginKeys`.** Do not read it from a flag, the
  environment or the secret. A person with the key can sign in as each user.

## Database

The app role owns the schema `tasks` (`supabase/app-database` in the
infrastructure repository). CI applies `db/schema.hcl` as this role, and stops
at a plan that drops a table or a column. The server uses the transaction
pooler. It keeps no session between statements, so do not turn on prepared
statements, and use an advisory lock only inside a transaction.
