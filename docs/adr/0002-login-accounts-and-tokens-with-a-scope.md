# 0002: Accounts of the login service, and tokens with a scope

Status: accepted (2026-12-31). This text replaces the text of 2026-12-28.

## Context

The first text had two fixed tokens: one for the agents and one for the owner. The page took the
owner token on `/login`, because the sessions of login.keyforge.cards work only on keyforge.cards.

The user wants the data of each mklv.tech tool to belong to a user, as on keyforge.cards. Then a
test user or a second account is possible, and a tool can become public later. For now only the
user has access.

Agents must not read or change the personal tasks by accident. The user also wants to ask an agent
to organize the personal tasks.

## Decision

**A person signs in with the login service. A site role gives access. A token has a scope, and the
scope of the agents shows only the projects that are visible to agents.**

### Accounts

- The login service has a second domain, with the host `login.mklv.tech`. The detail is an ADR of
  the login repository.
- There is one pool of accounts for keyforge.cards and mklv.tech.
- Each domain has its own session cookie. A session on one domain does not sign the person in on
  the other domain.
- A site on mklv.tech refuses a user without the site role. The role of this site is `tasks-user`.
- The page uses the session of the login service. The cookie `__Host-tasks` and the page `/login`
  go.

### Owner of the data

- Each docket, project, initiative, task and context has one owner.
- A user sees and changes only their own rows. There is no shared data.
- The store puts the owner in each query. One shared function does this, and tests prove it. The
  database does not use row level security, because the server uses the transaction pooler.

### Tokens

- The login service gives a user personal tokens. A token has a name, a scope and an end date.
- The token text has a fixed prefix, so a scanner of secrets can find it.
- The login service keeps only a hash of the token, and the time of the last use.
- The account page lists the tokens. The user can revoke each one.
- A client trades the personal token at the login service for an access token of 15 minutes. A
  site checks the access token offline, as it checks the token of a browser.
- A revoke stops the token after 15 minutes at most.
- The two fixed tokens go.

### Scopes of this site

| Scope          | Access                                           |
| -------------- | ------------------------------------------------ |
| `tasks`        | All the data of the user                         |
| `tasks:agents` | Only the projects that are visible to the agents |

- A project is `private` or `agents`. A project below a private project is private.
- For the scope `tasks:agents`, a private project or task does not exist: the answer is 404, not
  403.
- The scope `tasks:agents` cannot change the title or the body of a task with the source `user`.
  It adds a note. The words of the user stay as they are.
- A private task cannot block a task that the agents see.
- Each agent thread gets a token with the scope `tasks:agents`. Only a thread that the user starts
  for the personal tasks gets the scope `tasks`.

## Consequences

- This site needs no secret for the sign-in. It needs the `client` package of the login service.
- A leaked agent token can read and change the agent projects for 15 minutes after the revoke. It
  cannot reach the personal tasks.
- An agent can confirm the name of a private project, because a new project with the same path
  gets a conflict (status 409). We accept it.
- The CLI keeps the access token between calls, so it does not call the login service each time.
