package app

import (
	"context"
	"fmt"
	mcpruntime "github.com/gluonfield/jaz/backend/internal/mcp"
	"github.com/gluonfield/jaz/backend/internal/privacy"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/chatimport"
	"github.com/gluonfield/jaz/backend/internal/compare"
	"github.com/gluonfield/jaz/backend/internal/devstudio"
	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/failover"
	decisionsapi "github.com/gluonfield/jaz/backend/internal/httpapi/decisions"
	designapi "github.com/gluonfield/jaz/backend/internal/httpapi/designtokens"
	devstudioapi "github.com/gluonfield/jaz/backend/internal/httpapi/devstudio"
	failoverapi "github.com/gluonfield/jaz/backend/internal/httpapi/failover"
	privacyapi "github.com/gluonfield/jaz/backend/internal/httpapi/privacy"
	providershubapi "github.com/gluonfield/jaz/backend/internal/httpapi/providershub"
	qaapi "github.com/gluonfield/jaz/backend/internal/httpapi/qa"
	quotaapi "github.com/gluonfield/jaz/backend/internal/httpapi/quota"
	registryapi "github.com/gluonfield/jaz/backend/internal/httpapi/registry"
	"github.com/gluonfield/jaz/backend/internal/memoryservice"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/projectscripts"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/prwatch"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/registry"
	"github.com/gluonfield/jaz/backend/internal/runtimefiles"
	"github.com/gluonfield/jaz/backend/internal/server"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	usagecore "github.com/gluonfield/jaz/backend/internal/usage"
	"github.com/gluonfield/jaz/backend/internal/voice"
	mistralvoice "github.com/gluonfield/jaz/backend/internal/voice/mistral"
	"go.uber.org/fx"
)

type diCodingDeps struct {
	fx.In

	Layout       runtimefiles.Layout
	Store        *sqlitestore.Store
	ACP          *acp.Manager
	ModelCatalog *modelcatalog.Service `optional:"true"`
	Providers    provider.Source       `optional:"true"`
	Usage        usagecore.Service
	Projects     *projects.Service `optional:"true"`
	Privacy      *privacy.Service  `optional:"true"`
	Lifecycle    fx.Lifecycle      `optional:"true"`
}

type DIModuleServices struct {
	ProvidersHub   *providershub.Service
	Quota          *quota.Service
	Failover       *failover.Service
	AutoFailover   server.AutoFailover
	Registry       *registry.Service
	RemoteRegistry *registry.RemoteClient
	Decisions      *memoryservice.DecisionStore
	Projects       *projects.Service
	Privacy        *privacy.Service
	DevStudio      *devstudio.Service
	PRWatch        *prwatch.Service
	ProjectScripts *projectscripts.Service
	ChatImport     *chatimport.Service
	Compare        *compare.Service
	ACP            *acp.Manager
	Store          *sqlitestore.Store
	// Ops is bound to the HTTP server in cmd/jaz/serve.go once it exists.
	Ops *diops.Late
}

// BindServer connects DI services to the built server: thread operations and
// the turn-finished stream.
func (di *DIModuleServices) BindServer(ops diops.Ops) func(sessionID string, failed bool) {
	if di == nil || di.Ops == nil {
		return nil
	}
	di.Ops.Bind(ops)
	return di.Ops.FireTurnFinished
}

const idleWait = 10 * time.Second

type acpFailoverRuntime struct {
	acp *acp.Manager
}

func (r acpFailoverRuntime) PauseAndQuiesce(ctx context.Context, sessionID string) error {
	if r.acp == nil {
		return nil
	}
	if job, err := r.acp.Status(sessionID); err != nil || (job.State != acp.StateRunning && job.State != acp.StateStarting) {
		return nil
	}
	_, err := r.acp.Cancel(ctx, sessionID)
	return err
}

func (r acpFailoverRuntime) AgentFor(providerID string) (string, bool) {
	agent := acp.CanonicalAgentName(providerID)
	if agent == "ollama" || agent == "lmstudio" {
		agent = acp.AgentOpenCode
	}
	return agent, r.acp == nil || slices.Contains(r.acp.Agents(), agent)
}

