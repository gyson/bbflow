package server

import (
	"context"
	"strings"
	"testing"

	"bbflow/internal/plugin"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"
)

// A synthetic recording of one chat turn in a PTY: the echo of the command with shell
// escapes, then stream-json lines with CR LF line ends.
const chatRecording = "\x1b[?2004hdemo% exec claude -p --output-format stream-json --verbose -- \"$(cat 'FILE')\"\r\n\x1b[?2004l\r" +
	`{"type":"system","subtype":"init","session_id":"s-1","tools":["Bash"]}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"Look first."}]}}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go   test ./...","description":"Run tests"}}]}}` + "\r\n" +
	`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"This command requires approval"}]}}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"a.go"}}]}}` + "\r\n" +
	`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"package a"}]}]}}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"text","text":"The tests need approval."}]}}` + "\r\n" +
	`{"type":"result","subtype":"success","is_error":false,"duration_ms":2100,"result":"The tests need approval.","session_id":"s-1","permission_denials":[{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}]}` + "\r\n"

func TestParseChatTurn(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(chatRecording), &turn)
	if turn.Native != "s-1" || !turn.Result || turn.Reply != "The tests need approval." || turn.DurationMS != 2100 || turn.Problem != "" {
		t.Fatalf("turn = %+v", turn)
	}
	// The result repeats the last text, so the steps end with the tools.
	if len(turn.Steps) != 3 {
		t.Fatalf("steps = %+v", turn.Steps)
	}
	if s := turn.Steps[0]; s.Kind != protocol.ChatThinking || s.Text != "Look first." {
		t.Fatalf("thinking = %+v", s)
	}
	if s := turn.Steps[1]; s.Kind != protocol.ChatTool || s.Name != "Bash" || s.Input != "go test ./..." || !s.Done || !s.Error || s.Output != "This command requires approval" {
		t.Fatalf("bash = %+v", s)
	}
	if s := turn.Steps[2]; s.Input != "a.go" || s.Output != "package a" || s.Error {
		t.Fatalf("read = %+v", s)
	}
	if len(turn.Denials) != 1 || turn.Denials[0] != "Bash: go test ./..." {
		t.Fatalf("denials = %v", turn.Denials)
	}
}

// A live turn has no result yet. A turn that failed before its stream keeps the output
// of the CLI as its problem, without the echo of the command.
func TestParseChatTurnWithoutResult(t *testing.T) {
	live := chatRecording[:strings.Index(chatRecording, `{"type":"user"`)]
	var turn protocol.ChatTurn
	parseChatTurn([]byte(live), &turn)
	if turn.Result || len(turn.Steps) != 2 || turn.Steps[1].Done || turn.Problem != "" {
		t.Fatalf("live turn = %+v", turn)
	}
	var failed protocol.ChatTurn
	parseChatTurn([]byte("demo% exec claude -p -- \"$(cat 'FILE')\"\r\nError: Invalid API key\r\n"), &failed)
	if failed.Result || failed.Problem != "Error: Invalid API key" {
		t.Fatalf("failed turn = %+v", failed)
	}
}

// A synthetic recording of one Codex turn in a PTY, in the form of codex exec --json
// 0.174.0. Codex rejects the approval request of the second command, and its log line
// comes before the end of that command.
const codexRecording = "demo% exec codex --no-alt-screen exec --json -- \"$(cat 'FILE')\"\r\n" +
	"WARNING: This thread is configured to ask a human for approval.\r\n" +
	`{"type":"thread.started","thread_id":"th-1"}` + "\r\n" +
	`{"type":"turn.started"}` + "\r\n" +
	`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"I will look first."}}` + "\r\n" +
	`{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc 'ls -a'","aggregated_output":"","exit_code":null,"status":"in_progress"}}` + "\r\n" +
	`{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc 'ls -a'","aggregated_output":"a.go\n","exit_code":0,"status":"completed"}}` + "\r\n" +
	`{"type":"item.started","item":{"id":"item_2","type":"command_execution","command":"/bin/zsh -lc 'touch x.txt'","aggregated_output":"","exit_code":null,"status":"in_progress"}}` + "\r\n" +
	"\x1b[2m2026-12-10T07:16:21Z\x1b[0m \x1b[31mERROR\x1b[0m codex_core::tools::router: error=exec_command failed: CreateProcess { message: \"Rejected(\\\"approval request failed\\\")\" }\r\n" +
	`{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"/bin/zsh -lc 'touch x.txt'","aggregated_output":"","exit_code":null,"status":"failed"}}` + "\r\n" +
	`{"type":"item.completed","item":{"id":"item_3","type":"file_change","changes":[{"path":"b.go","kind":"add"}],"status":"completed"}}` + "\r\n" +
	`{"type":"item.completed","item":{"id":"item_4","type":"agent_message","text":"I could not create x.txt."}}` + "\r\n" +
	`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5}}` + "\r\n"

