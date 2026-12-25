# Track H handoff: GitHub issues, PRs, Actions, issue to PR

No new fx providers: the new handlers are methods on the existing `*githubapi.Handler` (`deps.GitHub`), and the service methods are on the existing `*github.Service`. Only routes are needed in `backend/internal/app/routes.go`, next to the existing `/v1/github/*` lines:

```go
{Pattern: "GET /v1/github/issues", Handler: http.HandlerFunc(deps.GitHub.Issues)},          // ?repo=owner/name&state=open|closed|all&labels=a,b&limit=1-100
{Pattern: "GET /v1/github/issue", Handler: http.HandlerFunc(deps.GitHub.Issue)},            // ?repo=owner/name&number=7
{Pattern: "GET /v1/github/pulls", Handler: http.HandlerFunc(deps.GitHub.Pulls)},            // ?repo=owner/name&state=open|closed|merged|all&limit=
{Pattern: "POST /v1/github/pulls", Handler: http.HandlerFunc(deps.GitHub.CreatePull)},      // {repo,title,body,base,head,draft?}  draft defaults true
{Pattern: "GET /v1/github/actions/runs", Handler: http.HandlerFunc(deps.GitHub.ActionRuns)},// ?repo=owner/name&branch=x  or  &pr=3 ; &limit=
{Pattern: "POST /v1/github/issue-pr", Handler: http.HandlerFunc(deps.GitHub.IssueToPR)},    // {dir,issue,execute?,ready?}  dry run unless execute=true
```

Errors: invalid repo/number/branch/input = 400, gh missing = 503, other gh failures = 502 (token-scrubbed).
There is no merge endpoint by design. Nothing else (CHANGELOG, versions, migrations) was touched.