// SwitchAgent waits up to idleWait for the finishing turn to release the
// agent, then moves the thread to the chosen agent and model.
func (r acpFailoverRuntime) SwitchAgent(ctx context.Context, sessionID string, choice failover.ModelChoice) error {
	if r.acp == nil {
		return nil
	}
	agent, ok := r.AgentFor(choice.Agent)
	if !ok {
		return fmt.Errorf("agent %q cannot run this thread", choice.Agent)
	}
	ctx, cancel := context.WithTimeout(ctx, idleWait)
	defer cancel()
	req := acp.SpawnRequest{ACPAgent: agent, Model: choice.Model, ModelProvider: choice.ModelProvider, ReasoningEffort: choice.ReasoningEffort}
	for {
		err := r.acp.SetIdleThreadModel(ctx, sessionID, req)
		if err != nil && !choice.StrictModel && req.Model != "" && !strings.Contains(err.Error(), "become idle") {
			// A model the target agent rejects should not strand the thread on
			// the agent that just failed; fall back to the agent's default.
			req.Model, req.ReasoningEffort = "", ""
			err = r.acp.SetIdleThreadModel(ctx, sessionID, req)
		}
		if err == nil || !strings.Contains(err.Error(), "become idle") {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func NewDIModuleServices(deps diCodingDeps) *DIModuleServices {
	var acpInspector providershub.ACPInspector
	if deps.ACP != nil {
		acpInspector = deps.ACP
	}
	var catalogReader providershub.ModelCatalogReader
	if deps.ModelCatalog != nil {
		catalogReader = deps.ModelCatalog
	}
	ph := providershub.NewService(deps.Layout.Root, acpInspector, catalogReader, deps.Providers, deps.Store)
	qs := quota.NewService(quota.NewCLIRunner(), deps.Store, deps.Usage)
	fo := failover.NewService(deps.Store, ph, qs, acpFailoverRuntime{acp: deps.ACP})
	home, _ := os.UserHomeDir()
	reg := registry.NewService(home, deps.Layout.Root, deps.Store)
	repoDir, _ := os.Getwd()
	if envRepo := os.Getenv("DICODING_REPO_DIR"); envRepo != "" {
		repoDir = envRepo
	}
	ds := devstudio.NewService(repoDir, deps.Layout.Root, deps.Store)
	ops := &diops.Late{}
	reg.SetRuntime(deps.Store, ops)
	ds.SetOps(ops)
	watch := prwatch.NewService(deps.Store, ops)
	scripts := projectscripts.NewService(deps.Store, deps.Layout.Root)
	if deps.Lifecycle != nil {
		deps.Lifecycle.Append(fx.StartStopHook(watch.Start, watch.Stop))
		deps.Lifecycle.Append(fx.StartStopHook(scripts.Start, scripts.Stop))
	}
	return &DIModuleServices{
		Store:          deps.Store,
		Ops:            ops,
		ProvidersHub:   ph,
		Quota:          qs,
		Failover:       fo,
		AutoFailover:   newAutoFailoverHook(deps.Store, fo, qs),
		Registry:       reg,
		RemoteRegistry: registry.NewRemoteClient(registry.RemoteOptions{}),
		Decisions:      decisionStore(deps.Store),
		Projects:       deps.Projects,
		Privacy:        deps.Privacy,
		DevStudio:      ds,
		PRWatch:        watch,
		ProjectScripts: scripts,
		ChatImport:     chatimport.NewService(home, deps.Store),
		Compare:        compare.NewService(deps.Store, deps.Layout.Root),
		ACP:            deps.ACP,
	}
}

func diCodingRoutes(di *DIModuleServices) server.Routes {
	if di == nil {
		return nil
	}
	ph := providershubapi.Handler{Service: di.ProvidersHub}
	qh := quotaapi.Handler{Service: di.Quota}
	fh := failoverapi.Handler{Service: di.Failover, Ops: di.Ops, Settings: di.Store}
	if di.Store != nil {
		fh.Sessions = di.Store
	}
	dech := decisionsapi.Handler{Store: di.Decisions}
	rh := registryapi.Handler{Service: di.Registry, Remote: di.RemoteRegistry}
	if di.Store != nil {
		rh.MCPServers = di.Store
	}
	pvh := privacyapi.Handler{Service: di.Privacy}
	qah := &qaapi.Handler{}
	design := &designapi.Handler{}
	if di.Projects != nil { // a nil *Service in an interface would panic on use
		rh.Projects = di.Projects
		qah.Projects = di.Projects
		design.Folders = di.Projects
	}
	dh := devstudioapi.Handler{
		Service: di.DevStudio,
		StopAllFn: func() int {
			if di.ACP == nil {
				return 0
			}
			return di.ACP.StopAll(context.Background())
		},
	}

	routes := server.Routes{
		{Pattern: "GET /v1/di/providers", Handler: http.HandlerFunc(ph.List)},
		{Pattern: "POST /v1/di/providers/{id}/test", Handler: http.HandlerFunc(ph.TestConnection)},
		{Pattern: "PUT /v1/di/providers/{id}/policy", Handler: http.HandlerFunc(ph.SetPolicy)},

		{Pattern: "GET /v1/di/quota", Handler: http.HandlerFunc(qh.Snapshot)},
		{Pattern: "PUT /v1/di/quota/thresholds", Handler: http.HandlerFunc(qh.UpdateThresholds)},

		{Pattern: "GET /v1/di/failover/policy", Handler: http.HandlerFunc(fh.GetPolicy)},
		{Pattern: "PUT /v1/di/failover/policy", Handler: http.HandlerFunc(fh.SavePolicy)},
		{Pattern: "POST /v1/di/failover/handoff", Handler: http.HandlerFunc(fh.Handoff)},
		{Pattern: "GET /v1/di/failover/waits/{session}", Handler: http.HandlerFunc(fh.GetWait)},
		{Pattern: "DELETE /v1/di/failover/waits/{session}", Handler: http.HandlerFunc(fh.CancelWait)},
		{Pattern: "GET /v1/di/checkpoints/{session}", Handler: http.HandlerFunc(fh.GetCheckpoint)},
		{Pattern: "GET /v1/di/checkpoints/{session}/export", Handler: http.HandlerFunc(fh.ExportCheckpoint)},
		{Pattern: "POST /v1/di/checkpoints/{session}/fork", Handler: http.HandlerFunc(fh.ForkCheckpoint)},
		{Pattern: "GET /v1/di/checkpoints", Handler: http.HandlerFunc(fh.ListCheckpoints)},
		{Pattern: "POST /v1/di/checkpoints/{session}/resume", Handler: http.HandlerFunc(fh.ResumeCheckpoint)},
		{Pattern: "POST /v1/di/checkpoints/{session}/reconcile", Handler: http.HandlerFunc(fh.Reconcile)},

		{Pattern: "GET /v1/di/registry", Handler: http.HandlerFunc(rh.Discover)},
		{Pattern: "POST /v1/di/registry/import", Handler: http.HandlerFunc(rh.Import)},
		{Pattern: "POST /v1/di/registry/backups/{id}/rollback", Handler: http.HandlerFunc(rh.Rollback)},
		{Pattern: "PUT /v1/di/registry/entries/{id}/toggle", Handler: http.HandlerFunc(rh.Toggle)},
		{Pattern: "POST /v1/di/registry/export-rulesync", Handler: http.HandlerFunc(rh.ExportRulesync)},
		{Pattern: "GET /v1/di/registry/remote/servers", Handler: http.HandlerFunc(rh.RemoteServers)},
		{Pattern: "POST /v1/di/registry/mcp/{id}/health", Handler: http.HandlerFunc(rh.MCPHealth)},
		{Pattern: "GET /v1/di/registry/recommendations", Handler: http.HandlerFunc(rh.Recommendations)},
		{Pattern: "GET /v1/di/privacy", Handler: http.HandlerFunc(pvh.GetPolicy)},
		{Pattern: "PUT /v1/di/privacy", Handler: http.HandlerFunc(pvh.SetPolicy)},
		{Pattern: "GET /v1/di/privacy/audit", Handler: http.HandlerFunc(pvh.Audit)},
		{Pattern: "POST /v1/di/privacy/check", Handler: http.HandlerFunc(pvh.Check)},
		{Pattern: "GET /v1/di/projects/{id}/design/tokens", Handler: http.HandlerFunc(design.GetTokens)},
		{Pattern: "PUT /v1/di/projects/{id}/design/tokens", Handler: http.HandlerFunc(design.PutToken)},
		{Pattern: "POST /v1/di/projects/{id}/design/inspect", Handler: http.HandlerFunc(design.Inspect)},
		{Pattern: "GET /v1/di/projects/{id}/qa/suites", Handler: http.HandlerFunc(qah.Suites)},
		{Pattern: "POST /v1/di/projects/{id}/qa/run", Handler: http.HandlerFunc(qah.Run)},
		{Pattern: "POST /v1/di/projects/{id}/qa/debug-prompt", Handler: http.HandlerFunc(qah.DebugPrompt)},
		{Pattern: "GET /v1/di/projects/{id}/decisions", Handler: http.HandlerFunc(dech.List)},
		{Pattern: "POST /v1/di/projects/{id}/decisions/{decisionID}/approve", Handler: http.HandlerFunc(dech.Approve)},

		{Pattern: "GET /v1/di/devstudio", Handler: http.HandlerFunc(dh.Overview)},
		{Pattern: "POST /v1/di/devstudio/propose", Handler: http.HandlerFunc(dh.Propose)},
		{Pattern: "POST /v1/di/devstudio/proposals/{id}/approve", Handler: http.HandlerFunc(dh.Approve)},
		{Pattern: "POST /v1/di/devstudio/proposals/{id}/rollback", Handler: http.HandlerFunc(dh.Rollback)},
		{Pattern: "POST /v1/di/devstudio/proposals/{id}/collect", Handler: http.HandlerFunc(dh.Collect)},
		{Pattern: "POST /v1/di/devstudio/proposals/{id}/activate", Handler: http.HandlerFunc(dh.Activate)},
		{Pattern: "PUT /v1/di/devstudio/repo", Handler: http.HandlerFunc(dh.SetRepo)},
		{Pattern: "POST /v1/di/agents/stop-all", Handler: http.HandlerFunc(dh.StopAllAgents)},
	}
	routes = append(routes, prWatchRoutes(di)...)
	routes = append(routes, projectScriptRoutes(di)...)
	routes = append(routes, chatImportRoutes(di)...)
	return append(routes, compareRoutes(di)...)
}

func decisionStore(store *sqlitestore.Store) *memoryservice.DecisionStore {
	if store == nil {
		return nil
	}
	return memoryservice.NewDecisionStore(store.DB())
}

// NewPrivacy loads the Private Mode policy. A read error still returns a
// usable service that fails closed (on), so the error is only logged.
func NewPrivacy(layout runtimefiles.Layout) *privacy.Service {
	p, err := privacy.New(layout.Root)
	if err != nil {
		log.Printf("private mode: %v", err)
	}
	return p
}

// gatePaidVoice puts Mistral speech behind its own paid API switch.
func gatePaidVoice(hub *providershub.Service, clients ...any) {
	for _, c := range clients {
		client, ok := c.(*mistralvoice.Client)
		if !ok {
			continue
		}
		hub.AddPaidService("mistral", "Mistral voice")
		client.SetSpendGate(func(baseURL string) error {
			if provider.BaseURLIsLoopback(baseURL) {
				return nil
			}
			return hub.RequirePaidAPI("mistral", "Mistral voice")
		})
	}
}

// ConfigurePrivacy enforces the paid API switch at agent launch and voice, and Private
// Mode at agent launch and MCP connect.
func ConfigurePrivacy(manager *acp.Manager, mcp *mcpruntime.Manager, p *privacy.Service, di *DIModuleServices, stt voice.STT, tts voice.TTS) {
	if di != nil && di.ProvidersHub != nil {
		manager.SetLaunchPolicy(di.ProvidersHub)
		gatePaidVoice(di.ProvidersHub, stt, tts)
	}
	if p == nil {
		return
	}
	manager.SetPrivacy(p)
	if mcp != nil {
		mcp.SetPrivacy(p)
	}
}
