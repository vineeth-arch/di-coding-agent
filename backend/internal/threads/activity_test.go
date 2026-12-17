package threads

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

func TestNormalizeTool(t *testing.T) {
	for _, c := range []struct{ name, in, tool, plugin, kind string }{
		{"mcp__plugin_figma_figma__get_screenshot", "", "figma/get_screenshot", "figma", "mcp"},
		{"mcp__claude_ai_Gmail__search", "", "Gmail/search", "Gmail", "mcp"},
		{"Skill", `{"skill":"impeccable"}`, "Skill", "impeccable", "skill"},
		{"Read /a/b.go", "", "Read", "", ""},
		{"jaztools: show_artifact", "", "jaztools/show_artifact", "jaztools", "mcp"},
		{"Run: npm test", "", "Run", "", ""},
		{"codex.started", "", "Subagent", "", ""},
		{"Bash", "", "Bash", "", ""},
		{"", "", "unknown", "", ""},
	} {
		tool, plugin, kind := NormalizeTool(c.name, c.in)
		if tool != c.tool || plugin != c.plugin || kind != c.kind {
			t.Errorf("%q = %q %q %q", c.name, tool, plugin, kind)
		}
	}
}

func TestBuildActivityPlansAndUses(t *testing.T) {
	t0 := time.Now()
	plan := func(id, steps string, at time.Time) storage.Message {
		return storage.Message{CreatedAt: at, Blocks: []storage.Block{{Type: storage.BlockTypeTool, ID: id, Name: "mcp__helper-desk__plan", InputJSON: `{"title":"Build","steps":` + steps + `}`}}}
	}
	records := []storage.Message{
		plan("a", `[{"text":"x","status":"pending"},{"text":"y","status":"pending"}]`, t0),
		plan("b", `[{"text":"x","status":"completed"},{"text":"y","status":"pending"}]`, t0.Add(time.Minute)),
		{Blocks: []storage.Block{{Type: storage.BlockTypeTool, Name: "Skill", InputJSON: `{"skill":"s1"}`}}},
	}
	events := []sessionevents.Event{{Seq: 3, At: t0.Add(time.Hour), Permission: &sessionevents.ACPPermission{ID: "p", Content: "# Ship it\n- [x] a\n- [ ] b"}}}
	a := BuildActivity(records, events)
	if len(a.Plans) != 2 || a.Plans[0].Title != "Ship it" || a.Plans[0].Done != 1 || a.Plans[0].Total != 2 {
		t.Fatalf("plans: %+v", a.Plans)
	}
	if p := a.Plans[1]; p.ID != "tool-b" || p.Done != 1 || p.Total != 2 || p.Markdown != "- [x] x\n- [ ] y" {
		t.Fatalf("tool plan: %+v", p)
	}
	if len(a.Plugins) != 2 || a.Plugins[1].Kind != "skill" || len(a.Tools) != 2 {
		t.Fatalf("uses: %+v %+v", a.Plugins, a.Tools)
	}
	if e := BuildActivity(nil, nil); e.Plans == nil || e.Plugins == nil || e.Tools == nil {
		t.Fatal("nil arrays")
	}
}

func TestSessionActivityFixtureKeys(t *testing.T) {
	raw, err := os.ReadFile("testdata/session_activity.json")
	if err != nil {
		t.Fatal(err)
	}
	var a SessionActivity
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	var want, got map[string]json.RawMessage
	_ = json.Unmarshal(raw, &want)
	out, _ := json.Marshal(a)
	_ = json.Unmarshal(out, &got)
	for k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("fixture key %q lost on round trip", k)
		}
	}
}

func TestBuildActivityEmptyFilesAreArrays(t *testing.T) {
	out, _ := json.Marshal(BuildActivity(nil, nil))
	for _, k := range []string{`"files_read":[]`, `"context_files":[]`} {
		if !strings.Contains(string(out), k) {
			t.Errorf("missing %s in %s", k, out)
		}
	}
}

func TestBuildActivityFilesRead(t *testing.T) {
	tool := func(name, in string) storage.Block {
		return storage.Block{Type: storage.BlockTypeTool, Name: name, InputJSON: in}
	}
	records := []storage.Message{{Blocks: []storage.Block{
		tool("Read", `{"file_path":" /a.go "}`),
		tool("Read", `{"file_path":"/a.go"}`),
		tool("read_file", `{"path":"/b.go"}`),
		tool("Read", `{"file_path":"  "}`),
		tool("Read", `{}`),
		tool("Read", `not json`),
		tool("mcp__fs__read_text_file", `{"path":"/c.go"}`),
		tool("mcp__fs__write_file", `{"path":"/d.go"}`),
		tool("Edit", `{"file_path":"/e.go"}`),
	}}}
	got := BuildActivity(records, nil).FilesRead
	want := []ActivityFile{{"/a.go", 2}, {"/b.go", 1}, {"/c.go", 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}