func TestParseCodexTurn(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(codexRecording), &turn)
	if turn.Native != "th-1" || !turn.Result || turn.ReplyError || turn.Reply != "I could not create x.txt." || turn.Problem != "" {
		t.Fatalf("turn = %+v", turn)
	}
	// The last agent message is the reply, so it is not a step.
	if len(turn.Steps) != 4 {
		t.Fatalf("steps = %+v", turn.Steps)
	}
	if s := turn.Steps[0]; s.Kind != protocol.ChatText || s.Text != "I will look first." {
		t.Fatalf("text = %+v", s)
	}
	if s := turn.Steps[1]; s.Name != "Shell" || s.Input != "ls -a" || !s.Done || s.Error || s.Output != "a.go\n" {
		t.Fatalf("ls = %+v", s)
	}
	if s := turn.Steps[2]; s.Input != "touch x.txt" || !s.Done || !s.Error {
		t.Fatalf("touch = %+v", s)
	}
	if s := turn.Steps[3]; s.Name != "file_change" || !strings.Contains(s.Input, "b.go") || !s.Done {
		t.Fatalf("file change = %+v", s)
	}
	if len(turn.Denials) != 1 || turn.Denials[0] != "Shell: touch x.txt" {
		t.Fatalf("denials = %v", turn.Denials)
	}
	live := codexRecording[:strings.Index(codexRecording, `{"type":"item.completed","item":{"id":"item_1"`)]
	var running protocol.ChatTurn
	parseChatTurn([]byte(live), &running)
	if running.Result || len(running.Steps) != 2 || running.Steps[1].Done {
		t.Fatalf("live turn = %+v", running)
	}
	var failed protocol.ChatTurn
	parseChatTurn([]byte(`{"type":"thread.started","thread_id":"th-2"}`+"\n"+`{"type":"turn.failed","error":{"message":"usage limit"}}`+"\n"), &failed)
	if !failed.Result || !failed.ReplyError || failed.Reply != "usage limit" {
		t.Fatalf("failed turn = %+v", failed)
	}
}

// A synthetic recording of one pi turn in a PTY, in the form of pi -p --mode json 1.8.0,
// without the message_update events.
const piRecording = "demo% exec pi --tui-mode regular -p --mode json -- \"$(cat 'FILE')\"\r\n" +
	`{"type":"session","version":3,"id":"pi-1","cwd":"/work"}` + "\r\n" +
	`{"type":"agent_start"}` + "\r\n" +
	`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"Run ls"}]}}` + "\r\n" +
	`{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking","thinking":"List first."},{"type":"toolCall","id":"call_1|fc_1","name":"bash","arguments":{"command":"ls","timeout":null}}],"stopReason":"toolUse"}}` + "\r\n" +
	`{"type":"tool_execution_start","toolCallId":"call_1|fc_1","toolName":"bash","args":{"command":"ls"}}` + "\r\n" +
	`{"type":"tool_execution_end","toolCallId":"call_1|fc_1","toolName":"bash","result":{"content":[{"type":"text","text":"a.txt\n"}]},"isError":false}` + "\r\n" +
	`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"` + "`ls`" + ` listed a.txt."}],"stopReason":"stop"}}` + "\r\n" +
	`{"type":"agent_end","messages":[]}` + "\r\n" +
	`{"type":"agent_settled","aborted":false}` + "\r\n"

