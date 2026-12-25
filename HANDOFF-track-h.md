# Track H handoff: GitHub issues, PRs, Actions, issue to PR

## Wiring (one line)

The handlers are methods on the existing `*githubapi.Handler` (`deps.GitHub`). The issue to PR endpoints resolve a project id to its folder, so the handler needs a project resolver. Where `githubapi.NewHandler(service)` is built, chain:

```go
githubapi.NewHandler(githubService).WithProjects(projectsService) // *projects.Service has StartFolder(ctx, id)
```

(`Projects` is also an exported field of the `ProjectFolders` interface.) While it is nil, `/v1/github/issue-pr*` answer 503; the other routes work without it.

## Routes (add to `backend/internal/app/routes.go`, next to the existing `/v1/github/*` lines)

```go
{Pattern: "GET /v1/github/issues", Handler: http.HandlerFunc(deps.GitHub.Issues)},           // ?repo=owner/name&state=open|closed|all&labels=a,b&limit=1-100
{Pattern: "GET /v1/github/issue", Handler: http.HandlerFunc(deps.GitHub.Issue)},             // ?repo=owner/name&number=7
{Pattern: "GET /v1/github/pulls", Handler: http.HandlerFunc(deps.GitHub.Pulls)},             // ?repo=owner/name&state=open|closed|merged|all&limit=
{Pattern: "POST /v1/github/pulls", Handler: http.HandlerFunc(deps.GitHub.CreatePull)},       // {repo,title,body,base,head,draft?}  draft defaults true
{Pattern: "GET /v1/github/actions/runs", Handler: http.HandlerFunc(deps.GitHub.ActionRuns)}, // ?repo=owner/name&branch=x  OR  &pr=3 (not both); &limit=
{Pattern: "POST /v1/github/issue-pr", Handler: http.HandlerFunc(deps.GitHub.IssueToPR)},     // {project,issue,execute?}  step 1: dry run unless execute=true
{Pattern: "POST /v1/github/issue-pr/open", Handler: http.HandlerFunc(deps.GitHub.OpenIssuePR)}, // {project,issue}  step 2: push + draft PR
```

## Issue to PR flow

1. `issue-pr` (dry run by default) returns branch `issue-<n>-<slug>`, title `Fixes #n: ...`, body with `Closes #n`, and the planned worktree path. With `execute: true` it refuses a dirty tree, an existing local or remote branch, then runs `git fetch origin <base>` and `git worktree add --no-track -b <branch> <repo parent>/.worktrees/<repo dir>/<branch> origin/<base>`. The user's own checkout is never switched.
2. The agent commits in that worktree. `issue-pr/open` finds the worktree by branch name, refuses with 0 commits ahead of `origin/<base>`, checks `origin` matches the gh repo, pushes `refs/heads/b:refs/heads/b`, skips creation if an open PR exists for the branch, otherwise creates a draft PR.
3. Clients never send filesystem paths; the folder comes from `project` via `StartFolder`. A per-repo mutex serialises both steps. There is no merge endpoint.

## Statuses

400 invalid input, 401 gh not signed in, 404 not found / no worktree / unknown project, 409 dirty tree / branch exists / no commits / origin mismatch, 415 POST without `application/json`, 499 client cancelled (no body), 502 other gh failure, 503 gh missing or Projects unset, 504 timeout.

Hardening: gh and git run with an allowlisted env, hooks and fsmonitor off, in their own process group (killed on cancel), 60s cap (push 5 min), errors scrubbed and cut to 2 KB.
