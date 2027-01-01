# 0003: The docket orders the work in tiers

Status: accepted (2026-12-31).

## Context

The first model gave the order with a project priority, a milestone number for each project, and a
task priority. On 2026-12-31 no open task of 71 had a milestone. In Todoist the user never set a
priority.

The user thinks in groups: "finish this group before the next group". A group has work from more
than one repository. No group has a date. The user takes work when there is capacity.

The user adds ideas all the time. An idea can become a project, an initiative, a task or a subtask.
Nobody knows which one before the triage.

## Decision

**A docket is an ordered list in tiers. The user puts initiatives and tasks in a tier and in an
order. The order in a tier is the priority. The milestone and the priority numbers go.**

### Docket

- A user has one or more dockets. The first ones are Code, Life and Work. The user can add more.
- A project is in one docket.
- An initiative stays in one docket. It can use more than one project of that docket.

### Tier

- The tiers of a docket are A, B, C and so on. The last tier is the Reserve.
- A tier has no date. The number of tiers can change.
- The work of tier A comes before the work of tier B.
- Only an initiative or a task has a tier. A project is a place, not a commitment.
- The nearest tier wins:
  1. The tier of the task.
  2. The tier of the nearest parent task that has one.
  3. The tier of the initiative.
  4. The Reserve.
- Thus an initiative can be in tier C while one of its tasks is in tier A.

### Order

- The entries of a tier are its initiatives, and the tasks that are in the tier by themselves.
- The user sets the order of the entries, with drag and drop on the page.
- The tasks of an initiative have an order in the initiative.
- The next task of a docket is the first open task that nothing blocks, in the highest tier.
- An agent with a token can set the tier and the order of what it sees. It cannot close a tier.

### Close a tier

- Only the user closes a tier. No tier closes by itself.
- The open entries of the closed tier go to the top of the next tier. They keep their order.
- The letters move up: the old B is the new A.

### Idea

- A new idea goes into the Reserve of a docket, with the status `idea`.
- The triage makes the idea a task, a subtask, an initiative or a project. Or it drops the idea.
- The text and the notes of the idea stay with the result.
- The triage is a recurring task of the user, one time each week.
- A new task from an agent is an idea, unless it says what done means.

### Work does not start by itself

The docket gives the order. It does not start a thread. The user starts each thread. A later
decision can make an exception for the triage of incidents.

### Move from the first model

- Milestone 1 becomes tier A, milestone 2 becomes tier B, and so on.
- A task without a milestone goes into the Reserve.
- The old order (project priority, task priority, number) gives the first order in each tier.

## Consequences

- The user must look at the docket from time to time and put it in order. This is the method: a
  task that nobody moves up does not get done.
- `tasks next` gives the order of a docket. It shows a top task, not its subtasks, so one thread
  takes a task with its subtasks.
- Reports by milestone go. A count for each tier replaces them.
