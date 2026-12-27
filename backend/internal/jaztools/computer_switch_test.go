package jaztools

import (
	"context"
	"github.com/gluonfield/jaz/backend/internal/boards"
	"github.com/gluonfield/jaz/backend/internal/canvas"
	"github.com/gluonfield/jaz/backend/internal/computercontrol"
	"github.com/gluonfield/jaz/backend/internal/connections"
	"github.com/gluonfield/jaz/backend/internal/loops"
	"github.com/gluonfield/jaz/backend/internal/memoryservice"
	"github.com/gluonfield/jaz/backend/internal/plugins"
	"github.com/gluonfield/jaz/backend/internal/runtimefiles"
	"github.com/gluonfield/jaz/backend/internal/serverconfig"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	jazsettings "github.com/gluonfield/jaz/backend/internal/settings"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/backend/internal/visualize"
	"github.com/gluonfield/jazmem/pkg/jazmem"
	"path/filepath"
	"testing"
)

func TestComputerToolsFollowEnabledSetting(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := jazsettings.SaveComputerSettings(store, jazsettings.ComputerSettings{Enabled: false}); err != nil {
		t.Fatal(err)
	}

	memory, err := jazmem.Open(jazmem.Config{Root: t.TempDir(), DBPath: filepath.Join(t.TempDir(), "memory.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = memory.Close() })

	events := sessionevents.New()
	service := New(
		memoryservice.New(memory, store, fakeScheduler{}, "http://127.0.0.1:5299/mcp/jazmem"),
		serverconfig.URLs{JazToolsMCP: "http://127.0.0.1:5299/mcp/jaztools"},
		events,
		store,
		store,
		&boards.SessionPublisher{Service: newTestBoards(store), Sessions: store, Loops: store},
		testCalendarTools(t, store),
		testGmailTools(t, store),
		connections.NewWhatsAppMCPTools(store, nil, nil),
		connections.NewTelegramMCPTools(store, nil, nil),
		connections.NewService(connections.NewCatalog(nil), store),
		plugins.New(runtimefiles.New(t.TempDir())),
		visualize.NewService(store, store, events, canvas.NewService(runtimefiles.New(store.RootDir()))),
	)
	service.SetLoops(loops.NewService(store, &fakeExecutor{started: make(chan loops.Run, 1)}, nil))
	service.SetComputer(store, fakeComputer{})
	session, closeSession := connectClient(t, service.Server())
	defer closeSession()
	count := func() int {
		tools, err := session.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(tools.Tools)
	}
	off := count()
	for _, enabled := range []bool{true, false} {
		if _, err := jazsettings.SaveComputerSettings(store, jazsettings.ComputerSettings{Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		service.Sync()
		if more := count() > off; more != enabled {
			t.Fatalf("computer tools advertised = %v with the switch %v", more, enabled)
		}
	}
}

type fakeComputer struct{}

func (fakeComputer) Call(context.Context, computercontrol.ActionInput) (computercontrol.ActionOutput, error) {
	return computercontrol.ActionOutput{}, nil
}
