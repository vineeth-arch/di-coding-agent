package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/acpadapter"
	"github.com/gluonfield/jaz/backend/internal/app"
	appscore "github.com/gluonfield/jaz/backend/internal/apps"
	"github.com/gluonfield/jaz/backend/internal/boards"
	"github.com/gluonfield/jaz/backend/internal/bots"
	"github.com/gluonfield/jaz/backend/internal/browsercontrol"
	"github.com/gluonfield/jaz/backend/internal/cloudsync"
	"github.com/gluonfield/jaz/backend/internal/computercontrol"
	configloader "github.com/gluonfield/jaz/backend/internal/config"
	"github.com/gluonfield/jaz/backend/internal/connections"
	slackconnector "github.com/gluonfield/jaz/backend/internal/connectors/slack"
	"github.com/gluonfield/jaz/backend/internal/coordinator"
	boardsapi "github.com/gluonfield/jaz/backend/internal/httpapi/boards"
	botsapi "github.com/gluonfield/jaz/backend/internal/httpapi/bots"
	hooksapi "github.com/gluonfield/jaz/backend/internal/httpapi/hooks"
	swarmapi "github.com/gluonfield/jaz/backend/internal/httpapi/swarm"
	"github.com/gluonfield/jaz/backend/internal/instructions"
	"github.com/gluonfield/jaz/backend/internal/integrationingest"
	"github.com/gluonfield/jaz/backend/internal/jaztools"
	"github.com/gluonfield/jaz/backend/internal/loops"
	"github.com/gluonfield/jaz/backend/internal/m365copilot"
	"github.com/gluonfield/jaz/backend/internal/managedtool"
	mcpruntime "github.com/gluonfield/jaz/backend/internal/mcp"
	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/memoryservice"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/plugins"
	"github.com/gluonfield/jaz/backend/internal/projectoverview"
	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/runtimeauth"
	"github.com/gluonfield/jaz/backend/internal/runtimefiles"
	"github.com/gluonfield/jaz/backend/internal/safego"
	"github.com/gluonfield/jaz/backend/internal/server"
	"github.com/gluonfield/jaz/backend/internal/serverconfig"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/sessionrecovery"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/backend/internal/swarm"
	"github.com/gluonfield/jaz/backend/internal/terminal"
	"github.com/gluonfield/jaz/backend/internal/threads"
	"github.com/gluonfield/jaz/backend/internal/visualize"
	"github.com/gluonfield/jaz/backend/internal/voice"
	"github.com/gluonfield/jazmem/pkg/jazmem"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

