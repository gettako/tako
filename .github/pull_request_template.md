## Summary

<!-- What this changes and why, in a few sentences. One issue per pull request. -->

Closes #

## How it was verified

<!-- Tests you ran and their result. "CI will check" is not verification. -->

- [ ] Server tests pass (`cd server && go test ./...`), if touched
- [ ] Agent tests pass (`cd ../agent && go test ./...`), if touched
- [ ] Console lint, typecheck, tests, format check, and build pass, if touched
- [ ] UI changes checked visually in light and dark mode, with screenshots below

## Checklist

- [ ] `CHANGELOG.md` updated under **Unreleased**, if a user or operator would notice
- [ ] `docs/openapi.yaml` and docs updated, if API routes changed
- [ ] `TESTING.md` updated, or the change is marked as needing a live retest there
- [ ] No invented data, synthetic success states, or claims the code does not back up
- [ ] Breaking changes or migrations called out in the summary, if any

## Screenshots

<!-- Before/after for console changes. Delete this section if not applicable. -->
