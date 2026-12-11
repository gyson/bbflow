package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"
	agent "bbflow/internal/runtime"
)

// The startup commands of the recordings, as a turn types them into its shell.
const (
	claudeCommand = `claude -p --output-format stream-json --verbose -- "$(cat 'FILE')"; exit`
	codexCommand  = `codex --no-alt-screen exec --json -- "$(cat 'FILE')"; exit`
	piCommand     = `pi --tui-mode regular -p --mode json -- "$(cat 'FILE')"; exit`
	agyCommand    = `agy --mode accept-edits --output-format stream-json --print="$(cat 'FILE')"; exit`
)

// A synthetic recording of one chat turn in a PTY: the echo of the command with shell
// escapes, then stream-json lines with CR LF line ends. A line of the output can claim
// another session ID, but only a valid ID counts.
const chatRecording = "\x1b[?2004hdemo% " + claudeCommand + "\r\n\x1b[?2004l\r" +
	`{"type":"system","subtype":"init","session_id":"s-1","tools":["Bash"]}` + "\r\n" +
	`{"type":"note","session_id":"'$(touch MARK)'"}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"Look first."}]}}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go   test ./...","description":"Run tests"}}]}}` + "\r\n" +
	`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"This command requires approval"}]}}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"a.go"}}]}}` + "\r\n" +
	`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"package a"}]}]}}` + "\r\n" +
	`{"type":"assistant","message":{"content":[{"type":"text","text":"The tests need approval."}]}}` + "\r\n" +
	`{"type":"result","subtype":"success","is_error":false,"duration_ms":2100,"result":"The tests need approval.","session_id":"s-1","permission_denials":[{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}]}` + "\r\n"

func TestParseChatTurn(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(chatRecording), nil, claudeCommand, &turn)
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
	parseChatTurn([]byte(live), nil, claudeCommand, &turn)
	if turn.Result || len(turn.Steps) != 2 || turn.Steps[1].Done || turn.Problem != "" {
		t.Fatalf("live turn = %+v", turn)
	}
	var failed protocol.ChatTurn
	parseChatTurn([]byte("demo% "+claudeCommand+"\r\nError: Invalid API key\r\nexit\r\n"), nil, claudeCommand, &failed)
	if failed.Result || failed.Problem != "Error: Invalid API key" {
		t.Fatalf("failed turn = %+v", failed)
	}
	// The shell can wrap the echo. bash and sh add a space and a carriage return at the
	// end of a row. zsh also erases the row and repeats a character.
	split := len(claudeCommand) - 12
	for name, echo := range map[string]string{
		"bash": "bash-3.2$ " + claudeCommand[:split] + " \r" + claudeCommand[split:],
		"zsh":  "demo% " + claudeCommand[:split] + " \r\x1b[K" + claudeCommand[split:split+1] + "\r" + claudeCommand[split:],
	} {
		var wrapped protocol.ChatTurn
		parseChatTurn([]byte("The default interactive shell is now zsh.\r\n"+echo+"\r\nError: Invalid API key\r\n"), nil, claudeCommand, &wrapped)
		if wrapped.Problem != "Error: Invalid API key" {
			t.Fatalf("%s: problem = %q", name, wrapped.Problem)
		}
	}
	// An error of the CLI that names its exec command keeps each line.
	var usage protocol.ChatTurn
	parseChatTurn([]byte("demo% "+codexCommand+"\r\nerror: unexpected argument '--bogus-option' found\r\n\r\nUsage: codex exec [OPTIONS] [PROMPT]\r\n\r\nFor more information, try '--help'.\r\n"), nil, codexCommand, &usage)
	if want := "error: unexpected argument '--bogus-option' found\nUsage: codex exec [OPTIONS] [PROMPT]\nFor more information, try '--help'."; usage.Problem != want {
		t.Fatalf("problem = %q, want %q", usage.Problem, want)
	}
}