func runServe(args []string) error {
	// Caught from here on: /health answers before startup has finished, and a
	// signal in that window must still shut down cleanly. Startup runs to its
	// end first, as fx skips every stop hook when its start context is cancelled.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	fxApp := fx.New(serveOptions(args)...)
	if err := fxApp.Err(); err != nil {
		return conciseError(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := fxApp.Start(ctx); err != nil {
		return conciseError(err)
	}
	var shutdown fx.ShutdownSignal
	select {
	case shutdown.Signal = <-signals:
	case shutdown = <-fxApp.Wait():
	}
	fmt.Fprintf(os.Stderr, "jaz server stopping signal=%v exit_code=%d\n", shutdown.Signal, shutdown.ExitCode)
	ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := conciseError(fxApp.Stop(ctx))
	if err == nil && shutdown.ExitCode != 0 {
		return errors.New("jaz server stopped after a failure")
	}
	return err
}

func serveOptions(args []string) []fx.Option {
	return []fx.Option{
		fx.StopTimeout(15 * time.Second),
		fx.WithLogger(func() fxevent.Logger { return fxevent.NopLogger }),
		fx.Supply(serveArgs{Args: args}),
		fx.Provide(
			newLogger,
			loadConfig,
			parseServeConfig,
			serverconfig.NewURLs,
			app.NewACPAgentCatalog,
			app.NewRuntimeLayout,
			app.NewStore,
			cloudsync.New,
			projects.New,
			app.NewRuntimeAuthKey,
			app.NewWorkspace,
			app.NewMemory,
			connections.NewCatalog,
			app.NewConnectionMCPConnector,
			app.NewConnectionService,
			app.NewOAuthBroker,
			app.NewConnectionOAuthService,
			app.NewIntegrationRawWriter,
			app.NewMemorySourceQueue,
			app.NewSourceProjectionQueue,
			integrationingest.NewObservers,
			app.NewIntegrationMaterializingWriter,
			app.NewSourceProjectionRunner,
			app.NewWhatsAppProvider,
			app.NewTelegramProvider,
			app.NewConnectionQRService,
			app.NewConnectionConnectService,
			app.NewCalendarMCPTools,
			app.NewGmailMCPTools,
			app.NewWhatsAppMCPTools,
			app.NewTelegramMCPTools,
			app.NewGmailSyncer,
			newMemoryService,
			fx.Annotate(visualize.NewService, fx.From(new(*sqlitestore.Store), new(*sqlitestore.Store), new(*sessionevents.Bus))),
			jaztools.New,
			terminal.New,
			app.NewACPMCPServers,
			app.NewInstructionsStore,
			app.NewPromptBuilder,
			app.NewACPAgentConfigSource,
			app.NewACPAdapterManager,
			app.NewManagedToolManager,
			app.NewMicrosoftCopilotAuth,
			app.NewACPConfig,
			acp.NewManager,
			sessionlock.New,
			sessionevents.New,
			app.NewThreadService,
			app.NewSwarmRuntime,
			fx.Annotate(swarm.New, fx.From(new(*sqlitestore.Store), new(*sqlitestore.Store))),
			swarmapi.NewHandler,
			app.NewBoardService,
			app.NewBoardSessionPublisher,
			computercontrol.NewDesktopBackend,
			app.NewComputerSettingsHandler,
			fx.Annotate(browsercontrol.NewConfiguredBackend, fx.From(new(*sqlitestore.Store))),
			app.NewBrowserSettingsHandler,
			app.NewMCPManager,
			app.NewProviderSource,
			app.NewModelCatalog,
			app.NewVoice,
		),
		app.HTTPModule(),
		fx.Invoke(
			app.StartACPAdapterUpgrades,
			app.StartMobilePush,
			app.CloseMemory,
			app.StartStorageMaintenance,
			app.ConfigureMemoryDreamRunner,
			app.ConfigureMemorySearch,
			app.ConfigureComputerTools,
			app.CloseComputerBackend,
			app.ConfigureBrowserTools,
			app.ConfigureVaultTools,
			app.CloseBrowserBackend,
			app.StartMemoryScheduler,
			app.StartSourceProjectionWorker,
			app.StartPluginRefresh,
			app.StartGmailSync,
			app.StartModelCatalogWarmup,
			app.DeclareMCPServers,
			app.StartCloudSync,
			app.MigrateLegacyProjects,
			wireHandoverDecisions,
			app.ConfigurePrivacy,
			startServer,
		),
	}
}

type serveArgs struct {
	Args []string
}

// Log level comes from JAZ_LOG (debug, info, warn, error); defaults to info.
func newLogger() *log.Logger {
	level := log.InfoLevel
	if raw := os.Getenv("JAZ_LOG"); raw != "" {
		if parsed, err := log.ParseLevel(raw); err == nil {
			level = parsed
		}
	}
	return log.NewWithOptions(os.Stderr, log.Options{ReportTimestamp: true, Level: level})
}

type config struct {
	fx.Out

	Jaz        app.Config
	MCPClients map[string]mcpconfig.OAuthConfig
}

func loadConfig() (config, error) {
	loaded, err := configloader.Load()
	if err != nil {
		return config{}, err
	}
	return config{Jaz: loaded.Jaz, MCPClients: loaded.Jaz.Connections.MCP}, nil
}

func defaultServeAddr() string {
	if addr := strings.TrimSpace(os.Getenv("DICODING_ADDR")); addr != "" {
		return addr
	}
	return "127.0.0.1:5399"
}

func parseServeConfig(args serveArgs) (serverconfig.Config, error) {
	fs := flag.NewFlagSet("di-coding", flag.ContinueOnError)
	addr := fs.String("addr", defaultServeAddr(), "HTTP listen address")
	publicURL := fs.String("public-url", "", "URL shown to Jaz clients")
	allowedOrigins := fs.String("allowed-origins", "", "comma-separated browser client origins")
	previewURLTemplate := fs.String("preview-url-template", "", "isolated preview origin URL containing {id}")
	if err := fs.Parse(args.Args); err != nil {
		return serverconfig.Config{}, err
	}
	cfg := serverconfig.New(*addr, *publicURL)
	for _, origin := range strings.Split(*allowedOrigins, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || parsed.Host == "" || parsed.Path != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
				return serverconfig.Config{}, fmt.Errorf("invalid allowed browser origin")
			}
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
		}
	}
	cfg.PreviewURLTemplate = strings.TrimSpace(*previewURLTemplate)
	return cfg, nil
}

