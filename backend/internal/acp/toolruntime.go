package acp

import (
	"encoding/json"
	"strconv"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/protocol"
)

func acpToolRuntime(meta map[string]any) sessionevents.ACPToolRuntime {
	var out sessionevents.ACPToolRuntime
	if meta == nil {
		return out
	}
	if terminalInfo, ok := meta["terminal_info"].(map[string]any); ok {
		out.TerminalID = metaStringValue(terminalInfo["terminal_id"])
		out.TerminalCwd = metaStringValue(terminalInfo["cwd"])
	}
	if delta, ok := meta["terminal_output_delta"].(map[string]any); ok {
		out.TerminalOutput = metaStringValue(delta["data"])
	}
	if terminalExit, ok := meta["terminal_exit"].(map[string]any); ok {
		if code, ok := metaIntValue(terminalExit["exit_code"]); ok {
			out.TerminalExitCode = &code
		}
		if signal := metaStringValue(terminalExit["signal"]); signal != "" {
			out.TerminalExitSignal = &signal
		}
	}
	if cc, ok := meta["claudeCode"].(map[string]any); ok {
		if response, ok := cc["toolResponse"].(map[string]any); ok {
			out.ElapsedTimeSeconds, _ = metaFloatValue(response["elapsedTimeSeconds"])
		}
	}
	if air := jetbrainsAirMeta(meta); air != nil {
		if tasks, ok := air["asyncTasks"].(map[string]any); ok {
			out.Background, _ = tasks["backgrounded"].(bool)
		}
	}
	return out
}

func jetbrainsAirMeta(meta map[string]any) map[string]any {
	jb, _ := meta["jetbrains"].(map[string]any)
	air, _ := jb["air"].(map[string]any)
	return air
}

// acpCompaction reads jetbrains.air.contextCompaction; nil when absent.
func acpCompaction(meta map[string]any) *protocol.ACPCompaction {
	c, ok := jetbrainsAirMeta(meta)["contextCompaction"].(map[string]any)
	if !ok {
		return nil
	}
	out := &protocol.ACPCompaction{Trigger: metaStringValue(c["trigger"])}
	out.PreTokens, _ = metaIntValue(c["preTokens"])
	out.PostTokens, _ = metaIntValue(c["postTokens"])
	out.DurationMs, _ = metaIntValue(c["durationMs"])
	return out
}

func mergeACPToolRuntime(dst *sessionevents.ACPToolRuntime, src sessionevents.ACPToolRuntime) {
	dst.Background = dst.Background || src.Background
	if src.TerminalID != "" {
		dst.TerminalID = src.TerminalID
	}
	if src.TerminalCwd != "" {
		dst.TerminalCwd = src.TerminalCwd
	}
	if src.ElapsedTimeSeconds != 0 {
		dst.ElapsedTimeSeconds = src.ElapsedTimeSeconds
	}
	if src.TerminalOutput != "" {
		dst.TerminalOutput = tailToolText(dst.TerminalOutput + src.TerminalOutput)
	}
	if src.TerminalExitCode != nil {
		code := *src.TerminalExitCode
		dst.TerminalExitCode = &code
	}
	if src.TerminalExitSignal != nil {
		signal := *src.TerminalExitSignal
		dst.TerminalExitSignal = &signal
	}
}

func metaStringValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	default:
		return ""
	}
}

func metaIntValue(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case json.Number:
		i, err := strconv.Atoi(v.String())
		return i, err == nil
	default:
		return 0, false
	}
}

func metaFloatValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := strconv.ParseFloat(v.String(), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