// A synthetic recording of one Codex turn in a PTY, in the form of codex exec --json
// 0.174.0. Codex rejects the approval request of the second command, and its log line
// comes before the end of that command.
const codexRecording = "demo% " + codexCommand + "\r\n" +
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

// timedOutput records each line of a recording as one output event, one second after
// the line before it. The line at split comes in two events, half a second apart.
func timedOutput(recording string, split int) ([]byte, []outputTime) {
	var times []outputTime
	end := 0
	for i, line := range strings.SplitAfter(recording, "\n") {
		at := time.Duration(i) * time.Second
		if i == split {
			end += len(line) / 2
			times = append(times, outputTime{end, chatTime(at)})
			line, at = line[len(line)/2:], at+500*time.Millisecond
		}
		end += len(line)
		times = append(times, outputTime{end, chatTime(at)})
	}
	return []byte(recording), times
}

// chatTime is the time of an event of timedOutput, d after the start of the recording.
func chatTime(d time.Duration) string {
	return time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC).Add(d).Format(time.RFC3339Nano)
}

// A tool step takes the time of the line that starts the call and of the line that ends
// it. A line ends in the event that holds its line feed. A call that is done in its first
// line has no times, and a running call has no end. A text step has no times.
func TestChatStepTimes(t *testing.T) {
	second := func(s float64) string { return chatTime(time.Duration(s * float64(time.Second))) }
	var claude protocol.ChatTurn
	output, times := timedOutput(chatRecording, 7)
	parseChatTurn(output, times, claudeCommand, &claude)
	if s := claude.Steps[0]; s.Started != "" || s.Ended != "" {
		t.Fatalf("thinking = %+v", s)
	}
	if s := claude.Steps[1]; s.Started != second(4) || s.Ended != second(5) {
		t.Fatalf("bash = %+v", s)
	}
	if s := claude.Steps[2]; s.Started != second(6) || s.Ended != second(7.5) {
		t.Fatalf("read = %+v", s)
	}
	var codex protocol.ChatTurn
	output, times = timedOutput(codexRecording, -1)
	parseChatTurn(output, times, codexCommand, &codex)
	if s := codex.Steps[1]; s.Started != second(5) || s.Ended != second(6) {
		t.Fatalf("ls = %+v", s)
	}
	if s := codex.Steps[2]; s.Started != second(7) || s.Ended != second(9) {
		t.Fatalf("touch = %+v", s)
	}
	if s := codex.Steps[3]; s.Started != "" || s.Ended != "" {
		t.Fatalf("file change = %+v", s)
	}
	live := codexRecording[:strings.Index(codexRecording, `{"type":"item.completed","item":{"id":"item_1"`)]
	var running protocol.ChatTurn
	output, times = timedOutput(live, -1)
	parseChatTurn(output, times, codexCommand, &running)
	if s := running.Steps[1]; s.Done || s.Started != second(5) || s.Ended != "" {
		t.Fatalf("running = %+v", s)
	}
	// Claude Code runs the second call of a message after the first, and it reports the
	// duration of each Bash call.
	twoCalls := "demo% " + claudeCommand + "\r\n" +
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"sleep 3"}},{"type":"tool_use","id":"b","name":"Bash","input":{"command":"sleep 3"}}]}}` + "\r\n" +
		`{"type":"system","subtype":"task_notification","tool_use_id":"a","status":"completed","duration_ms":3017}` + "\r\n" +
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":""}]}}` + "\r\n" +
		`{"type":"system","subtype":"task_notification","tool_use_id":"b","status":"completed","duration_ms":3022}` + "\r\n" +
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","content":""}]}}` + "\r\n"
	var queued protocol.ChatTurn
	output, times = timedOutput(twoCalls, -1)
	parseChatTurn(output, times, claudeCommand, &queued)
	if s := queued.Steps[1]; s.Started != second(1) || s.Ended != second(5) || s.DurationMS != 3022 {
		t.Fatalf("second call = %+v", s)
	}
	// A call of pi starts at its execution, not at the message that asks for it. Before
	// its execution, a call has no start.
	var pi protocol.ChatTurn
	output, times = timedOutput(piRecording, -1)
	parseChatTurn(output, times, piCommand, &pi)
	if s := pi.Steps[1]; s.Kind != protocol.ChatTool || s.Started != second(5) || s.Ended != second(6) {
		t.Fatalf("pi call = %+v", s)
	}
	var queuedPi protocol.ChatTurn
	output, times = timedOutput(piRecording[:strings.Index(piRecording, `{"type":"tool_execution_start"`)], -1)
	parseChatTurn(output, times, piCommand, &queuedPi)
	if s := queuedPi.Steps[1]; s.Kind != protocol.ChatTool || s.Done || s.Started != "" {
		t.Fatalf("queued pi call = %+v", s)
	}
	var agy protocol.ChatTurn
	output, times = timedOutput(agyRecording[:strings.Index(agyRecording, `{"event":"step_update","step_update":{"step_index":4,"state":"DONE"`)], -1)
	parseChatTurn(output, times, agyCommand, &agy)
	if s := agy.Steps[0]; s.Started != second(4) || s.Ended != second(5) {
		t.Fatalf("agy denied call = %+v", s)
	}
	if s := agy.Steps[2]; s.Kind != protocol.ChatText || s.Started != "" || s.Ended != "" {
		t.Fatalf("agy text = %+v", s)
	}
}

