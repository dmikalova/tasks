# 0005: Recurrence counts from the last completion

Status: accepted (2026-12-31).

## Context

The Todoist backup of the user has 65 recurring tasks. 60 of them count from the day of the last
completion ("wash sheets, 2 weeks after the last time"). 7 are fixed to a day of the week or a
date of the year ("check budget each Friday", "taxes on 1 February").

The intervals go from 1 day to 5 years.

A date on a chore of the user means "do it on this day or later". It does not mean "do it before
this day".

## Decision

**A recurring task is one task that comes back. The default interval counts from the last
completion. A date on a task is a "not before" date.**

### Recurrence

- A recurrence has one of two modes:
  - `after`: an interval from the last completion. This is the default.
  - `fixed`: a day of the week, a day of the month or a date of the year.
- A recurring task stays one task. A completion writes a record and sets the next date.
- There is one open occurrence at a time. A missed occurrence does not make a second one.
- The user can change or remove the recurrence. A task without a recurrence closes as usual.

### "Not before" date

- A task can have a "not before" date. The Next screen does not offer the task before it.
- A recurrence sets this date for the next occurrence.
- There is no deadline field. Add one only when a use needs it.

### Order of the due tasks

- A recurring task is due from its "not before" date.
- Among the due tasks of a source, the first is the task with the most days after its date in
  proportion to its interval.
- Example: plants on an interval of 5 days, 2 days after the date, come before the mop on an
  interval of 6 months, 2 days after the date.

### Tasks that point to other work

- A task such as "Check the concerts" is a recurring task with a link in its body.
- The triage of the ideas and the review of the docket are recurring tasks with a link to their
  screen.
- There is no special kind of task that takes a task from a project.

## Consequences

- The history of a recurring task is its list of completions.
- The rule of the third skip can double an interval
  ([ADR 0004](0004-next-shows-one-task-for-the-context.md)). So the intervals move to what the
  user does in practice.
- A daily reminder that is not work, such as a posture check, is an ordinary recurring task for
  now.
