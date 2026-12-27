package acp_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/gluonfield/acp-transport/jsonrpc"
)

// askFakePermission makes a prompt that says "run the command" ask to run it,
// and write JAZ_FAKE_ACP_RAN only if the answer allows it, as an agent's shell
// tool runs only then.
func askFakePermission(t *testing.T, conn jsonrpc.MessageConn, prompt *jsonrpc.Message) bool {
	if strings.Contains(string(prompt.Params), "write through the app") {
		return writeThroughFakeClient(t, conn, prompt)
	}
	if !strings.Contains(string(prompt.Params), "run the command") {
		return false
	}
	req, err := jsonrpc.NewRequest(json.RawMessage(`"fake-permission-1"`), "session/request_permission", map[string]any{
		"sessionId": fakeSessionID,
		"toolCall": map[string]any{
			"toolCallId": "tool-run", "title": "touch ran", "kind": "execute",
			"rawInput": map[string]any{"command": "touch ran\necho done", "description": "Create a file"},
		},
		"options": []map[string]any{
			{"optionId": "always", "name": "Always", "kind": "allow_always"},
			{"optionId": "once", "name": "Yes", "kind": "allow_once"},
			{"optionId": "reject", "name": "No", "kind": "reject_once"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Send(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	stop := "end_turn"
	for {
		msg, err := conn.Receive(context.Background())
		if err != nil {
			os.Exit(0)
		}
		logFakeACPRequest(t, msg)
		if msg.Method == "session/cancel" {
			stop = "cancelled"
		}
		if msg.Method != "" {
			continue
		}
		var answer struct {
			Outcome struct {
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		_ = json.Unmarshal(msg.Result, &answer)
		if answer.Outcome.OptionID == "once" || answer.Outcome.OptionID == "always" {
			if err := os.WriteFile(os.Getenv("JAZ_FAKE_ACP_RAN"), []byte(answer.Outcome.OptionID), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if strings.Contains(string(prompt.Params), "until released") {
			waitForFakeFile(os.Getenv("JAZ_FAKE_ACP_RELEASE_FILE"))
		}
		fakeText(conn, "answered "+answer.Outcome.OptionID)
		sendResult(conn, prompt, map[string]any{"stopReason": stop})
		return true
	}
}

// writeThroughFakeClient asks the app, not the user, to write a file.
func writeThroughFakeClient(t *testing.T, conn jsonrpc.MessageConn, prompt *jsonrpc.Message) bool {
	req, err := jsonrpc.NewRequest(json.RawMessage(`"fake-write-1"`), "fs/write_text_file", map[string]any{
		"sessionId": fakeSessionID, "path": "written.txt", "content": "unasked",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Send(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := conn.Receive(context.Background())
		if err != nil {
			os.Exit(0)
		}
		if msg.Method == "" {
			fakeText(conn, "asked the app to write")
			sendResult(conn, prompt, map[string]any{"stopReason": "end_turn"})
			return true
		}
	}
}