func newMemoryService(cfg app.Config, memory *jazmem.Memory, store *sqlitestore.Store, localProjects *projects.Service, logger *log.Logger, urls serverconfig.URLs) *memoryservice.Service {
	scheduler := memoryservice.NewScheduler(memory, cfg.Memory.Scheduler, logger)
	svc := memoryservice.New(memory, store, scheduler, urls.JazmemMCP)
	svc.SetDecisions(memoryservice.NewDecisionStore(store.DB()), decisionProjects{sessions: store, projects: localProjects})
	if localProjects != nil {
		svc.SetQA(localProjects)
	}
	return svc
}

// decisionProjects resolves the project a chat belongs to, so decision tools
// only ever read and write that project.
type decisionProjects struct {
	sessions interface {
		LoadSession(string) (storage.Session, error)
	}
	projects *projects.Service
}

func (d decisionProjects) ProjectForSession(_ context.Context, id string) (string, error) {
	session, err := d.sessions.LoadSession(id)
	if err != nil {
		return "", err
	}
	return d.projects.ProjectOf(session)
}

// wireHandoverDecisions lets model-switch handovers carry the project's
// approved and proposed decisions.
func wireHandoverDecisions(manager *acp.Manager, store *sqlitestore.Store, localProjects *projects.Service) {
	manager.SetDecisionLister(handoverDecisions{
		store:    memoryservice.NewDecisionStore(store.DB()),
		projects: decisionProjects{sessions: store, projects: localProjects},
	})
}

type handoverDecisions struct {
	store    *memoryservice.DecisionStore
	projects decisionProjects
}

func (h handoverDecisions) ListForSession(ctx context.Context, sessionID string) ([]acp.HandoverDecision, error) {
	projectID, err := h.projects.ProjectForSession(ctx, sessionID)
	if err != nil || projectID == "" {
		return nil, err
	}
	var out []acp.HandoverDecision
	for _, status := range []string{memoryservice.DecisionApproved, memoryservice.DecisionProposed} {
		ds, err := h.store.List(ctx, projectID, status, 20)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			out = append(out, acp.HandoverDecision{Title: d.Title, Status: d.Status, Rationale: d.Rationale})
		}
	}
	return out, nil
}

func conciseError(err error) error {
	if err == nil {
		return nil
	}
	// A network error keeps its wrappers: its own text names the address.
	if opErr, ok := errors.AsType[*net.OpError](err); ok {
		return opErr
	}
	for unwrapped := errors.Unwrap(err); unwrapped != nil; unwrapped = errors.Unwrap(err) {
		err = unwrapped
	}
	text := err.Error()
	if i := strings.LastIndex(text, "): "); i >= 0 {
		text = text[i+3:]
	}
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return fmt.Errorf("%s", line)
		}
	}
	return err
}

