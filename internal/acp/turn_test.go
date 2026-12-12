package acp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeAgent answers the requests of the client. Each scenario changes one part:
//   - "full" offers resume, additional directories, and the config options model and
//     thought_level, and session modes in place of a mode option. Its prompt sends a
//     thought, a tool call that needs a permission, a file read request, and a text.
//   - "load" can resume only with session/load, and it replays an update.
//   - "bare" offers no capabilities and no choices.
//   - "auth" fails session/new.
//   - "version" answers with another protocol version.
//   - "exit" ends after initialize.
func fakeAgent(scenario string, input io.Reader, output io.Writer) {
	in := bufio.NewReader(input)
	write := func(v any) {
		data, _ := json.Marshal(v)
		output.Write(append(data, '\n'))
	}
	answer := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	update := func(u map[string]any) {
		write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "s-1", "update": u}})
	}
	options := []map[string]any{
		{"id": "model", "category": "model", "type": "select", "currentValue": "fast", "options": []map[string]any{
			{"value": "fast", "name": "Fast"},
			{"group": "more", "name": "More", "options": []map[string]any{{"value": "deep", "name": "Deep"}}},
		}},
		{"id": "effort", "category": "thought_level", "type": "select", "currentValue": "low", "options": []map[string]any{{"value": "low"}, {"value": "high"}}},
	}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		json.Unmarshal(line, &m)
		switch m.Method {
		case "initialize":
			caps := map[string]any{}
			version := 1
			switch scenario {
			case "full":
				caps = map[string]any{"sessionCapabilities": map[string]any{"resume": map[string]any{}, "additionalDirectories": map[string]any{}}}
			case "load":
				caps = map[string]any{"loadSession": true}
			case "version":
				version = 2
			}
			answer(m.ID, map[string]any{"protocolVersion": version, "agentCapabilities": caps})
			if scenario == "exit" {
				return
			}
		case "session/new", "session/resume":
			if scenario == "auth" {
				write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			result := map[string]any{"sessionId": "s-1"}
			if scenario == "full" {
				result["configOptions"] = options
				result["modes"] = map[string]any{"currentModeId": "ask", "availableModes": []map[string]any{{"id": "ask"}, {"id": "auto"}}}
			}
			answer(m.ID, result)
		case "session/load":
			update(map[string]any{"sessionUpdate": "user_message_chunk", "content": map[string]any{"type": "text", "text": "earlier"}})
			answer(m.ID, nil)
		case "session/set_config_option":
			answer(m.ID, map[string]any{"configOptions": options})
		case "session/set_mode":
			answer(m.ID, nil)
		case "session/prompt":
			update(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "Look first."}})
			if scenario == "full" {
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "rm x", "kind": "execute", "status": "pending"})
				write(map[string]any{"jsonrpc": "2.0", "id": "p1", "method": "session/request_permission", "params": map[string]any{
					"sessionId": "s-1", "toolCall": map[string]any{"toolCallId": "t1"},
					"options": []map[string]any{{"optionId": "yes", "kind": "allow_once"}, {"optionId": "no", "kind": "reject_once"}},
				}})
				in.ReadBytes('\n')
				write(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "fs/read_text_file", "params": map[string]any{"sessionId": "s-1", "path": "/x"}})
				in.ReadBytes('\n')
			}
			update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Done."}})
			answer(m.ID, map[string]any{"stopReason": "end_turn"})
		}
	}
}

// run runs a turn with the fake agent in this process, over pipes. It returns the
// messages that the client sent, by method or by ID.
func run(t *testing.T, scenario string, turn Turn) (map[string]map[string]any, error) {
	t.Helper()
	if turn.Message == "" {
		turn.Message = "Hi"
	}
	agentIn, clientOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	clientIn, agentOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, f := range []*os.File{agentIn, clientOut, clientIn, agentOut} {
			f.Close()
		}
	})
	var mu sync.Mutex
	messages := map[string]map[string]any{}
	client := NewClient(func(line []byte) error {
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Errorf("a sent line is not JSON: %q", line)
		}
		key, _ := m["method"].(string)
		if key == "" {
			key = fmt.Sprint(m["id"])
		}
		mu.Lock()
		messages[key] = m
		mu.Unlock()
		_, err := clientOut.Write(append(line, '\n'))
		return err
	})
	go func() {
		fakeAgent(scenario, agentIn, agentOut)
		agentOut.Close()
	}()
	read := make(chan struct{})
	go func() {
		defer close(read)
		reader := bufio.NewReader(clientIn)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				client.Receive(line)
			}
			if err != nil {
				client.End()
				return
			}
		}
	}()
	err = client.Turn(turn, "test", nil, nil)
	clientOut.Close()
	<-read
	mu.Lock()
	defer mu.Unlock()
	return messages, err
}

