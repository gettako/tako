---
name: verify-before-done
description: "Prove Tako work is done before claiming it. Use when finishing any fix, feature, or PR, and before closing an issue or reporting status: evidence from tests, CI, and the running system, never from reading the code alone."
allowed-tools: Read, Glob, Grep, Bash
---
# verify-before-done

"Should work" is not a status. Work is done when there is evidence a
skeptic could re-run. Reading your own diff is not verification.

## The bar

1. **Tests**: the regression test for this change plus the affected
   package suite, run and green, with the command named in the PR.
2. **CI**: green on the PR. A red check is fixed, never merged around,
   never skipped, never re-run until it lucks green without a cause.
3. **The running system**: for anything a user can see or call, prove it
   against a running server/console/agent, not only unit tests. Console
   and server contracts drift silently; a path or field rename is only
   done when both sides are exercised together.
4. **Honest status**: merged is not deployed, deployed is not tested,
   tested is not released. Report each stage as what it is. TESTING.md
   rows are marked pass only after a live test, by whoever ran it, with
   the date; a failed live test reopens the issue with the evidence.

## Before closing an issue

- The PR that closes it contains the fix and its regression test.
- The acceptance criteria in the issue are each answered by evidence,
  not by restating the criteria.
- If part of the issue remains (a follow-up, a partial fix), say which
  part and file or link the remainder instead of closing the whole.

## Reporting

Lead with the verdict, then the evidence: what was run, what it showed,
what remains untested. Untested parts are named plainly. A short honest
"not verified live yet" beats a confident claim that collapses later.