func TestParsePiTurn(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(piRecording), &turn)
	if turn.Native != "pi-1" || !turn.Result || turn.ReplyError || turn.Reply != "`ls` listed a.txt." || turn.Problem != "" {
		t.Fatalf("turn = %+v", turn)
	}
	if len(turn.Steps) != 2 || turn.Steps[0].Kind != protocol.ChatThinking {
		t.Fatalf("steps = %+v", turn.Steps)
	}
	if s := turn.Steps[1]; s.Name != "bash" || s.Input != "ls" || !s.Done || s.Error || s.Output != "a.txt\n" {
		t.Fatalf("bash = %+v", s)
	}
	var failed protocol.ChatTurn
	parseChatTurn([]byte(`{"type":"session","id":"pi-2"}`+"\n"+`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"No API key"}}`+"\n"+`{"type":"agent_end","messages":[]}`+"\n"), &failed)
	if !failed.Result || !failed.ReplyError || failed.Reply != "No API key" {
		t.Fatalf("failed turn = %+v", failed)
	}
}

// A synthetic recording of one Antigravity turn in a PTY, in the form of agy
// --output-format stream-json 1.5.28. The first command is denied, and the text of the
// reply comes in parts.
const agyRecording = "demo% exec agy --mode accept-edits --output-format stream-json --print=\"$(cat 'FILE')\"\r\n" +
	`{"event":"init","conversation_id":"agy-1","init":{"cwd":"/work","tools":["run_command"]}}` + "\r\n" +
	`{"event":"step_update","step_update":{"conversation_id":"agy-1","step_index":0,"state":"DONE","step_type":"user_input"}}` + "\r\n" +
	`{"event":"step_update","step_update":{"conversation_id":"agy-1","step_index":1,"state":"DONE","step_type":"agent_response"}}` + "\r\n" +
	`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"rm x"}}}}` + "\r\n" +
	`{"event":"step_update","step_update":{"step_index":2,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"rm x"},"error":{"type":"TOOL_ERROR","message":"permission check failed: user denied permission to run command"}}}}` + "\r\n" +
	`{"event":"step_update","step_update":{"step_index":3,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"ls"},"output":"Command exited with code 0.\n\nCommand output:\na.txt\r\n"}}}` + "\r\n" +
	`{"event":"step_update","step_update":{"step_index":4,"state":"ACTIVE","step_type":"agent_response","text_delta":"I could not "}}` + "\r\n" +
	`{"event":"step_update","step_update":{"step_index":4,"state":"DONE","step_type":"agent_response","text_delta":"remove x.\n"}}` + "\r\n" +
	"jetski: a tool required the \"command\" permission that headless mode cannot prompt for\r\n" +
	`{"event":"result","result":{"conversation_id":"agy-1","status":"SUCCESS","response":"I could not remove x.\n","duration_seconds":2.5,"denied_actions":[{"action":"command","display_name":"Bash"}]}}` + "\r\n"

func TestParseAgyTurn(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(agyRecording), &turn)
	if turn.Native != "agy-1" || !turn.Result || turn.ReplyError || turn.Reply != "I could not remove x." || turn.DurationMS != 0 || turn.Problem != "" {
		t.Fatalf("turn = %+v", turn)
	}
	// The result repeats the text of the last response, so the steps end with the tools.
	if len(turn.Steps) != 2 {
		t.Fatalf("steps = %+v", turn.Steps)
	}
	if s := turn.Steps[0]; s.Name != "run_command" || s.Input != "rm x" || !s.Done || !s.Error {
		t.Fatalf("rm = %+v", s)
	}
	if s := turn.Steps[1]; s.Input != "ls" || !s.Done || s.Error || !strings.Contains(s.Output, "a.txt") {
		t.Fatalf("ls = %+v", s)
	}
	if len(turn.Denials) != 1 || turn.Denials[0] != "run_command: rm x" {
		t.Fatalf("denials = %v", turn.Denials)
	}
	live := agyRecording[:strings.Index(agyRecording, `{"event":"step_update","step_update":{"step_index":4,"state":"DONE"`)]
	var running protocol.ChatTurn
	parseChatTurn([]byte(live), &running)
	if running.Result || len(running.Steps) != 3 || running.Steps[2].Text != "I could not" {
		t.Fatalf("live turn = %+v", running)
	}
}

func TestChatTranscript(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(codexRecording), &turn)
	text := chatTranscript(turn)
	for _, want := range []string{"- Tool Shell: `ls -a`\n", "- Tool Shell: `touch x.txt` (failed)\n", "## Reply\n\nI could not create x.txt.\n", "- `Shell: touch x.txt`\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("transcript has no %q:\n%s", want, text)
		}
	}
}

