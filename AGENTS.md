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
- **Tako runs databases, it does not manage them.** Tako starts a database, keeps its volume and address, checks its health, and backs it up and restores it. That has to work for every database the docs name. Version upgrades, tuning, replication, database users and editing data are up to the user. Do not add a new database engine or feature. (#558)
- **Create registers a service, deploy is a separate step.** A new service has no container and no route until someone clicks Deploy. Auto-deploy waits for that first deploy. No "Create & Deploy". (#397)
- **The create modal asks only for what is mandatory:** type, source, name and node. Everything else is set on the page of the service. (#397)
- **Simplicity wins over completeness.**
- **Enhancements are allowed, within scope.** Bug fixes, enhancements and modules such as the Fugu WAF addon may be added. Tako is not a super app: no application template catalog, no ads, and no features outside deployment and fleet operations. Simplicity and stability still win over completeness.
- In the console, everything short that names a place, a figure or an action capitalizes every word: buttons, menu items and actions, page titles, tabs, titles of panels, cards, charts and dialogs, section headings, labels of figures and table column headers. "Deploy Now", "Status Pages", "Disk Allocation". Small words inside it stay in lower case: "CPU and Memory per Container". Sentences keep sentence case: descriptions, help, messages, empty states and a title that is a question. So do values, status words and the labels of form fields. Abbreviations are in capitals: CTI, DNS, 2FA.

## Engineering Standards

All code contributions must adhere to the following principles:

- **Optimal & Lean (Ponytail):** Solve the problem completely with the smallest working diff. Skip speculative features, options, and abstractions nobody asked for (YAGNI). Use existing project patterns and standard library first. Deletion beats addition.
- **Root-Cause Diagnosis:** When fixing bugs, inspect logs, reproduce the failure, and trace the root cause in shared code before editing.
- **Correctness & Testing (TDD):** Non-trivial logic (concurrency, data mutation, auth, parsing, security, routing) must have automated tests validating behavior and edge cases.
- **Review Gate:** Verify code for safety, race conditions, memory leaks, and bloat before completion.

### Commits

- No AI co-author or attribution trailers in commits or PRs.

### Pull requests

- When the work takes many commits, open the PR as a draft. CI skips drafts. Mark it ready when all of it is done and the tests pass locally.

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
- Write "Tako", not "TAKO". Details go in the body.
- The body names the versions of Fugu and Tako Pro that the release installs. (#639)

### Domain docs

Single-context domain modeling.
