# QA Workflow

A hands-on test pass in the real binary. It is either a **feature test** of a PR before merge, or a **full regression** pass before a release. Look for broken behavior; only note missing features.

## Flow

1. **Scope.** Agree on the scope and skip known gaps.
   - **Feature test:** the PR, its design doc and docs.
   - **Full regression:** everything changed since the last release, plus a re-check of the previous audit's fixes.
2. **Worktrees.** Check out the build under test and a baseline in separate worktrees, and build both binaries. For a feature test, that is the PR head against its merge base with `main`, so fixes that landed on `main` later aren't blamed on the PR. For a full regression, it is `main` against the last release tag. Never test in the main checkout. The baseline binary tells whether a bug is new.
3. **Brief.** Write a brief for the tester:
   - Use a fresh, literal `TTT_CONFIG_DIR` for every run. An empty value falls back to the real config.
   - Keep fixtures outside the repo.
   - Never run commands that open external apps, check for updates, restart, or install plugins.
   - Drive runs with `--exec`, screenshots and `debug` JSON.
   - Skip anything in `audit/decisions.md` or declared intended by the docs.
   - Reproduce each bug twice.
4. **Test.** Run one agent at medium effort.
   - **Feature test:** the agent covers correctness and data (output, undo, save, Git state, content edge cases), then UI and interaction (layout, focus, mouse, toolbars, Find, small sizes, splits).
   - **Full regression:** the agent works through the areas one at a time.
5. **Verify.** Re-run every reported repro yourself. Drop what doesn't reproduce or is intended.
6. **Report.** Group findings by severity, each with a short repro, then list what was checked and the follow-ups.
   - **Feature test:** post one PR comment.
   - **Full regression:** open an audit issue with an index of findings, and post one numbered comment per finding (for example #1761). Mark which findings are regressions against the baseline.
7. **Clean up.** Remove the worktrees.