func builtinManifest(id plugin.ID) plugin.Manifest {
	for _, manifest := range builtin.Manifests() {
		if manifest.ID == id {
			return manifest
		}
	}
	return plugin.Manifest{}
}

func TestChatCommand(t *testing.T) {
	m := builtinManifest("claude")
	if _, err := chatCommand(m, "claude", "", "", 0); err == nil {
		t.Fatal("a chat turn without a message started")
	}
	first, err := chatCommand(m, "claude --model sonnet", "", "", 7)
	if err != nil || first != "claude --model sonnet -p --output-format stream-json --verbose" {
		t.Fatalf("first turn = %q, %v", first, err)
	}
	next, _ := chatCommand(m, "claude", "s-1", "/data/handoff/x", 7)
	if next != "claude -p --output-format stream-json --verbose --resume s-1" {
		t.Fatalf("next turn = %q", next)
	}
	if _, err := chatCommand(plugin.Manifest{Session: &plugin.SessionSpec{}}, "pi", "", "", 7); err == nil {
		t.Fatal("a tool without chat started a chat turn")
	}
	// A new native session after another tool can read the handoff folder.
	switched, _ := chatCommand(m, "claude", "", "/data/handoff/x", 7)
	if switched != "claude -p --output-format stream-json --verbose --add-dir /data/handoff/x" {
		t.Fatalf("switched turn = %q", switched)
	}
	// The chat turn of agy passes the message with --print in place of
	// --prompt-interactive.
	agy := builtinManifest("agy")
	agyCommand, _ := chatCommand(agy, "agy --mode plan", "", "/data/handoff/x", 7)
	if agyCommand != "agy --mode plan --output-format stream-json --add-dir /data/handoff/x" {
		t.Fatalf("agy turn = %q", agyCommand)
	}
	if got := plugin.WithMessage(plugin.ChatManifest(agy), agyCommand, "'FILE'"); got != agyCommand+` --print="$(cat 'FILE')"` {
		t.Fatalf("agy message = %q", got)
	}
	if plugin.ChatManifest(agy).Session.FirstMessage.Flag != "--print" || agy.Session.FirstMessage.Flag != "--prompt-interactive" {
		t.Fatal("ChatManifest changed the manifest of the plugin")
	}
	// The options of codex go before its exec command, and resume follows exec.
	codex, _ := chatCommand(builtinManifest("codex"), "codex --no-alt-screen --sandbox read-only", "th-1", "", 7)
	if codex != "codex --no-alt-screen --sandbox read-only exec --json resume th-1" {
		t.Fatalf("codex turn = %q", codex)
	}
}

// A new draft has the mode that the user chose last in a draft. In chat mode, a default
// tool without chat gives way to the first tool with chat, by name.
func TestNewDraftsTakeTheLastMode(t *testing.T) {
	s, _ := composerServer(t)
	project, err := s.addProject("Chat project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		settings.Tools[i].Enabled = settings.Tools[i].Type == string(builtin.CodexID) || settings.Tools[i].Type == string(builtin.PiID)
	}
	settings.DefaultTool = ""
	if settings, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	first, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil || first.Preparation.Chat || first.Preparation.ToolID != "" {
		t.Fatalf("the first draft is not a Shell terminal session: %+v %v", first.Preparation, err)
	}
	if _, err = s.savePreparation(&protocol.Request{Session: first.ID, Preparation: &protocol.PreparationConfig{
		Revision: first.Preparation.Revision, ToolID: "builtin-pi", Chat: true}}); err != nil {
		t.Fatal(err)
	}
	// A save of the settings from an older read keeps the mode.
	if _, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	next, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil || !next.Preparation.Chat || next.Preparation.ToolID != "builtin-codex" {
		t.Fatalf("the next draft is not a Codex chat: %+v %v", next.Preparation, err)
	}
	if _, err = s.savePreparation(&protocol.Request{Session: next.ID, Preparation: &protocol.PreparationConfig{
		Revision: next.Preparation.Revision, ToolID: "builtin-codex"}}); err != nil {
		t.Fatal(err)
	}
	last, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil || last.Preparation.Chat || last.Preparation.ToolID != "" {
		t.Fatalf("the last draft is not a Shell terminal session: %+v %v", last.Preparation, err)
	}
}
