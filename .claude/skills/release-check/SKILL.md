---
name: release-check
description: Check whether this repository is ready to go live. One script runs its own checks and reads what changed, then you review the risky parts. Use for "is this ready", "can I deploy", "check before I push", and before merging into main. Never deploys.
argument-hint: "[--quick]"
---

# Release check

Answers one question: is it safe to put this work live? You check and report. A person decides.

## Steps

1. Run the script from the repository's folder and pass on any words typed after the command:

   ```bash
   node .claude/skills/release-check/scripts/release-check.mjs $ARGUMENTS
   ```

   It prints a short result. Open a full log only for a check that failed.
2. If something says FAIL, find the cause. Say whether this work caused it or it was already broken on main. Change no code unless asked.
3. If something says BLOCKED, say what is missing. A check that did not run has not passed. Install nothing without a yes.
4. Read the changed lines for what a script cannot judge. Use `git diff $(git merge-base origin/main HEAD)` and open new files that are not committed yet. Work through each "Look at" line: settle it, or pass it on under Fix first.
   - Can somebody now see or change what is not theirs? Look at every new route, server action, database rule and storage link.
   - Can it lose or double a saved record, a payment or a message?
   - Does a failure show as an empty list, a zero or nothing at all?
   - Does it do what was asked, and nothing else? Is the new part really used somewhere, and can the person undo it?
5. For each new database file, say what it changes and that it runs before the code. Give the full steps (step 5 of the `database-change` skill, where there is one) only if the person is about to go live.

## Answer in this form

Use plain words for a reader who does not code.

- First line: the verdict and why, in one sentence. **Not ready** if anything is under Fix first, whatever the script says. Otherwise **Not proven** if a check was blocked or skipped, so `--quick` never ends in Ready. Otherwise **Ready**.
- **Fix first**, worst one first: what goes wrong for a real person, then the file and line.
- **Before it goes live**: settings to add, database files to run, in order.
- **Not checked**: each skipped or blocked check.
- Last line: one question, for the next step. If packages are missing, ask whether to install them.

## Limits

- Never push, merge, deploy, change a live database, or switch a test off.
- Never print a key or password. The script gives only its place. If one was ever pushed, say it must be replaced, because deleting the line does not undo it.
- "Ready" means the checks passed and you found nothing. It does not mean there is nothing.

The checks are listed in `checks.json` beside this file. When a command in this repository changes, change it there.
