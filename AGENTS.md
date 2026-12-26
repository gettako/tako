<!-- antislop:start -->
## antislop
For UI, copy, people, mobile layout, code comments, or a pixel clone from a reference, read these installed skill files directly (use these paths even if a same-named global skill exists):
- Core filter, UI, copy, or code comments: `antislop`: `.agents/skills/antislop/SKILL.md`
- UI / visual: `antislop-ui`: `.agents/skills/antislop-ui/SKILL.md`
- Copy & text: `antislop-copywriting`: `.agents/skills/antislop-copywriting/SKILL.md`
- People: `antislop-human`: `.agents/skills/antislop-human/SKILL.md`
- Mobile / responsive: `antislop-layoutmobile`: `.agents/skills/antislop-layoutmobile/SKILL.md`
- Code comments: `antislop-code`: `.agents/skills/antislop-code/SKILL.md`
Before starting UI, web, copy, or code comment work, follow the core's "Two Usage Modes" section in strict order: explicit session instruction first, then global preference, then ask. A session instruction always wins. For a resolved mode, say `antislop active: <mode> (session override).` or `antislop active: <mode> (global preference).` once before presenting findings or making edits, using the actual mode and source. Acknowledging the user's request without naming the source does not replace this notice. For a task with no UI, copy, interface, or comment surface, do not load or apply antislop and do not ask the mode question.
Only an explicit choice of antislop during or after selects a session mode. A request to review, audit, or avoid file edits does not select a mode; read the global preference in that case. Another skill's mode does not select antislop's mode.
If the mode is unresolved, ask during/after and end the response; wait for the answer before any UI review, planning, or concept. For read-only tasks, put the active-mode notice only at the start of the final answer, never in progress messages. For editing tasks, announce before the first edit and omit it from the final answer.
To update antislop later: `npx antislop-ai --update`, or run `npx antislop-ai` and pick Overwrite them.
<!-- antislop:end -->

## Project rules

- **No catalog of application templates.** Every entry needs version bumps, a review of its secrets and testing against upstream. The database presets stay: they are a fixed set of service types. (#226, #396)
- **Create registers a service, deploy is a separate step.** A new service has no container and no route until someone clicks Deploy. Auto-deploy waits for that first deploy. No "Create & Deploy". (#397)
- **The create modal asks only for what is mandatory:** type, source, name and node. Everything else is set on the page of the service. (#397)
- **Simplicity wins over completeness.**
- **Features are frozen until v1.0.** Only bug fixes, security fixes and stability work go in. Ideas become issues for after v1.0.
- **v1.0 needs 14 days without a serious bug.** Serious means: data is lost, someone gets access they should not have, a running service goes down, or a node or the cluster cannot be brought back by following the docs. A serious bug starts the count again on the day its fix is tested live. The count runs since 2026-12-26, when the fixes of #489 and #493 passed on the local Incus cluster, so v1.0 is possible from 2027-01-09.
- **The look is frozen too, until v1.0.** Small fixes stay allowed: a border in the wrong color, uneven spacing, a layout that breaks on a phone. No redesign, no new theme, no overhaul of a page.

## Engineering Standards

All code contributions must adhere to the following principles:
- **Optimal & Lean (Ponytail):** Solve the problem completely with the smallest working diff. Skip speculative features, options, and abstractions nobody asked for (YAGNI). Use existing project patterns and standard library first. Deletion beats addition.
- **Root-Cause Diagnosis:** When fixing bugs, inspect logs, reproduce the failure, and trace the root cause in shared code before editing.
- **Correctness & Testing (TDD):** Non-trivial logic (concurrency, data mutation, auth, parsing, security, routing) must have automated tests validating behavior and edge cases.
- **Review Gate:** Verify code for safety, race conditions, memory leaks, and bloat before completion.

## Agent skills

Read the matching skill file before starting that kind of work:
- Fixing any bug: `bugfix-regression`: `.agents/skills/bugfix-regression/SKILL.md`
- Before opening or reviewing a PR: `simplicity-review`: `.agents/skills/simplicity-review/SKILL.md`
- Before claiming work done or closing an issue: `verify-before-done`: `.agents/skills/verify-before-done/SKILL.md`

### Issue tracker

GitHub Issues via `gh` CLI.

### Triage labels

Canonical five-role triage labels (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`).

### Release titles

- Every release, minor ones too: `Tako vX.Y.Z`, nothing else.
- One exception: `Tako v0.6.0 — feature freeze` keeps its text, as a reminder of the freeze.
- Write "Tako", not "TAKO". Details go in the body.

### Domain docs

Single-context domain modeling.
