# 0002: Two tokens separate the agents from the personal tasks

Status: accepted (2026-12-28).

## Context

Agents must not change or read the personal tasks by accident. The user also wants to ask an agent
to organize the personal tasks. The sessions of login.keyforge.cards work only on keyforge.cards, so
this site cannot use them.

## Decision

**A project is private or visible to agents. The agent token sees only the visible projects. The
owner token sees all of them.**

- A project below a private project is private.
- A new top-level project that the owner makes is private by default. A project that the agent token
  makes is visible to agents.
- For the agent token, a private project or item does not exist: the answer is 404, not 403.
- The agent token cannot change the title or the body of an item with the source `user`. It adds a
  note. The words of the user stay as they are.
- Every agent thread gets the agent token. Only a thread that the user starts for the personal tasks
  gets the owner token.
- The page needs the owner. The user enters the owner token once on `/login`. The site sets an
  `HttpOnly` cookie that is valid for one year. A new owner token ends all sessions.

## Consequences

- Both tokens are in Secret Manager. OpenTofu makes them.
- A leaked agent token can read and change the agent projects. It cannot reach the personal tasks.
- An agent can confirm the name of a private project, because a new project with the same path gets
  a conflict (status 409). We accept it.
