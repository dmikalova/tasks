# 0004: Next shows one task for the context

Status: accepted (2026-12-31).

## Context

The user wants this, in their words: "at the time of choosing to do a task I am presented with the
best choice at that point in time - not a hypothetical best choice for the future or a choice that
was made earlier".

A long list stops the user. The number of steps is the problem, not their difficulty. One task at a
time, with a way to put it off, works. The Paseo inbox already does this for the questions of
threads.

A context answers the question "what is my headspace now". Examples of the user:

- Each morning: breakfast and teeth.
- The work day: work tasks, and lunch at noon. Lunch stays until it is done.
- Tuesday evening: chores.
- Wednesday evening: music.
- Free time, when nothing else is open: the code projects.

Two old specifications gave two different rules for the next task. They are gone.

## Decision

**The Next screen shows one task. The highest context that is active and has a task gives it. The
task stays until the user does it, skips it or passes on the context.**

### A context

- A context has a name, a rank, windows and sources.
- A window is a part of the week, such as Tuesday 18:00 to 22:00. A context can also be active
  always.
- More than one context can be active. The context with the highest rank that has a task to offer
  wins.
- The context "Free time" is always active and has the lowest rank.
- The user can switch to a context by hand. The switch holds until the next window starts or ends.
- The server finds the active contexts, with the time zone of the tz cookie of mklv-ui.

### Sources of a context

A context lists its sources in order:

| Source          | What it offers                                                       |
| --------------- | -------------------------------------------------------------------- |
| A docket        | The next task of the docket                                          |
| A project       | The tasks of the project, in its order                               |
| Recurring tasks | The recurring tasks that are due, with a tag if the source names one |

- [ADR 0003](0003-the-docket-orders-the-work-in-tiers.md) gives the next task of a docket.
- A project has an order: `ranked` or `random`. A list of chores is `random`.
- A task with subtasks offers its first open subtask at the lowest level.
- An idea, a blocked task and a task before its "not before" date are never offered.

### Must

- A must is a task with a window in the day, such as lunch from 12:00.
- A must goes to the top when its window opens.
- A must stays on top until the user does it or dismisses it, also after the context changes.

### The shown task

- The shown task is the same on each device.
- A new task does not replace it.
- Done closes the task and shows the next one.
- Skip puts the task at the back. It comes again after the other tasks of the context.
- Pass puts the context away until its next window starts. For a context that is always active,
  this is the start of the next day. The next context then gives the task.
- Done and Skip have an undo.

### The third skip

After three skips in a row of one task, the screen asks why. Each answer repairs the cause:

| Answer        | Repair                                 |
| ------------- | -------------------------------------- |
| Wrong context | The user picks the context             |
| Too big       | The user splits the task in subtasks   |
| Not now       | The user sets the "not before" date    |
| Too often     | The interval of the recurrence doubles |
| Not wanted    | The task gets the status `dropped`     |

### Tone

- A task that is due is not "late". The screen uses no red and no word such as "overdue".
- The reward is a count of the tasks done today and this week. There are no points and no badges.

### Day

- A day starts at a time that the user sets. The default is 04:00.
- The count of the day and the pass of a context use this time.

### Only the personal side

- Next does not show the tasks of agent threads that wait for the user or for a review. The user
  sees those in Paseo.
- A personal task can point to that work, such as "Do work in Paseo".

### Not in the first version

- No calendar and no location. The user ignores the screen during an event.
- No push message. The user opens the screen.
- No screen to plan a day or a week. A plan is a recurring task.

## Consequences

- A project with the order `random` never runs out in its window. The user passes on the context
  to get to the next one.
- The contexts need care at the start. The user adds them while the system grows.
- A calendar can later make a context active. This needs no change of the model.
