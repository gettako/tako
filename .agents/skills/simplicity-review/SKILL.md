---
name: simplicity-review
description: "Keep Tako code simple. Use before opening any PR and when reviewing one: smallest working diff, no speculative abstraction, deletion beats addition. Applies to fixes and features alike."
allowed-tools: Read, Glob, Grep, Bash
---
# simplicity-review

Tako is maintained by a tiny team with AI agents. Code that is cleverer
than the problem becomes the next audit's bug list. This is the Ponytail
principle from AGENTS.md, applied as a checklist before a PR opens.

## Before opening the PR, answer in the PR body

1. **Can this be smaller?** Name what you removed or declined to build.
   A diff that only adds and deletes nothing is suspect; justify it.
2. **Every new abstraction**: how many call sites use it today? One call
   site means inline it. Options, flags, and config nobody asked for are
   deleted, not kept "for later" (YAGNI).
3. **Existing patterns first**: standard library and the project's own
   helpers before a new dependency or a new way of doing the same thing.
   If you introduced a second pattern for an existing job, migrate or
   revert.

## Review checks

- Read the diff as the next maintainer: could they delete this in a year
  without archaeology? If not, simplify now.
- No dead code, no commented-out blocks, no TODO without an issue number.
- Functions do one thing; a function that needs a paragraph to explain
  needs splitting or renaming, not more comments.
- Error paths are as short as the happy path. Defensive code for states
  that cannot occur is bloat; a check that can occur belongs in a test.
- Copy, labels, and error messages say what happened and what to do next,
  in plain words. No invented data in the UI: if the server did not send
  it, the console does not make it up.

## Scope

Fix the issue in front of you. Drive-by refactors ride in their own PR
with their own reason, so a regression points at one change, not twenty.
