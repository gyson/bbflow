package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"bbflow/internal/acp"
	"bbflow/internal/history"
)

// chatStore returns a store and a session in a new temporary folder.
func chatStore(t *testing.T) (*history.Store, history.Session) {
	t.Helper()
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	session, err := store.CreateSession("chat", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return store, session
}

// runChat runs a chat turn with a limit of 20 seconds. It returns the run and its events
// by kind, with the data of the events of each kind joined.
func runChat(t *testing.T, ctx context.Context, store *history.Store, session history.Session, launch Launch) (*history.Run, map[history.EventKind]string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	launch.Shell = "/bin/sh"
	launch.Env = os.Environ()
	if _, err := RunChat(ctx, store, session, launch); err != nil {
		t.Fatal(err)
	}
	run, err := store.LatestRun(session.ID)
	if err != nil || run == nil {
		t.Fatalf("LatestRun = %v, %v", run, err)
	}
	events := map[history.EventKind]string{}
	for after := int64(0); ; {
		page, err := store.ChatPage(session.ID, run.ID, after, math.MaxInt64)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, event := range page {
			events[event.Kind] += string(event.Data)
			after = event.Seq
		}
	}
	return run, events
}

// A print mode turn records the lines of the standard output and the standard error, and
// the start event of a chat turn. The CLI reads its standard input from the null device,
// and it gets the variables of a session.
func TestPrintTurn(t *testing.T) {
	store, session := chatStore(t)
	launch := Launch{Tool: "Claude Code", ToolID: "builtin-claude", Chat: &Chat{},
		Command: `cat; echo '{"type":"result"}'; echo "session $BBFLOW_SESSION"; echo oops >&2; printf 'no end'`}
	run, events := runChat(t, context.Background(), store, session, launch)
	if run.Status != history.RunExited || run.Detail != "" {
		t.Fatalf("run = %+v", run)
	}
	if want := "{\"type\":\"result\"}\nsession " + string(session.ID) + "\nno end"; events[history.EventStdout] != want {
		t.Fatalf("stdout = %q", events[history.EventStdout])
	}
	if events[history.EventStderr] != "oops\n" || events[history.EventStdin] != "" {
		t.Fatalf("events = %q", events)
	}
	runs, err := store.Runs(session.ID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	var start struct {
		Command []string `json:"command"`
		Chat    string   `json:"chat"`
		ToolID  string   `json:"toolId"`
	}
	if json.Unmarshal(runs[0].Start, &start); start.Chat != "print" || start.ToolID != "builtin-claude" || len(start.Command) != 3 || start.Command[1] != "-c" || history.RunChat(runs[0].Start) != "print" {
		t.Fatalf("start = %s", runs[0].Start)
	}
}

// A line longer than one event takes more than one event, and the events join to the
// line.
func TestLongLineTakesMoreEvents(t *testing.T) {
	store, session := chatStore(t)
	size := chatPiece*2 + 10
	run, events := runChat(t, context.Background(), store, session, Launch{Chat: &Chat{}, Command: "head -c " + strconv.Itoa(size) + " /dev/zero | tr '\\0' x; echo"})
	if got := events[history.EventStdout]; len(got) != size+1 || strings.Trim(got, "x\n") != "" {
		t.Fatalf("stdout has %d bytes", len(got))
	}
	page, err := store.ChatPage(session.ID, run.ID, 0, math.MaxInt64)
	if err != nil || len(page) != 3 || len(page[0].Data) != chatPiece {
		t.Fatalf("events = %d, %v", len(page), err)
	}
}

// A stop ends the process group of the turn with SIGHUP, also a process that the CLI
// started, and the run is stopped.
func TestStopEndsTheChatTurn(t *testing.T) {
	store, session := chatStore(t)
	child := filepath.Join(t.TempDir(), "child")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(child); err == nil {
				cancel()
				return
			}
		}
	}()
	// The stop comes when the file of the child exists. The line and the complete file
	// come before that, so the stop cannot be earlier than the line.
	command := "sleep 30 & echo started; echo $! > " + child + ".new; mv " + child + ".new " + child + "; wait"
	run, events := runChat(t, ctx, store, session, Launch{Chat: &Chat{}, Command: command})
	if run.Status != history.RunStopped || events[history.EventStdout] != "started\n" {
		t.Fatalf("run = %+v, events %q", run, events)
	}
	data, err := os.ReadFile(child)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	for deadline := time.Now().Add(5 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the child %d of the turn still runs", pid)
		}
	}
}

// An error of Before stops the launch before the process starts.
func TestBeforeStopsTheChatTurn(t *testing.T) {
	store, session := chatStore(t)
	marker := filepath.Join(t.TempDir(), "marker")
	launch := Launch{Chat: &Chat{}, Command: "touch " + marker, Shell: "/bin/sh", Before: func() error { return errors.New("the draft changed") }}
	if _, err := RunChat(context.Background(), store, session, launch); err == nil || !strings.Contains(err.Error(), "the draft changed") {
		t.Fatalf("RunChat = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the process started")
	}
	if run, err := store.LatestRun(session.ID); err != nil || run.Status != history.RunFailed {
		t.Fatalf("run = %+v, %v", run, err)
	}
}

