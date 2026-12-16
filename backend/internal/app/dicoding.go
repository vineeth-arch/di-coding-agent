package app

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/devstudio"
	"github.com/gluonfield/jaz/backend/internal/failover"
	devstudioapi "github.com/gluonfield/jaz/backend/internal/httpapi/devstudio"
	failoverapi "github.com/gluonfield/jaz/backend/internal/httpapi/failover"
	providershubapi "github.com/gluonfield/jaz/backend/internal/httpapi/providershub"
	quotaapi "github.com/gluonfield/jaz/backend/internal/httpapi/quota"
	registryapi "github.com/gluonfield/jaz/backend/internal/httpapi/registry"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/registry"
	"github.com/gluonfield/jaz/backend/internal/runtimefiles"
	"github.com/gluonfield/jaz/backend/internal/server"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	usagecore "github.com/gluonfield/jaz/backend/internal/usage"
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
}

type DIModuleServices struct {
	ProvidersHub *providershub.Service
	Quota        *quota.Service
	Failover     *failover.Service
	AutoFailover server.AutoFailover
	Registry     *registry.Service
	DevStudio    *devstudio.Service
	ACP          *acp.Manager
}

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

func (r acpFailoverRuntime) SwitchAgent(ctx context.Context, sessionID, providerID, model string) error {
	if r.acp == nil {
		return nil
	}
	targetAgent := strings.ToLower(strings.TrimSpace(providerID))
	agents := r.acp.Agents()
	if len(agents) > 0 && !slices.Contains(agents, targetAgent) {
		if (targetAgent == "ollama" || targetAgent == "lmstudio") && slices.Contains(agents, acp.AgentOpenCode) {
			targetAgent = acp.AgentOpenCode
		}
	}
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		err = r.acp.SwitchAgent(ctx, sessionID, targetAgent)
		if err == nil || !strings.Contains(err.Error(), "become idle") {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err != nil {
		return err
	}
	if model != "" {
		_ = r.acp.SetModel(ctx, sessionID, model, "")
	}
	return nil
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
	return &DIModuleServices{
		ProvidersHub: ph,
		Quota:        qs,
		Failover:     fo,
		AutoFailover: newAutoFailoverHook(deps.Store, fo),
		Registry:     reg,
		DevStudio:    ds,
		ACP:          deps.ACP,
	}
}

func diCodingRoutes(di *DIModuleServices) server.Routes {
	if di == nil {
		return nil
	}
	ph := providershubapi.Handler{Service: di.ProvidersHub}
	qh := quotaapi.Handler{Service: di.Quota}
	fh := failoverapi.Handler{Service: di.Failover}
	rh := registryapi.Handler{Service: di.Registry}
	dh := devstudioapi.Handler{
		Service: di.DevStudio,
		StopAllFn: func() int {
			if di.ACP == nil {
				return 0
			}
			return di.ACP.StopAll(context.Background())
		},
	}

	return server.Routes{
		{Pattern: "GET /v1/di/providers", Handler: http.HandlerFunc(ph.List)},
		{Pattern: "POST /v1/di/providers/{id}/test", Handler: http.HandlerFunc(ph.TestConnection)},
		{Pattern: "PUT /v1/di/providers/{id}/policy", Handler: http.HandlerFunc(ph.SetPolicy)},

		{Pattern: "GET /v1/di/quota", Handler: http.HandlerFunc(qh.Snapshot)},
		{Pattern: "PUT /v1/di/quota/thresholds", Handler: http.HandlerFunc(qh.UpdateThresholds)},

		{Pattern: "GET /v1/di/failover/policy", Handler: http.HandlerFunc(fh.GetPolicy)},
		{Pattern: "PUT /v1/di/failover/policy", Handler: http.HandlerFunc(fh.SavePolicy)},
		{Pattern: "POST /v1/di/failover/handoff", Handler: http.HandlerFunc(fh.Handoff)},
		{Pattern: "GET /v1/di/checkpoints/{session}", Handler: http.HandlerFunc(fh.GetCheckpoint)},
		{Pattern: "GET /v1/di/checkpoints/{session}/export", Handler: http.HandlerFunc(fh.ExportCheckpoint)},
		{Pattern: "POST /v1/di/checkpoints/{session}/fork", Handler: http.HandlerFunc(fh.ForkCheckpoint)},

		{Pattern: "GET /v1/di/registry", Handler: http.HandlerFunc(rh.Discover)},
		{Pattern: "POST /v1/di/registry/import", Handler: http.HandlerFunc(rh.Import)},
		{Pattern: "POST /v1/di/registry/backups/{id}/rollback", Handler: http.HandlerFunc(rh.Rollback)},
		{Pattern: "PUT /v1/di/registry/entries/{id}/toggle", Handler: http.HandlerFunc(rh.Toggle)},
		{Pattern: "POST /v1/di/registry/export-rulesync", Handler: http.HandlerFunc(rh.ExportRulesync)},

		{Pattern: "GET /v1/di/devstudio", Handler: http.HandlerFunc(dh.Overview)},
		{Pattern: "POST /v1/di/devstudio/propose", Handler: http.HandlerFunc(dh.Propose)},
		{Pattern: "POST /v1/di/devstudio/proposals/{id}/approve", Handler: http.HandlerFunc(dh.Approve)},
		{Pattern: "POST /v1/di/devstudio/proposals/{id}/rollback", Handler: http.HandlerFunc(dh.Rollback)},
		{Pattern: "POST /v1/di/agents/stop-all", Handler: http.HandlerFunc(dh.StopAllAgents)},
	}
}
