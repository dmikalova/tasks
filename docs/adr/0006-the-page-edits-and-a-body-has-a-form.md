# 0006: The page edits, and a body has a form

Status: accepted (2026-12-31).

## Context

The page of the first version only shows data. The agents change data with the CLI. A person
cannot use the tracker for personal tasks in this way.

The page renders the body of a task as Markdown. But many bodies are one long paragraph, because
an agent wrote them so. An example is T-23: about 2,100 characters with no heading and no list.
The user cannot read such a body fast.

The user opens the tracker most on a phone.

## Decision

**The page is the tool of the person: each screen edits. A body follows a short Markdown form.**

### Screens of the first version

| Screen   | Use                                                              |
| -------- | ---------------------------------------------------------------- |
| Next     | The one task, with Done, Skip and Pass. It also takes a new idea |
| Triage   | The ideas, one at a time, with the choices of the triage         |
| Docket   | The tiers of a docket. Drag and drop sets the tier and the order |
| Project  | The tasks of one project                                         |
| Task     | One task with its subtasks, notes and refs. It edits             |
| Contexts | The contexts, their windows and their sources                    |
| Done     | The count of the tasks done today and this week                  |

- A search is a filter on the Docket screen and the Project screen. It is not a screen.
- The rule "the page changes nothing" ends. Each form that changes data has the same-origin check.
- The API stays complete. The page has no function that the API does not have.

### Phone

- Each screen works on a phone first.
- The site is a web app that a phone can install (the `pwa` package of mklv-ui).
- The site sends no push message in the first version.

### Form of a body

A body uses these headings. A short task can have only the first one.

```markdown
## Goal

What changes, and why.

## Done when

- A condition that a person can check.

## Notes

Links, limits and facts.
```

- The editor of the page offers this form.
- The tracker skill tells an agent to use it.
- The body stays plain text. An agent reads and writes it with no tool.
- The text of a user stays as the user wrote it. Nobody changes an old body to the form.

## Consequences

- The CSP, the size limit of Markdown and the rule for untrusted text stay.
- Later additions that the user named: an entry in the menu bar of the Mac with the current
  context and task, and a fast way to add an idea from the pull-down panel of the phone. The
  tracker has an idea for each.
