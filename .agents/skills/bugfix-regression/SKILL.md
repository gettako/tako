---
name: bugfix-regression
description: "Fix a Tako bug so it cannot silently come back. Use for every bug fix, audit finding, or reopened issue: reproduce first, write the failing regression test, then fix. Not for new features or pure text/theme changes."
allowed-tools: Read, Write, Edit, Glob, Grep, Bash
---
# bugfix-regression

A bug fix without a regression test is a claim, not a fix. The 2026-12-22
audit found 103 bugs that no test caught; this skill exists so each one,
once closed, stays closed.

## The loop

1. **Verify the bug is real.** Read the code path end to end and name the
   concrete trigger: which input, state, or sequence produces the wrong
   result. If you cannot, say so on the issue and close it as invalid with
   the evidence. Never invent a fix for a bug you could not reproduce.
2. **Write the failing test first.** One test that fails because of this
   bug and passes when it is fixed. Name it after the behavior, and
   reference the issue number in a comment. Run it and watch it fail for
   the right reason before touching the fix.
3. **Fix at the root cause**, in the shared code path, not at the symptom.
   If the same pattern exists elsewhere (a swallowed error, a status set
   before the operation is proven, a success reported without checking),
   fix the pattern or file a follow-up issue. Do not paper over one call
   site.
4. **Run the test, then its neighbours.** The new test green, the package
   tests green, and no test weakened, skipped, or deleted to get there.
5. **State the evidence in the PR**: the test that failed before, passes
   now, and the exact command that proves it.

## Hard rules

- No swallowed errors: `_ =`, empty catch, or returning an empty value on
  failure is how most audit bugs hid. Propagate or log with context.
- Never report success before the operation is verified: a deploy is live
  when the health check passes, a save worked when the value reads back.
- Behavior changes users can feel (a request now rejected, a field now
  read correctly) go in the changelog, plainly.
- A test that cannot fail is worse than no test. Mocks must reject unknown
  routes and shapes instead of succeeding on anything.
