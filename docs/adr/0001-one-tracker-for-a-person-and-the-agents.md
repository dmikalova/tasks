# 0001: One tracker for a person and the agents

Status: accepted (2026-12-31). This text replaces the text of 2026-12-28.

## Context

The user wants one place that replaces Linear and Todoist: the personal tasks, and the work that
agents do across the repos. GitHub issues belong to one repo. The Notion Roadmap was a table
without order.

The Go service of 2026-12-28 was made for the agents: projects, milestones, items, two tokens and a
page that only shows data. The user now wants the personal side.

A Todoist backup of the user (615 tasks) gave these facts:

- 614 tasks have the default priority. The user does not rank with a number.
- 235 tasks are in an inbox that nobody triages.
- 60 of 65 recurring tasks count from the last completion, not from the calendar.

## Decision

**This repo is one Go service with one Postgres database and one JSON API. Agents use a CLI. A
person uses the page, and the page edits.**

- The stack is Go, templ, Datastar and mklv-ui, as in the other sites.
- All data belongs to a user ([ADR 0002](0002-login-accounts-and-tokens-with-a-scope.md)).
- The docket gives the order of the work ([ADR 0003](0003-the-docket-orders-the-work-in-tiers.md)).
- The person gets one task at a time ([ADR 0004](0004-next-shows-one-task-for-the-context.md)).

### Words

| Word       | Meaning                                                                               |
| ---------- | ------------------------------------------------------------------------------------- |
| User       | An account of the login service. Each row of data has one owner                       |
| Docket     | A named list of commitments in tiers, such as Code, Life and Work                     |
| Project    | A place where work is: a repository or an area of life. A tree, such as `keyforge/ui` |
| Initiative | One outcome that can use more than one project of a docket. It has a focus project    |
| Task       | The atom of the tracker: one piece of work                                            |
| Subtask    | A task with a parent task                                                             |
| Idea       | A task with the status `idea`. It is not triaged                                      |
| Tier       | A level of a docket: A, B, C and so on. The last tier is the Reserve                  |
| Context    | A headspace of the person, such as Morning, Work or Chores                            |
| Note       | Dated text on a task. Notes are never changed or removed                              |
| Ref        | A commit, pull request, deploy or thread of a task                                    |
| Cost       | Tokens and USD of a task, for each thread and model                                   |

The word "item" is the old name of a task. The milestone and the two priority numbers are gone
([ADR 0003](0003-the-docket-orders-the-work-in-tiers.md)).

### Task

- A task has a title, a Markdown body, a project, a status, a source and the tasks that block it.
- A task can have an initiative, a tier, a recurrence and a "not before" date.
- A task can have subtasks, and a subtask can have subtasks. There is no limit of depth.
- A subtask is in the project of its top task.
- A parent closes after all its subtasks.
- An idea has a docket. It does not need a project.

### Status

| Status      | Meaning                                                   |
| ----------- | --------------------------------------------------------- |
| `idea`      | Not triaged. An agent must ask what it means before work  |
| `ready`     | The user and an agent agree on what it means              |
| `active`    | A person or a thread works on it                          |
| `waiting`   | It waits for the user or for another person               |
| `in_review` | It waits for a review                                     |
| `done`      | Finished. For code: merged, deployed and checked          |
| `dropped`   | The user does not want it                                 |

### Parts of the old specifications that stay

The folder `openspec` is gone. These rules come from it:

- The person sees one next task, and the task stays until it is done or skipped.
- One shared function checks the owner of each row. Tests prove it.
- A recurring task has one open occurrence at a time.
- An action on the Next screen has an undo.

These parts do not stay: saved filters, keyboard shortcuts, an import and export screen, a pipeline
in the browser, and the choice of a task at random in a priority group.

## State of the build

The code of 2027-01-02 has the model of this text: dockets, tiers, initiatives, tasks with
subtasks at any depth, and tasks without a project. The server moves the rows of the first model
when it starts. Contexts, the Next screen and the edits on the page are not built. The page only
shows data. The columns `milestone` and `priority` and the table `milestones` stay in the database,
unused, until the step that drops them.

The steps of [ADR 0002](0002-login-accounts-and-tokens-with-a-scope.md) are complete:

- The page uses the session of login.mklv.tech and the role `tasks-user`.
- Each project and task has an owner, the account of the login service. The store shows only the
  rows of the account of the token or the session.
- The API and the CLI accept only a personal token with a scope. The two fixed tokens are gone.
- The login service exports and deletes the data of an account at `/internal/users/{id}`.

[README.md](../../README.md) and [AGENTS.md](../../AGENTS.md) describe
that code. The tracker has a task for each step to the model of this text. Change this section
when a step is complete.

## Consequences

- The names in the API and the CLI change in one step. The Paseo plugin, the tracker skill and the
  agent rules change in the same step.
- The service scales to zero, so a client polls. It does not hold a connection open.