// acpAgent is a stand-in ACP agent in sh. It answers initialize, session/new, and the
// prompt. With stay, it does not end after its input closes.
func acpAgent(stay bool) string {
	end := ""
	if stay {
		end = "trap '' HUP; sleep 30"
	}
	return `while IFS= read -r line; do
id=$(printf '%s\n' "$line" | sed -n 's/^{"jsonrpc":"2.0","id":\([0-9]*\),.*/\1/p')
case $line in
*'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":'$id',"result":{"protocolVersion":1,"agentCapabilities":{}}}';;
*'"method":"session/new"'*) echo '{"jsonrpc":"2.0","id":'$id',"result":{"sessionId":"a-1"}}'; echo "cwd $PWD" >&2;;
*'"method":"session/prompt"'*) echo '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"a-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done"}}}}'
echo '{"jsonrpc":"2.0","id":'$id',"result":{"stopReason":"end_turn"}}';;
esac
done
` + end
}

// An ACP turn records each message in both directions, in the order of the protocol. The
// session gets the workspace as its folder. The turn ends when the agent answers the
// prompt, and an agent that does not end then is stopped.
func TestACPTurn(t *testing.T) {
	defer func(wait time.Duration) { chatExitWait = wait }(chatExitWait)
	chatExitWait = 200 * time.Millisecond
	for _, stay := range []bool{false, true} {
		store, session := chatStore(t)
		agent := filepath.Join(t.TempDir(), "agent")
		if err := os.WriteFile(agent, []byte(acpAgent(stay)), 0755); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		run, events := runChat(t, context.Background(), store, session, Launch{Command: agent, Chat: &Chat{ACP: &acp.Turn{Message: "Hi"}, Version: "test"}})
		if run.Status != history.RunExited || run.Detail != "" && !stay || time.Since(start) > 10*time.Second {
			t.Fatalf("stay %v: run = %+v", stay, run)
		}
		workspace, _ := filepath.EvalSymlinks(session.Workspace)
		if !strings.Contains(events[history.EventStdin], `"method":"session/new","params":{"cwd":"`+session.Workspace+`"`) ||
			!strings.Contains(events[history.EventStdin], `"method":"session/prompt","params":{"prompt":[{"text":"Hi","type":"text"}],"sessionId":"a-1"}`) ||
			!strings.Contains(events[history.EventStdout], `"stopReason":"end_turn"`) || events[history.EventStderr] != "cwd "+workspace+"\n" {
			t.Fatalf("stay %v: events = %q", stay, events)
		}
		// Each sent message comes before the answer to it.
		page, err := store.ChatPage(session.ID, run.ID, 0, math.MaxInt64)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for _, event := range page {
			if event.Kind != history.EventStderr {
				order = append(order, string(event.Kind))
			}
		}
		if got := strings.Join(order, " "); got != "stdin stdout stdin stdout stdin stdout stdout" {
			t.Fatalf("stay %v: order = %s", stay, got)
		}
	}
}

// An ACP turn that fails before its prompt ends the agent, and the run detail has the
// error.
func TestACPTurnFailure(t *testing.T) {
	store, session := chatStore(t)
	run, events := runChat(t, context.Background(), store, session, Launch{Command: `read -r line; echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":2}}'; cat >/dev/null`, Chat: &Chat{ACP: &acp.Turn{Message: "Hi"}}})
	if run.Status != history.RunExited || !strings.Contains(run.Detail, "ACP version 2") || strings.Contains(events[history.EventStdin], "session/new") {
		t.Fatalf("run = %+v, events %q", run, events)
	}
}

// readLines records each piece, and gives each whole line to line up to its limit.
func TestReadLines(t *testing.T) {
	input := "a\n" + strings.Repeat("b", chatPiece+5) + "\nc"
	var pieces []string
	var lines []string
	err := readLines(bytes.NewReader([]byte(input)), func(data []byte) error {
		pieces = append(pieces, string(data))
		return nil
	}, func(line []byte) { lines = append(lines, string(line)) })
	if err != nil || strings.Join(pieces, "") != input || len(pieces) != 4 || len(lines) != 3 || len(lines[1]) != chatPiece+5 || lines[2] != "c" {
		t.Fatalf("pieces %d, lines %d, %v", len(pieces), len(lines), err)
	}
	failed := errors.New("full disk")
	if err = readLines(bytes.NewReader([]byte(input)), func([]byte) error { return failed }, nil); !errors.Is(err, failed) {
		t.Fatalf("a failed record: %v", err)
	}
}
