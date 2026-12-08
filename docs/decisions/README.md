# Decisions

Why the fork is the way it is. Commits say *what* changed and `docs/codebase/` says *how*
things work; these say *why*, so a later change doesn't undo a choice that was made on
purpose. Each one is short: the problem, what was chosen, what it costs.

| # | Decision | Date |
|---|---|---|
| 0001 | [Fork migrations are a stream of their own](0001-fork-migration-stream.md) | 2026-10-24 |
| 0002 | [Fork server code lives in its own files, hooked in by call sites](0002-fork-code-at-call-sites.md) | 2026-10-24 |
| 0003 | [Prefer custom fields and UI config to schema](0003-custom-fields-over-schema.md) | 2026-08-28 |
| 0004 | [Views are tracked apart from plays](0004-views-apart-from-plays.md) | 2026-09-21 |
| 0005 | [Production is a native Windows binary](0005-production-on-windows.md) | 2026-10-23 |
| 0006 | [A UI-only ship still restarts production](0006-ui-ship-restarts.md) | 2026-10-24 |
| 0007 | [The fork keeps its own changelog](0007-fork-changelog.md) | 2026-10-24 |
| 0008 | [Search suggestions are built in the UI from tiered find* queries](0008-search-suggestions-ui-only.md) | 2026-11-15 |
| 0009 | [Loop rating keeps its own SQLite file, outside Stash's database](0009-loop-rating-storage.md) | 2026-11-24 |
| 0010 | [Falcon is built into the fork, not a plugin or a separate program](0010-falcon-built-into-the-fork.md) | 2026-11-24 |
| 0011 | [Falcon keeps its own SQLite file, outside Stash's database](0011-falcon-own-database.md) | 2026-11-24 |
| 0012 | [Falcon copies run on its own runner, not Stash's job queue](0012-falcon-own-copy-runner.md) | 2026-11-24 |
| 0013 | [The Falcon extension's pages are built with Vite, and the panel runs in an iframe](0013-falcon-extension-built-panel-in-iframe.md) | 2026-12-03 |
| 0014 | [A phone reaches dev servers through Tailscale Serve on Windows, with WSL left in NAT mode](0014-phone-over-tailscale-serve.md) | 2026-12-04 |
| 0015 | [Saved filters carry only filters; how a list looks belongs to the page and device](0015-saved-filters-carry-only-filters.md) | 2026-12-04 |
| 0016 | [Back undoes changes to a list, all but card and page size](0016-back-undoes-list-changes.md) | 2026-12-04 |
| 0017 | [One saved filter panel; a page's default filter is a copy that follows the saved filter it came from](0017-default-filter-follows.md) | 2026-12-04 |

## Adding one

Write one when you choose between real alternatives and the losing one would look
reasonable to someone who wasn't there — especially if it's what the code would naturally
drift back to. Number it next, link it in the table, and keep it under a page. Branches number
theirs independently, so if a number is already taken on main when a branch merges, the
branch's takes the next free one. The pre-commit hook does that, links included
(`scripts/decision-numbers`):

```markdown
# NNNN — <the decision, as a statement>

Date: YYYY-MM-DD · Status: accepted | superseded by NNNN

## Context
What forced a choice. Facts, measurements, the incident.

## Decision
What was chosen, in a sentence or two.

## Consequences
What it costs, what it rules out, what to watch for. Where it's enforced.
```

Don't edit an old decision to say something new. Mark it superseded and write the new one.
