# Track B handoff: project decisions

Wiring needed outside my owned paths (jaztools / app setup):

1. Build the store from the jaz sqlite handle. `sqlite.Store` keeps `db` unexported, so add an accessor
   (e.g. `func (s *Store) DB() *sql.DB { return s.db }` in internal/storage/sqlite) or construct there:
   `store := memoryservice.NewDecisionStore(sqliteStore.DB())`
2. Project resolver adapter (mirrors internal/projects/mcp.go `project()`):
   ```go
   type decisionProjects struct{ sessions interface{ LoadSession(string) (storage.Session, error) }; projects *projects.Service }
   func (d decisionProjects) ProjectForSession(_ context.Context, id string) (string, error) {
       session, err := d.sessions.LoadSession(id)
       if err != nil { return "", err }
       return d.projects.ProjectOf(session)
   }
   ```
3. Enable the tools where the memory service is built: `memoryService.SetDecisions(store, decisionProjects{...})`.
   Until then `record_decision` / `list_decisions` are not registered (AddMCPTools skips them when unset).
4. Approval has no agent tool by design (agents must not self-approve as the user). A route is needed, e.g.
   `POST /api/projects/{id}/decisions/{decisionID}/approve` calling `store.Approve(ctx, projectID, decisionID, "user")`,
   and `GET /api/projects/{id}/decisions?status=` calling `store.List`.

Also: I added one entry to backend/sqlc.yaml and two fields plus `SetDecisions` to memoryservice/service.go.