// A reply longer than a step keeps no cut copy of itself as the last step.
func TestLongReplyIsNotAStep(t *testing.T) {
	long := strings.Repeat("word ", 2000)
	recordings := map[string]string{
		claudeCommand: "demo% " + claudeCommand + "\r\n" +
			`{"type":"assistant","message":{"content":[{"type":"text","text":"` + long + `"}]}}` + "\r\n" +
			`{"type":"result","subtype":"success","is_error":false,"result":"` + long + `","session_id":"s-1"}` + "\r\n",
		codexCommand: "demo% " + codexCommand + "\r\n" +
			`{"type":"thread.started","thread_id":"th-1"}` + "\r\n" +
			`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"` + long + `"}}` + "\r\n" +
			`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5}}` + "\r\n",
	}
	for command, recording := range recordings {
		var turn protocol.ChatTurn
		parseChatTurn([]byte(recording), nil, command, &turn)
		if !turn.Result || strings.TrimSpace(turn.Reply) != strings.TrimSpace(long) || len(turn.Steps) != 0 {
			t.Fatalf("%s: reply %d bytes, steps = %d", command, len(turn.Reply), len(turn.Steps))
		}
	}
}

func TestParseCodexTurn(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(codexRecording), nil, codexCommand, &turn)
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
	parseChatTurn([]byte(live), nil, codexCommand, &running)
	if running.Result || len(running.Steps) != 2 || running.Steps[1].Done {
		t.Fatalf("live turn = %+v", running)
	}
	var failed protocol.ChatTurn
	parseChatTurn([]byte(`{"type":"thread.started","thread_id":"th-2"}`+"\n"+`{"type":"turn.failed","error":{"message":"usage limit"}}`+"\n"), nil, codexCommand, &failed)
	if !failed.Result || !failed.ReplyError || failed.Reply != "usage limit" {
		t.Fatalf("failed turn = %+v", failed)
	}
}

// A synthetic recording of one pi turn in a PTY, in the form of pi -p --mode json 1.8.0,
// without the message_update events.
const piRecording = "demo% " + piCommand + "\r\n" +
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
	parseChatTurn([]byte(piRecording), nil, piCommand, &turn)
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
	parseChatTurn([]byte(`{"type":"session","id":"pi-2"}`+"\n"+`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"No API key"}}`+"\n"+`{"type":"agent_end","messages":[]}`+"\n"), nil, piCommand, &failed)
	if !failed.Result || !failed.ReplyError || failed.Reply != "No API key" {
		t.Fatalf("failed turn = %+v", failed)
	}
}

