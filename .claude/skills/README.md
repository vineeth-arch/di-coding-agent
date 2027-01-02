# Everyday skills

Type these in Claude Code, in this folder.

| Type | When |
|---|---|
| `/release-check` | Before you put work live. Add `--quick` for the fast checks only |

- Nothing here runs by itself. There is no hook, timer or GitHub check behind it.
- None of them deploys, and nothing is merged without your yes.
- The scripts in each `scripts/` folder also run on their own, with no packages to install: `node .claude/skills/release-check/scripts/release-check.mjs --help`.
- To change what is checked, edit `release-check/checks.json`.
- To remove one, delete its folder. Nothing else depends on it.