func startServer(
	lc fx.Lifecycle,
	layout runtimefiles.Layout,
	store *sqlitestore.Store,
	cloud *cloudsync.Service,
	localProjects *projects.Service,
	bridge *app.MachineBridgeSupervisor,
	manager *acp.Manager,
	adapters *acpadapter.Manager,
	managedTools *managedtool.Manager,
	msCopilot *m365copilot.AuthService,
	locks *sessionlock.Locks,
	events *sessionevents.Bus,
	inst instructions.Store,
	prompts *coordinator.Builder,
	installed *plugins.Store,
	mcpManager *mcpruntime.Manager,
	workspace app.Workspace,
	stt voice.STT,
	tts voice.TTS,
	providerSource provider.Source,
	modelCatalog *modelcatalog.Service,
	logger *log.Logger,
	cfg app.Config,
	catalog acp.AgentCatalog,
	serverConfig serverconfig.Config,
	boardService *boards.Service,
	boardPublisher *boards.SessionPublisher,
	memory *memoryservice.Service,
	sourceProjectionQueue app.SourceProjectionQueue,
	memorySourceQueue app.MemorySourceQueue,
	jazTools *jaztools.Service,
	appsService *appscore.Service,
	terminals *terminal.Manager,
	threadService *threads.Service,
	swarmService *swarm.Service,
	swarmHandler *swarmapi.Handler,
	runtimeAuthKey app.RuntimeAuthKey,
	routes server.Routes,
	threadRoutes server.ThreadRoutes,
	publicRoutes server.PublicRoutes,
	recordObservers *integrationingest.Observers,
	ingestWriter integrationingest.MaterializingWriter,
	di *app.DIModuleServices,
	shutdowner fx.Shutdowner,
) error {
	authKey := string(runtimeAuthKey)
	var autoFailover server.AutoFailover
	if di != nil {
		autoFailover = di.AutoFailover
	}
	handler := &server.Server{
		Store:                 store,
		Cloud:                 cloud,
		Projects:              localProjects,
		Routes:                routes,
		ThreadRoutes:          threadRoutes,
		PublicRoutes:          publicRoutes,
		ACP:                   manager,
		AutoFailover:          autoFailover,
		ACPAdapters:           adapters,
		ManagedTools:          managedTools,
		MicrosoftCopilot:      msCopilot,
		MCP:                   mcpManager,
		Locks:                 locks,
		Events:                events,
		Threads:               threadService,
		STT:                   stt,
		TTS:                   tts,
		ModelCatalog:          modelCatalog,
		Providers:             providerSource,
		AgentCatalog:          catalog,
		AuthKey:               authKey,
		InstanceID:            os.Getenv("JAZ_INSTANCE_ID"),
		Version:               version,
		ServerConfig:          serverConfig,
		Instructions:          inst,
		Prompts:               prompts,
		PluginsDir:            installed.ActivePluginsDir,
		Root:                  store.RootDir(),
		Workspace:             string(workspace),
		Log:                   logger.WithPrefix("server"),
		Memory:                memory,
		JazTools:              jazTools,
		SourceProjectionQueue: sourceProjectionQueue.Queue,
		MemorySourceQueue:     memorySourceQueue.Queue,
		Terminal:              terminals,
	}
	if di != nil {
		handler.TurnFinished = di.BindServer(handler)
	}
	manager.Events = events
	lc.Append(fx.Hook{
		OnStop: func(context.Context) error {
			terminals.Close()
			return nil
		},
	})
	loopRunner := server.NewLoopRunner(handler)
	loopMemoryPaths := loops.NewMemoryPaths(loops.AutomationsDir(store.RootDir()))
	loopService := loops.NewService(store, loopRunner, logger,
		loops.WithMemoryPaths(loopMemoryPaths),
		// Board assignment is what gives a loop its board app: no boards, no section.
		loops.WithArtifactSurface(boardService.LoopArtifactSurface),
		loops.WithRunCheck(boardService.RequireRunPublished),
		loops.WithModelCheck(loopRunner.CheckModel),
		loops.WithWorkspace(cloud.ActiveWorkspaceID),
		loops.WithProjects(localProjects),
	)
	loopService.Changed = localProjects.Changed
	manager.Projects = localProjects
	if bridge != nil {
		handler.MachineStatus = bridge.Status
		localProjects.CloudFolders = bridge.ProjectFolders
	}
	botService := bots.NewService(store, layout.Bots, inst, manager, handler, handler, loopService, events, logger).WithWorkspace(cloud.ActiveWorkspaceID)
	loopService.Notice = botService.Notice
	mcpManager.AppVisible = botService.AppVisible
	jazTools.SetLoops(loopService,
		loops.WithBoards(boardService.LoopBoards()),
		loops.WithAgentNames(manager.Agents),
		loops.WithEvents(store, events),
		loops.WithOwner(botService.RoutineOwner),
		loops.WithScope(botService.BotOf),
	)
	jazTools.SetBots(bots.NewMCPTools(botService))
	jazTools.SetApps(appsService)
	boardService.WithApps(appsService)
	handler.Routes = append(handler.Routes, app.BoardRoutes(boardsapi.NewHandler(boardService, loopService, cloud))...)
	handler.Routes = append(handler.Routes, app.BotRoutes(botsapi.NewHandler(botService, events))...)
	handler.Routes = append(handler.Routes, app.ProjectOverviewRoutes(&projectoverview.Service{
		Projects: localProjects,
		Store:    store,
		Bots:     botService,
		Routines: loopService,
		Apps:     appsService,
		Live:     manager,
		Events:   events,
	})...)
	handler.PublicRoutes = append(handler.PublicRoutes, app.HookRoute(hooksapi.NewHandler(loopService)))
	handler.RoutineOwner = botService.RoutineOwner
	recordObservers.Add(loopService.HandleIncoming)
	jazTools.SetThreads(threadService)
	jazTools.SetSwarm(swarmService, manager)
	handler.ThreadRoutes = append(handler.ThreadRoutes, app.SwarmRoutes(swarmHandler)...)
	jazTools.SetProjects(&projects.MCPTools{Projects: localProjects, Sessions: store, Cloud: cloud})
	jazTools.SetAgents(manager)
	handler.Loops = loopService
	handler.Boards = boardService
	manager.PublishWidget = func(req acp.WidgetPublishRequest) (acp.WidgetPublishResult, error) {
		published, err := boardPublisher.PublishForSession(context.Background(), req.SessionID, boards.PublishInput{
			Title:    req.Title,
			SizeHint: req.SizeHint,
			HTML:     req.HTML,
		})
		if err != nil {
			return acp.WidgetPublishResult{}, err
		}
		return acp.WidgetPublishResult{
			WidgetID: published.App.ID,
			Title:    published.App.Title,
			Version:  published.App.CurrentVersion,
			SizeHint: published.SizeHint,
			Warnings: published.Warnings,
		}, nil
	}
	manager.TurnEnding = botService.TurnEnding
	manager.TurnFinished = func(ctx context.Context, job acp.Job) {
		handler.HandleACPTurnFinished(ctx, job)
		if err := sessionrecovery.Forget(store, job.ID); err != nil {
			logger.Error("clear chat resume count", "session", job.ID, "error", err)
		}
		botService.TurnEnded(job.ID)
	}
	manager.ThreadStarted = handler.TitleThread
	srv := &http.Server{
		Addr:              serverConfig.Addr,
		Handler:           handler.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	var stopLoops context.CancelFunc
	// The idle stopper finishes any stop it began before the manager closes.
	idleStopped := make(chan struct{})
	worktreesStopped := make(chan struct{})
	// Routines start once restart recovery has resumed the turns and queues
	// that hold their runs, so a run goes on or catches up, never both.
	recovered := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			fmt.Printf("jaz server listening on %s\n", serverconfig.DisplayAddr(serverConfig.Addr))
			fmt.Printf("client: %s\n", serverconfig.ClientBaseURL(serverConfig))
			fmt.Printf("client key: %s\n", runtimeauth.Path(store.RootDir()))
			fmt.Printf("root: %s\n", store.RootDir())
			fmt.Printf("workspace: %s\n", workspace)
			if err := loopMemoryPaths.EnsureDir(); err != nil {
				logger.WithPrefix("loops").Warn("loop memory directory unavailable", "path", loopMemoryPaths.Dir(), "error", err)
			}
			if err := loopService.EnsureMemoryPaths(); err != nil {
				return err
			}
			if err := boardService.AdoptLegacyHTML(ctx); err != nil {
				logger.WithPrefix("boards").Warn("converting board tiles to apps failed", "error", err)
			}
			// Events and webhooks can arrive before the scheduler's first tick.
			if err := loopService.GuardAway(); err != nil {
				logger.WithPrefix("loops").Error("away guard failed", "error", err)
			}
			listener, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				return err
			}
			go serveHTTP(srv, listener, shutdowner)
			handler.WarmSlowACPAuth()
			if err := botService.Declare(ctx, cfg.Bots); err != nil {
				_ = listener.Close()
				_ = srv.Close()
				manager.Close()
				return err
			}
			if err := botService.EnsureMain(ctx); err != nil {
				logger.WithPrefix("bots").Error("creating the main bot failed", "error", err)
			}
			loopCtx, cancelLoops := context.WithCancel(context.Background())
			stopLoops = cancelLoops
			go func() {
				defer close(idleStopped)
				manager.StopIdleProcesses(loopCtx, acp.DefaultIdleTimeouts)
			}()
			slackSync := &integrationingest.SlackSyncer{
				Store:      store,
				Writer:     ingestWriter,
				Wanted:     func() bool { return loopService.Watching(loops.TriggerSlack) },
				APIBaseURL: slackconnector.APIBaseURL,
			}
			safego.Go(logger, "slack sync", func() {
				slackSync.Run(loopCtx, time.Minute, func(err error) {
					logger.WithPrefix("slack-sync").Warn("slack sync failed", "error", err)
				})
			}, nil)
			safego.Go(logger, "loop scheduler", func() {
				// Ownerless loops get their bots before the scheduler can run them.
				if err := botService.AdoptLoops(loopCtx); err != nil {
					logger.WithPrefix("bots").Error("adopting loops failed", "error", err)
				}
				select {
				case <-recovered:
				case <-loopCtx.Done():
					return
				}
				if err := loops.StartScheduler(loopCtx, loopService, 30*time.Second, handler.ResumeLoopRuns); err != nil && loopCtx.Err() == nil {
					logger.WithPrefix("loops").Error("scheduler stopped", "error", err)
				}
			}, nil)
			go func() {
				defer close(worktreesStopped)
				select {
				case <-recovered:
					app.RunWorktreeMaintenance(loopCtx, store, handler.Workspace, handler.PruneManagedWorktrees, logger.WithPrefix("worktrees"))
				case <-loopCtx.Done():
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			// One budget, inside fx's 15s, for everything that waits on an agent.
			bounded, cancel := context.WithTimeout(ctx, 13*time.Second)
			defer cancel()
			if stopLoops != nil {
				stopLoops()
				jobs, cancelJobs := context.WithTimeout(bounded, 6*time.Second)
				acp.Await(jobs, logger, "stopping idle agents", idleStopped)
				acp.Await(jobs, logger, "worktree maintenance", worktreesStopped)
				cancelJobs()
			}
			manager.CloseContext(bounded)
			return stopHTTPServer(ctx, srv)
		},
	})
	// First: a leftover agent must not work beside the one that resumes its turn.
	manager.SweepLeftoverAgents()
	// Before turns resume or routes serve: close approvals a dead process left open.
	if swept, err := manager.SweepOrphanPermissions(); err != nil {
		logger.Error("orphaned permission sweep failed", "error", err)
	} else if swept > 0 {
		logger.Info("cancelled orphaned permission requests", "count", swept)
	}
	app.StartMCPManager(lc, mcpManager, manager)
	app.StartBotTaskWatch(lc, botService, recovered)
	app.StartSessionRecovery(lc, store, handler, locks, events, logger, func(ctx context.Context) error {
		defer close(recovered)
		return errors.Join(handler.ResumeQueuedTurns(), botService.WatchAll())
	})
	app.StartSwarm(lc, swarmService, handler.NotifyQueuedThread)
	// Appended last so that it stops first.
	lc.Append(fx.Hook{OnStop: func(context.Context) error {
		handler.BeginDrain()
		manager.Drain()
		return nil
	}})
	return nil
}

func serveHTTP(srv *http.Server, listener net.Listener, shutdowner fx.Shutdowner) {
	if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "serve:", err)
		_ = shutdowner.Shutdown(fx.ExitCode(1))
	}
}

func stopHTTPServer(ctx context.Context, srv *http.Server) error {
	done := make(chan error, 1)
	go func() { done <- srv.Shutdown(ctx) }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-time.After(750 * time.Millisecond):
		return closeHTTPServer(srv)
	case <-ctx.Done():
		return closeHTTPServer(srv)
	}
}

func closeHTTPServer(srv *http.Server) error {
	if err := srv.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