// A synthetic recording of one Antigravity turn in a PTY, in the form of agy
// --output-format stream-json 1.5.28. The first command is denied, and the text of the
// reply comes in parts.
const agyRecording = "demo% " + agyCommand + "\r\n" +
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
	parseChatTurn([]byte(agyRecording), nil, agyCommand, &turn)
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
	parseChatTurn([]byte(live), nil, agyCommand, &running)
	if running.Result || len(running.Steps) != 3 || running.Steps[2].Text != "I could not" {
		t.Fatalf("live turn = %+v", running)
	}
}

func TestChatTranscript(t *testing.T) {
	var turn protocol.ChatTurn
	parseChatTurn([]byte(codexRecording), nil, codexCommand, &turn)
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
	next, _ := chatCommand(m, "claude", "s-1", "'/data/handoff/x'", 7)
	if next != "claude -p --output-format stream-json --verbose --resume s-1" {
		t.Fatalf("next turn = %q", next)
	}
	if _, err := chatCommand(plugin.Manifest{Session: &plugin.SessionSpec{}}, "pi", "", "", 7); err == nil {
		t.Fatal("a tool without chat started a chat turn")
	}
	// A new native session after another tool can read the handoff folder. The path is a
	// quoted shell word, also with a quote in it.
	switched, _ := chatCommand(m, "claude", "", shellQuote("/data/it's/handoff"), 7)
	if switched != `claude -p --output-format stream-json --verbose --add-dir '/data/it'\''s/handoff'` {
		t.Fatalf("switched turn = %q", switched)
	}
	// An ID that the shell could read as code starts a new native session.
	unsafe, _ := chatCommand(m, "claude", "'$(touch MARK)'", "", 7)
	if unsafe != "claude -p --output-format stream-json --verbose" {
		t.Fatalf("turn with an unsafe ID = %q", unsafe)
	}
	// The chat turn of agy passes the message with --print in place of
	// --prompt-interactive.
	agy := builtinManifest("agy")
	agyTurn, _ := chatCommand(agy, "agy --mode plan", "", "'/data/handoff/x'", 7)
	if agyTurn != "agy --mode plan --output-format stream-json --add-dir '/data/handoff/x'" {
		t.Fatalf("agy turn = %q", agyTurn)
	}
	if got := plugin.WithMessage(plugin.ChatManifest(agy), agyTurn, "'FILE'"); got != agyTurn+` --print="$(cat 'FILE')"` {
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

// standInChatTool makes a script the CLI of a built-in tool and turns the tool on. The
// script appends its arguments to a file, one line for each turn, and prints events.
// The result is the ID of the tool and that file.
func standInChatTool(t *testing.T, s *Server, kind plugin.ID, events string) (string, string) {
	t.Helper()
	bin := t.TempDir()
	program, arguments := filepath.Join(bin, string(kind)), filepath.Join(bin, "arguments")
	script := "#!/bin/sh\nfor argument in \"$@\"; do printf '%s|' \"$argument\"; done >> " + arguments + "\necho >> " + arguments + "\n" +
		"id=new previous=\nfor argument in \"$@\"; do case $previous in --resume|resume) id=$argument;; esac; previous=$argument; done\n" + events
	if err := os.WriteFile(program, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	id := ""
	for i := range settings.Tools {
		if tool := &settings.Tools[i]; tool.Type == string(kind) {
			tool.Enabled, tool.Path, id = true, program, tool.ID
		}
	}
	if _, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	return id, arguments
}

// runTurn runs a turn until its shell exits.
func runTurn(t *testing.T, s *Server, session history.Session, run *agent.Launch) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := agent.Run(ctx, s.store, session, *run, make(chan agent.Control), func(history.Event) ([]byte, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal("the turn did not end")
	}
}

// A chat runs through the server with stand-in CLIs: a turn resumes the native session
// of the same tool, and a turn with another tool starts a new native session with the
// handoff folder.
func TestChatTurnsThroughTheServer(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s, _ := composerServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Chat project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	claude, claudeArgs := standInChatTool(t, s, builtin.ClaudeID,
		"echo '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"c-'$id'\"}'\n"+
			"echo '{\"type\":\"result\",\"is_error\":false,\"duration_ms\":5,\"result\":\"Claude reply\",\"session_id\":\"c-'$id'\"}'\n")
	codex, codexArgs := standInChatTool(t, s, builtin.CodexID,
		"echo '{\"type\":\"thread.started\",\"thread_id\":\"x-'$id'\"}'\n"+
			"echo '{\"type\":\"item.started\",\"item\":{\"id\":\"c\",\"type\":\"command_execution\",\"command\":\"make\",\"status\":\"in_progress\"}}'\n"+
			"sleep 0.3\n"+
			"echo '{\"type\":\"item.completed\",\"item\":{\"id\":\"c\",\"type\":\"command_execution\",\"command\":\"make\",\"exit_code\":0,\"status\":\"completed\"}}'\n"+
			"echo '{\"type\":\"item.completed\",\"item\":{\"id\":\"i\",\"type\":\"agent_message\",\"text\":\"Codex reply\"}}'\n"+
			"echo '{\"type\":\"turn.completed\"}'\n")
	draft, err := s.prepareProject(ctx, project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if draft, err = s.savePreparation(&protocol.Request{Session: draft.ID, Preparation: &protocol.PreparationConfig{Revision: draft.Preparation.Revision, ToolID: claude, Chat: true}}); err != nil {
		t.Fatal(err)
	}
	size := protocol.Size{Rows: 24, Cols: 200}
	message := func(text string) int64 {
		latest, err := s.composer(draft.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		state, err := s.composer(draft.ID, &protocol.Draft{Revision: latest.Draft.Revision, Text: text, Attachments: []int64{}})
		if err != nil {
			t.Fatal(err)
		}
		return state.Draft.Revision
	}
	session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, message("first"), size)
	if err != nil {
		t.Fatal(err)
	}
	runTurn(t, s, session, run)
	next := func(tool, text string) *agent.Launch {
		t.Helper()
		current, err := s.store.Session(draft.ID)
		if err != nil {
			t.Fatal(err)
		}
		session, run, err := s.prepareContinue(&protocol.Request{Session: draft.ID, LatestRun: current.Run.ID, Tool: tool, Message: message(text), Size: size})
		if err != nil {
			t.Fatal(err)
		}
		runTurn(t, s, session, run)
		return run
	}
	// The same tool resumes its session and writes no handoff folder.
	if run := next(claude, "second"); !strings.Contains(run.Command, "--resume c-new") || strings.Contains(run.Command, "--add-dir") || run.Handoff != "" {
		t.Fatalf("the second turn: %q, handoff %q", run.Command, run.Handoff)
	}
	if info, err := s.handoffInfo(draft.ID); err != nil || info.Resume != claude || info.Offer {
		t.Fatalf("the handoff after two Claude turns: %+v, %v", info, err)
	}
	// Another tool starts its own session from the handoff folder.
	run = next(codex, "third")
	if strings.Contains(run.Command, " resume ") || run.Handoff == "" || !strings.HasSuffix(run.Command, "; exit") {
		t.Fatalf("the third turn: %q, handoff %q", run.Command, run.Handoff)
	}
	transcripts, err := filepath.Glob(filepath.Join(run.Handoff, "terminals", "*.md"))
	if err != nil || len(transcripts) != 2 {
		t.Fatalf("the transcripts of the handoff folder: %v, %v", transcripts, err)
	}
	if text, err := os.ReadFile(transcripts[0]); err != nil || !strings.Contains(string(text), "Claude reply") {
		t.Fatalf("the transcript of the first turn: %q, %v", text, err)
	}
	if run := next(codex, "fourth"); !strings.Contains(run.Command, "resume x-new") || run.Handoff != "" {
		t.Fatalf("the fourth turn: %q, handoff %q", run.Command, run.Handoff)
	}
	turns, err := s.chatTurns(ctx, draft.ID)
	if err != nil || len(turns) != 4 {
		t.Fatalf("turns: %+v, %v", turns, err)
	}
	for i, want := range []struct{ message, reply, native, tool string }{
		{"first", "Claude reply", "c-new", claude}, {"second", "Claude reply", "c-c-new", claude},
		{"third", "Codex reply", "x-new", codex}, {"fourth", "Codex reply", "x-x-new", codex},
	} {
		turn := turns[i]
		if turn.Message == nil || turn.Message.Text != want.message || turn.Reply != want.reply || string(turn.Native) != want.native || turn.ToolID != want.tool || turn.ToolType != strings.TrimPrefix(want.tool, "builtin-") || !turn.Result {
			t.Fatalf("turn %d: %+v", i+1, turn)
		}
	}
	// The times of a tool step come from the recorded output events of the turn.
	step := turns[2].Steps[0]
	started, err1 := time.Parse(time.RFC3339Nano, step.Started)
	ended, err2 := time.Parse(time.RFC3339Nano, step.Ended)
	if err1 != nil || err2 != nil || ended.Sub(started) < 250*time.Millisecond {
		t.Fatalf("the times of the command: %+v", step)
	}
	// A page before a turn has the turns before it.
	if page, err := s.chatTurnPage(ctx, draft.ID, ""); err != nil || len(page.Turns) != 4 || page.More {
		t.Fatalf("the latest page: %+v, %v", page, err)
	}
	if page, err := s.chatTurnPage(ctx, draft.ID, turns[2].Run); err != nil || len(page.Turns) != 2 || page.Turns[1].Number != 2 || page.More {
		t.Fatalf("the page before turn 3: %+v, %v", page, err)
	}
	if _, err := s.chatTurnPage(ctx, draft.ID, "unknown"); err == nil {
		t.Fatal("a page before an unknown run")
	}
	// When the tool of the latest turns is off, no turn can resume, and the server offers
	// the handoff prompt.
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		if settings.Tools[i].ID == codex {
			settings.Tools[i].Enabled = false
		}
	}
	if _, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if info, err := s.handoffInfo(draft.ID); err != nil || info.Resume != "" || !info.Offer {
		t.Fatalf("the handoff after Codex is off: %+v, %v", info, err)
	}
	// A message that the user wrote keeps the offer, and the prompt goes above it. A
	// removal of the prompt ends the offer.
	message("my next request")
	info, err := s.handoffInfo(draft.ID)
	if err != nil || !info.Offer {
		t.Fatalf("the handoff after a written message: %+v, %v", info, err)
	}
	if state, err := s.addHandoff(draft.ID, mustDraft(t, s, draft.ID).Revision); err != nil || state.Draft.Text != info.Prompt+"\n\nmy next request" {
		t.Fatalf("the draft with the prompt: %q, %v", state.Draft.Text, err)
	}
	message("my next request")
	if info, err := s.handoffInfo(draft.ID); err != nil || info.Offer {
		t.Fatalf("the handoff after a removal: %+v, %v", info, err)
	}
	// Each turn got its message as its last argument.
	for file, want := range map[string]string{claudeArgs: "--resume|c-new|--|second|\n", codexArgs: "resume|x-new|--|fourth|\n"} {
		if got, err := os.ReadFile(file); err != nil || !strings.HasSuffix(string(got), want) {
			t.Fatalf("the arguments in %s: %q, %v", file, got, err)
		}
	}
}

// A turn ends when its CLI cannot start, also in bash, which stays open after a failed
// exec. The turn shows the error of the shell, without the echo of the command, also
// where the shell wraps the echo.
func TestChatTurnEndsWhenTheCLICannotStart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TERM_PROGRAM", "")
	for _, shell := range []string{"/bin/sh", "/bin/bash", "/bin/zsh"} {
		if _, err := os.Stat(shell); err != nil {
			continue
		}
		for _, cols := range []uint16{200, 100, 80, 60, 45} {
			t.Run(fmt.Sprintf("%s/%d", filepath.Base(shell), cols), func(t *testing.T) {
				t.Setenv("SHELL", shell)
				turn := failedChatTurn(t, cols)
				if turn.Ended == "" || turn.Result || !strings.Contains(turn.Problem, "missing-claude") || strings.Contains(turn.Problem, "--output-format") || strings.Contains(turn.Problem, "exit") {
					t.Fatalf("turn: %+v", turn)
				}
			})
		}
	}
}

// failedChatTurn runs a chat turn whose CLI does not exist, in a terminal of cols
// columns, and returns the turn.
func failedChatTurn(t *testing.T, cols uint16) protocol.ChatTurn {
	t.Helper()
	s, _ := composerServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Missing CLI project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	claude, _ := standInChatTool(t, s, builtin.ClaudeID, "")
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		if settings.Tools[i].ID == claude {
			settings.Tools[i].Path = filepath.Join(t.TempDir(), "missing-claude")
		}
	}
	if _, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	draft, err := s.prepareProject(ctx, project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if draft, err = s.savePreparation(&protocol.Request{Session: draft.ID, Preparation: &protocol.PreparationConfig{Revision: draft.Preparation.Revision, ToolID: claude, Chat: true}}); err != nil {
		t.Fatal(err)
	}
	state, err := s.composer(draft.ID, &protocol.Draft{Text: "Hello", Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: cols})
	if err != nil {
		t.Fatal(err)
	}
	runTurn(t, s, session, run)
	turns, err := s.chatTurns(ctx, draft.ID)
	if err != nil || len(turns) != 1 {
		t.Fatalf("turns: %+v, %v", turns, err)
	}
	// No turn can resume, so the server offers the handoff prompt.
	if info, err := s.handoffInfo(draft.ID); err != nil || info.Resume != "" || !info.Offer {
		t.Fatalf("the handoff after a turn without an ID: %+v, %v", info, err)
	}
	return turns[0]
}

// The limit of a startup command counts the end of a chat command. A start whose command
// fits only without that end fails, and the draft stays.
func TestChatCommandLimitCountsTheEnd(t *testing.T) {
	s, _ := composerServer(t)
	// The file of the message is in the data folder, so a long folder makes the command long.
	s.info.DataDir = filepath.Join(s.info.DataDir, strings.Repeat("d", 200))
	if err := os.Mkdir(s.info.DataDir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Long command project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	claude, _ := standInChatTool(t, s, builtin.ClaudeID, "")
	setPath := func(path string) {
		settings, err := s.store.Settings()
		if err != nil {
			t.Fatal(err)
		}
		for i := range settings.Tools {
			if settings.Tools[i].ID == claude {
				settings.Tools[i].Path = path
			}
		}
		if _, err = s.store.SaveSettings(settings); err != nil {
			t.Fatal(err)
		}
	}
	start := func() (*agent.Launch, error) {
		draft, err := s.prepareProject(ctx, project.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if draft, err = s.savePreparation(&protocol.Request{Session: draft.ID, Preparation: &protocol.PreparationConfig{Revision: draft.Preparation.Revision, ToolID: claude, Model: strings.Repeat("m", 200), Chat: true}}); err != nil {
			t.Fatal(err)
		}
		state, err := s.composer(draft.ID, &protocol.Draft{Text: "Hello", Attachments: []int64{}})
		if err != nil {
			t.Fatal(err)
		}
		_, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: 80})
		return run, err
	}
	short := "/c"
	setPath(short)
	run, err := start()
	if err != nil || !strings.HasSuffix(run.Command, "; exit") {
		t.Fatalf("the start with a short path: %+v, %v", run, err)
	}
	// This path makes the command 3 bytes shorter than the limit without its end.
	long := "/" + strings.Repeat("c", len(short)-1+1000-3-len(run.Command)+len("; exit"))
	if len(long) > 500 {
		t.Fatalf("the path needs %d bytes", len(long))
	}
	setPath(long)
	if run, err = start(); err == nil {
		t.Fatalf("the start with a long path: %d bytes, %q", len(run.Command), run.Command)
	}
}

// A chat larger than the limit of a WebSocket message comes in pages. Each page fits, and
// the pages before each other give each turn once.
func TestChatTurnPages(t *testing.T) {
	var turns []protocol.ChatTurn
	for i := range 300 {
		turns = append(turns, protocol.ChatTurn{Number: i + 1, Run: history.RunID(fmt.Sprint("run-", i+1)), Steps: []protocol.ChatStep{}, Reply: strings.Repeat("r", 64<<10), Result: true})
	}
	if size := jsonSize(turns); size <= 16<<20 {
		t.Fatalf("the fixture has only %d bytes", size)
	}
	next, pages := 301, 0
	for rest := turns; ; pages++ {
		page := pageTurns(rest)
		if size := jsonSize(page); size > chatPageSize {
			t.Fatalf("page %d has %d bytes", pages+1, size)
		}
		for i := len(page.Turns) - 1; i >= 0; i-- {
			if next--; page.Turns[i].Number != next || len(page.Turns[i].Reply) != 64<<10 {
				t.Fatalf("page %d: turn %d, not %d", pages+1, page.Turns[i].Number, next)
			}
		}
		rest = rest[:len(rest)-len(page.Turns)]
		if page.More != (len(rest) > 0) {
			t.Fatalf("page %d: more is %v with %d turns left", pages+1, page.More, len(rest))
		}
		if !page.More {
			break
		}
	}
	if next != 1 || pages < 4 {
		t.Fatalf("the pages end at turn %d after %d pages", next, pages+1)
	}

	// A turn larger than its limit keeps its latest steps, and its reply is cut.
	large := protocol.ChatTurn{Number: 1, Run: "run-1", Reply: strings.Repeat("r", 200000)}
	for i := range 3000 {
		large.Steps = append(large.Steps, protocol.ChatStep{Kind: protocol.ChatTool, Name: "Shell", Input: fmt.Sprint("step ", i), Output: strings.Repeat("o", 4000), Done: true})
	}
	page := pageTurns([]protocol.ChatTurn{large})
	turn := page.Turns[0]
	if size := jsonSize(turn); size > chatTurnSize || turn.Omitted == 0 || turn.Omitted+len(turn.Steps) != 3000 || turn.Steps[len(turn.Steps)-1].Input != "step 2999" || len(turn.Reply) > chatReply+10 {
		t.Fatalf("the large turn: %d bytes, %d steps, %d left out, a reply of %d bytes", size, len(turn.Steps), turn.Omitted, len(turn.Reply))
	}

	// The limit holds also for a turn with many long denials and the largest message.
	// The turn keeps its first denials and counts the others.
	denied := protocol.ChatTurn{Number: 1, Run: "run-1", Message: &protocol.SentMessage{Text: strings.Repeat("m", 64<<10)}, Reply: strings.Repeat("r", 200000), Problem: strings.Repeat("p", chatProblem), Steps: large.Steps}
	for i := range 4000 {
		denied.Denials = append(denied.Denials, fmt.Sprint(i, " ", strings.Repeat("d", 303)))
	}
	turn = fitTurn(denied)
	if size := jsonSize(turn); size > chatTurnSize || len(turn.Denials) != chatDenials+1 || turn.Denials[chatDenials] != "3900 more" || !strings.HasPrefix(turn.Denials[0], "0 ") || len(turn.Denials[0]) > chatInputText+10 {
		t.Fatalf("the turn with denials: %d bytes, %d denials, the last %q", size, len(turn.Denials), turn.Denials[len(turn.Denials)-1])
	}
	if len(denied.Denials) != 4000 || len(denied.Denials[0]) != 305 {
		t.Fatal("fitTurn changed the turn that it got")
	}
}

func mustDraft(t *testing.T, s *Server, id history.SessionID) protocol.Draft {
	t.Helper()
	state, err := s.composer(id, nil)
	if err != nil {
		t.Fatal(err)
	}
	return state.Draft
}
