# QA Workflow

A hands-on test pass on a feature PR before merge. Look for broken behavior in what the PR implements; only note missing features. The result is one comment on the PR.

## Flow

1. **Scope.** Read the PR, its design doc and docs. Agree on what to cover and skip known gaps.
2. **Worktrees.** Check out the PR head and `main` in separate worktrees and build both binaries. Never test in the main checkout. The `main` binary tells whether a bug is new in the PR.
3. **Brief.** Write one shared brief for the testers:
   - Use a fresh, literal `TTT_CONFIG_DIR` for every run. An empty value falls back to the real config.
   - Keep fixtures outside the repo.
   - Never run commands that open external apps.
   - Drive runs with `--exec`, screenshots and `debug` JSON.
   - Skip anything in `audit/decisions.md` or declared intended by the docs.
   - Reproduce each bug twice.
4. **Test.** Run at most two agents at medium effort, split by concern: correctness and data (output, undo, save, Git state, content edge cases), and UI and interaction (layout, focus, mouse, toolbars, Find, small sizes, splits).
5. **Verify.** Re-run every reported repro yourself. Drop what doesn't reproduce or is intended.
6. **Report.** Post one PR comment with these sections:
   - **Broken:** grouped by severity, each with a short repro.
   - **Checked, works:** what the pass covered.
   - **Follow-ups:** missing features noticed along the way.
7. **Clean up.** Remove the worktrees.

The same flow works for a pre-release regression audit (for example #1761). Scope it to changes since the last release, compare against that release's binary, and post the findings on an audit issue.