func params(m map[string]any) map[string]any {
	p, _ := m["params"].(map[string]any)
	return p
}

// A new session gets the handoff folder as an additional directory and the choices. A
// mode without a mode option is a session mode. The client rejects the permission
// request once, and it offers no file reads.
func TestTurnSetsTheChoicesAndRejectsPermissions(t *testing.T) {
	messages, err := run(t, "full", Turn{Folder: "/data/handoff", Model: "deep", Effort: "high", Mode: "auto", Message: "Fix it"})
	if err != nil {
		t.Fatal(err)
	}
	if dirs := params(messages["session/new"])["additionalDirectories"]; fmt.Sprint(dirs) != "[/data/handoff]" {
		t.Fatalf("additional directories = %v", dirs)
	}
	// The client sets the model first, then the effort.
	if p := params(messages["session/set_config_option"]); p["configId"] != "effort" || p["value"] != "high" {
		t.Fatalf("the last config option = %v", p)
	}
	if p := params(messages["session/set_mode"]); p["modeId"] != "auto" || p["sessionId"] != "s-1" {
		t.Fatalf("set_mode = %v", p)
	}
	if p := params(messages["session/prompt"]); fmt.Sprint(p["prompt"]) != "[map[text:Fix it type:text]]" {
		t.Fatalf("prompt = %v", p)
	}
	if r := fmt.Sprint(messages["p1"]["result"]); r != "map[outcome:map[optionId:no outcome:selected]]" {
		t.Fatalf("the answer to the permission request = %v", r)
	}
	if e := fmt.Sprint(messages["7"]["error"]); !strings.Contains(e, "-32601") {
		t.Fatalf("the answer to the file read = %v", e)
	}
}

// A choice that is the current value sends no request.
func TestTurnKeepsACurrentValue(t *testing.T) {
	messages, err := run(t, "full", Turn{Model: "fast"})
	if err != nil || messages["session/set_config_option"] != nil {
		t.Fatalf("%v\n%v", err, messages)
	}
}

// A turn resumes with session/resume, or else with session/load. An agent that can do
// neither fails the turn before the prompt.
func TestTurnResumes(t *testing.T) {
	for scenario, method := range map[string]string{"full": "session/resume", "load": "session/load"} {
		messages, err := run(t, scenario, Turn{Resume: "s-1", Folder: "/data/handoff"})
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		if p := params(messages[method]); p["sessionId"] != "s-1" || p["additionalDirectories"] != nil || messages["session/new"] != nil {
			t.Fatalf("%s: %v", scenario, messages)
		}
		if p := params(messages["session/prompt"]); p["sessionId"] != "s-1" {
			t.Fatalf("%s: prompt = %v", scenario, p)
		}
	}
	messages, err := run(t, "bare", Turn{Resume: "s-1"})
	if err == nil || !strings.Contains(err.Error(), "cannot resume") || messages["session/prompt"] != nil {
		t.Fatalf("a resume without the capability: %v\n%v", err, messages)
	}
}

// A choice that the agent does not offer fails the turn before the prompt, and the error
// names the values that it offers.
func TestTurnRejectsAChoiceThatTheAgentLacks(t *testing.T) {
	for _, c := range []struct {
		scenario string
		turn     Turn
		want     string
	}{
		{"full", Turn{Model: "huge"}, `no model "huge"; it offers fast, deep`},
		{"full", Turn{Mode: "plan"}, `no permission mode "plan"; it offers ask, auto`},
		{"bare", Turn{Effort: "high"}, "offers no thinking effort choice"},
	} {
		messages, err := run(t, c.scenario, c.turn)
		if err == nil || !strings.Contains(err.Error(), c.want) || messages["session/prompt"] != nil {
			t.Fatalf("%+v: %v\n%v", c.turn, err, messages)
		}
	}
}

// An error of the agent, another protocol version, or an agent that ends early fails the
// turn.
func TestTurnFailures(t *testing.T) {
	for scenario, want := range map[string]string{
		"auth":    "session/new failed: Authentication required",
		"version": "ACP version 2",
		"exit":    "ended before it answered session/new",
	} {
		if _, err := run(t, scenario, Turn{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", scenario, err)
		}
	}
}
