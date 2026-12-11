package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// A chat session runs the CLI once for each message, without an interactive terminal.
// Each turn is a run of the session. Its shell runs the CLI and then exits, so the run
// ends with the CLI. The recorded output of the run is the original evidence, and the
// steps and the reply of a turn are derived from it.

// chatCommand adds the chat options to the startup command of a turn. native is the
// native session ID of the earlier turns of the same tool, or empty for a new native
// session. folder is the handoff folder of a new native session, or empty.
func chatCommand(m plugin.Manifest, command string, native protocol.NativeSessionID, folder string, message int64) (string, error) {
	if m.Session == nil || m.Session.Chat == nil {
		return "", errors.New("this tool has no chat mode; choose another tool")
	}
	if message == 0 {
		return "", errors.New("write a message first; each message of a chat starts the CLI with it")
	}
	return plugin.WithChat(m, command, string(native), folder), nil
}

// isChat tells that a session is a chat.
func isChat(session history.Session) bool {
	return session.Preparation != nil && session.Preparation.Chat
}

// commandEnd returns the end of the startup command after the message. In a chat, it
// makes the shell of a turn exit after the CLI, so that the run ends with the CLI, also
// when the CLI cannot start. The shell runs the command as typed, so an alias or a
// shell function works as in a terminal session.
func commandEnd(chat bool) string {
	if chat {
		return "; exit"
	}
	return ""
}

// startupCommand reads the command that the start event of a run typed into its shell.
func startupCommand(start []byte) string {
	var event struct {
		Command string `json:"startupCommand"`
	}
	json.Unmarshal(start, &event)
	return event.Command
}

// Limits of the text of a step that a chat-turns reply carries. The recording keeps the
// whole output.
const (
	chatStepText   = 8000
	chatStepOutput = 4000
	chatInputText  = 300
	chatProblem    = 2000
)

// Limits of a chat-turns page, in bytes of JSON. A page holds at least one turn, so the
// limit of a turn keeps a page below the limit of a WebSocket message.
const (
	chatPageSize = 4 << 20
	chatTurnSize = 1 << 20
	chatReply    = 100000
	chatDenials  = 100
)

// chatTurnPage returns the latest turns of a chat session that fit in a page. With a
// run, it returns the turns before that run.
func (s *Server) chatTurnPage(ctx context.Context, sid history.SessionID, before history.RunID) (protocol.ChatTurns, error) {
	turns, err := s.chatTurns(ctx, sid)
	if err != nil {
		return protocol.ChatTurns{}, err
	}
	if before != "" {
		end := slices.IndexFunc(turns, func(turn protocol.ChatTurn) bool { return turn.Run == before })
		if end < 0 {
			return protocol.ChatTurns{}, errors.New("this turn is not in the chat")
		}
		turns = turns[:end]
	}
	return pageTurns(turns), nil
}

// pageTurns returns the latest turns that fit in chatPageSize, and at least one turn. A
// turn larger than chatTurnSize keeps its latest steps, and its reply is cut.
func pageTurns(turns []protocol.ChatTurn) protocol.ChatTurns {
	start, size := len(turns), 0
	page := []protocol.ChatTurn{}
	for start > 0 {
		turn := fitTurn(turns[start-1])
		n := jsonSize(turn)
		if len(page) > 0 && size+n > chatPageSize {
			break
		}
		page = append(page, turn)
		size += n
		start--
	}
	slices.Reverse(page)
	return protocol.ChatTurns{Turns: page, More: start > 0}
}

// fitTurn cuts the reply and the denials of a turn, and leaves out its earliest steps
// until the turn fits in chatTurnSize. A turn keeps its first chatDenials denials, and a
// last entry counts the others. The other fields have their own limits, so the steps
// are the only part that can be too large then.
func fitTurn(turn protocol.ChatTurn) protocol.ChatTurn {
	turn.Reply = cut(turn.Reply, chatReply)
	if len(turn.Denials) > 0 {
		denials := make([]string, 0, min(len(turn.Denials), chatDenials)+1)
		for _, denial := range turn.Denials[:min(len(turn.Denials), chatDenials)] {
			denials = append(denials, cut(denial, chatInputText))
		}
		if more := len(turn.Denials) - chatDenials; more > 0 {
			denials = append(denials, fmt.Sprintf("%d more", more))
		}
		turn.Denials = denials
	}
	// Drop the steps by their own size first, then check the whole turn.
	for size := jsonSize(turn); size > chatTurnSize && len(turn.Steps) > 0; {
		size -= jsonSize(turn.Steps[0]) + 1
		turn.Steps = turn.Steps[1:]
		turn.Omitted++
	}
	for jsonSize(turn) > chatTurnSize && len(turn.Steps) > 0 {
		turn.Steps = turn.Steps[1:]
		turn.Omitted++
	}
	return turn
}

func jsonSize(value any) int {
	data, err := json.Marshal(value)
	if err != nil {
		return 0
	}
	return len(data)
}

// chatTurns lists the turns of a chat session in start order. Each run is a turn. A
// session that is not a chat has no turns.
func (s *Server) chatTurns(ctx context.Context, sid history.SessionID) ([]protocol.ChatTurn, error) {
	session, err := s.store.Session(sid)
	if err != nil {
		return nil, err
	}
	runs, err := s.store.Runs(sid)
	if err != nil {
		return nil, err
	}
	drafts, _, err := s.store.SentDrafts(sid, 0, math.MaxInt64, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	turns := []protocol.ChatTurn{}
	if !isChat(session) {
		return turns, nil
	}
	settings, err := s.store.Settings()
	if err != nil {
		return nil, err
	}
	for i, run := range runs {
		choices := history.RunChoices(run.Start, i == 0, session.Preparation)
		turn := protocol.ChatTurn{Number: i + 1, Run: run.ID, Status: run.Status, Started: run.Started, Ended: run.Ended, Choices: choices, Steps: []protocol.ChatStep{}}
		turn.Tool = history.RunTool(run.Start, i == 0, session.Preparation)
		if id := history.RunToolID(run.Start, i == 0, session.Preparation); id != nil {
			turn.ToolID = *id
		}
		turn.ToolType = toolType(settings, turn.ToolID)
		if turn.ToolType == "" && i == 0 && session.Preparation != nil {
			turn.ToolType = session.Preparation.ToolType
		}
		// The message of a turn is the send after the end of the turn before it, and
		// before the start of the next turn.
		var after, before int64 = 0, math.MaxInt64
		if i > 0 {
			after = runs[i-1].Last
		}
		if i+1 < len(runs) {
			before = runs[i+1].First
		}
		for j := len(drafts) - 1; j >= 0; j-- {
			if drafts[j].Seq > after && drafts[j].Seq < before {
				message, err := s.sentMessage(sid, drafts[j], false)
				if err != nil {
					return nil, err
				}
				turn.Message = &message
				break
			}
		}
		output, times, err := s.runOutput(ctx, sid, run.ID)
		if err != nil {
			return nil, err
		}
		parseChatTurn(output, times, startupCommand(run.Start), &turn)
		if !run.Status.Ended() {
			turn.Problem = ""
		}
		if turn.DurationMS == 0 && turn.Result {
			started, err1 := time.Parse(time.RFC3339Nano, run.Started)
			ended, err2 := time.Parse(time.RFC3339Nano, run.Ended)
			if err1 == nil && err2 == nil {
				turn.DurationMS = ended.Sub(started).Milliseconds()
			}
		}
		turns = append(turns, turn)
	}
	return turns, nil
}

// toolType returns the plugin ID of a tool of the settings, also of a tool that is off.
func toolType(settings history.Settings, id string) string {
	for _, tool := range settings.Tools {
		if tool.ID == id {
			return tool.Type
		}
	}
	return ""
}

// chatResume returns the tool of the latest chat turns and the native session ID that
// the next turn with that tool resumes. Only the turns of that tool since the last turn
// of another tool count. Both are empty when the latest run is not a chat turn, when
// that tool is off or has no chat now, and when no such turn printed an ID. A turn with
// another tool starts a new native session.
func (s *Server) chatResume(session history.Session) (string, protocol.NativeSessionID, error) {
	turns, err := s.chatTurns(context.Background(), session.ID)
	if err != nil || len(turns) == 0 || session.Run == nil || turns[len(turns)-1].Run != session.Run.ID {
		return "", "", err
	}
	tool := turns[len(turns)-1].ToolID
	if !s.chatReady(tool) {
		return "", "", nil
	}
	for i := len(turns) - 1; i >= 0 && turns[i].ToolID == tool; i-- {
		if turns[i].Native != "" {
			return tool, turns[i].Native, nil
		}
	}
	return "", "", nil
}

// chatReady tells if the tool with the ID id is on and has chat.
func (s *Server) chatReady(id string) bool {
	settings, err := s.store.Settings()
	if err != nil {
		return false
	}
	reg, err := settings.Registry()
	if err != nil {
		return false
	}
	for _, tool := range settings.Tools {
		if tool.ID == id {
			return hasChat(reg, tool)
		}
	}
	return false
}

// outputTime is the time when the server recorded the output bytes of a run before end.
type outputTime struct {
	end     int
	created string
}

// runOutput returns the recorded output bytes of a run, and the time of each output
// event.
func (s *Server) runOutput(ctx context.Context, sid history.SessionID, run history.RunID) ([]byte, []outputTime, error) {
	var output bytes.Buffer
	var times []outputTime
	var after int64
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		events, err := s.store.TerminalPage(sid, run, after, math.MaxInt64)
		if err != nil {
			return nil, nil, err
		}
		if len(events) == 0 {
			return output.Bytes(), times, nil
		}
		for _, event := range events {
			after = event.Seq
			if event.Kind == history.EventOutput {
				output.Write(event.Data)
				times = append(times, outputTime{end: output.Len(), created: event.Created})
			}
		}
	}
}

// terminalEscape matches the escape sequences that a shell prints around the output of a
// command. The JSON of the stream escapes each control character, so a JSON line has no
// such sequence of its own.
var terminalEscape = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[()][0-9A-Za-z]|[@-_])|\r`)

// streamEvent is one line of the output of a chat turn. Claude prints the events of
// claude -p --output-format stream-json --verbose, Codex the events of codex exec --json,
// and pi the events of pi -p --mode json. Antigravity prints the events of agy
// --output-format stream-json, which have an event field in place of type. The type of
// the event tells the format.
type streamEvent struct {
	Type           string          `json:"type"`
	Subtype        string          `json:"subtype"`
	Event          string          `json:"event"`
	ID             string          `json:"id"`
	SessionID      string          `json:"session_id"`
	ThreadID       string          `json:"thread_id"`
	ConversationID string          `json:"conversation_id"`
	Message        json.RawMessage `json:"message"`
	Item           json.RawMessage `json:"item"`
	StepUpdate     *agyStep        `json:"step_update"`
	Error          *struct {
		Message string `json:"message"`
	} `json:"error"`
	Result            json.RawMessage `json:"result"`
	IsError           bool            `json:"is_error"`
	DurationMS        int64           `json:"duration_ms"`
	PermissionDenials []struct {
		ToolName  string          `json:"tool_name"`
		ToolInput json.RawMessage `json:"tool_input"`
	} `json:"permission_denials"`
	ToolCallID  string `json:"toolCallId"`
	ToolIsError bool   `json:"isError"`
	Aborted     bool   `json:"aborted"`
	ToolUseID   string `json:"tool_use_id"`
}

// streamBlock is a content block of a message of Claude or of pi.
type streamBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Arguments json.RawMessage `json:"arguments"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// codexItem is the item of an item.started or an item.completed event of Codex.
type codexItem struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	Command  string `json:"command"`
	Output   string `json:"aggregated_output"`
	ExitCode *int   `json:"exit_code"`
	Status   string `json:"status"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// agyStep is the step of a step_update event of Antigravity. An agent response sends
// its text in parts.
type agyStep struct {
	Index    int    `json:"step_index"`
	State    string `json:"state"`
	Type     string `json:"step_type"`
	ToolName string `json:"tool_name"`
	Text     string `json:"text_delta"`
	ToolInfo struct {
		Parameters json.RawMessage `json:"parameters"`
		Output     string          `json:"output"`
		Error      *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"tool_info"`
}

// agyResult is the result of the result event of Antigravity. Its duration counts the
// whole conversation, so a turn takes the duration of its run.
type agyResult struct {
	Status        string `json:"status"`
	Response      string `json:"response"`
	DeniedActions []struct {
		DisplayName string `json:"display_name"`
	} `json:"denied_actions"`
}

// codexRejected marks the error line that Codex prints when codex exec rejects an
// approval request.
const codexRejected = `Rejected(\"approval request failed\")`

// chatParser holds the state of parseChatTurn. tools maps the ID of a tool call, an item,
// or a step to its step in turn. reply is the latest text of the agent, the reply of a
// format whose result does not repeat it. at is the time when the server recorded the
// end of the current line.
type chatParser struct {
	turn   *protocol.ChatTurn
	tools  map[string]int
	texts  map[string]string
	reply  string
	denied []int
	other  []string
	echo   string
	at     string
}

// echoMark returns the end of a startup command without its spaces. The shell echoes the
// command when it reads it. Where the echo wraps at the end of a row, the line editor of
// the shell adds a space, and zsh also repeats a character. Thus hasEcho compares the
// mark as a subsequence.
func echoMark(command string) string {
	const size = 32
	mark := strings.Join(strings.Fields(command), "")
	if len(mark) > size {
		mark = mark[len(mark)-size:]
	}
	return mark
}

// hasEcho tells if line has the bytes of mark in their order, with any bytes between
// them.
func hasEcho(line, mark string) bool {
	i := 0
	for j := 0; j < len(line) && i < len(mark); j++ {
		if line[j] == mark[i] {
			i++
		}
	}
	return mark != "" && i == len(mark)
}

// parseChatTurn derives the steps and the reply of a turn from its recorded output. times
// are the times of the output events, and give the times of the tool steps. A line that
// is not an event counts as a problem line, after the echo of command, the startup
// command of the turn.
func parseChatTurn(output []byte, times []outputTime, command string, turn *protocol.ChatTurn) {
	p := chatParser{turn: turn, tools: map[string]int{}, texts: map[string]string{}, echo: echoMark(command)}
	start, k := 0, 0
	for _, raw := range bytes.Split(output, []byte("\n")) {
		// A line ends with its line feed, in the event that holds that byte.
		end := start + len(raw)
		start = end + 1
		for k < len(times)-1 && times[k].end <= end {
			k++
		}
		if k < len(times) {
			p.at = times[k].created
		}
		line := terminalEscape.ReplaceAll(raw, nil)
		var event streamEvent
		start := bytes.IndexByte(line, '{')
		if start < 0 || json.Unmarshal(line[start:], &event) != nil || (event.Type == "" && event.Event == "") {
			p.text(strings.TrimSpace(string(line)))
			continue
		}
		turn.Native = nativeID(event.SessionID, turn.Native)
		if event.Event != "" {
			p.agy(event)
			continue
		}
		switch event.Type {
		case "assistant", "user":
			p.claudeMessage(event)
		case "system":
			// Claude Code reports the duration of a Bash call. A call can wait for an earlier
			// call of the same message, so the time between its lines can be longer.
			if i, ok := p.tools[event.ToolUseID]; ok && event.Subtype == "task_notification" && event.DurationMS > 0 {
				turn.Steps[i].DurationMS = event.DurationMS
			}
		case "result":
			var text string
			json.Unmarshal(event.Result, &text)
			turn.Result, turn.Reply, turn.ReplyError = true, text, event.IsError
			turn.DurationMS = event.DurationMS
			turn.Denials = nil
			for _, denial := range event.PermissionDenials {
				turn.Denials = append(turn.Denials, denial.ToolName+": "+toolInput(denial.ToolInput))
			}
		case "thread.started":
			turn.Native = nativeID(event.ThreadID, turn.Native)
		case "item.started", "item.updated", "item.completed":
			p.codexStep(event)
		case "turn.completed":
			turn.Result, turn.Reply = true, p.reply
		case "turn.failed":
			turn.Result, turn.ReplyError = true, true
			if event.Error != nil {
				turn.Reply = event.Error.Message
			}
		case "error":
			var message string
			if json.Unmarshal(event.Message, &message) == nil && message != "" {
				p.other = append(p.other, message)
			}
		case "session":
			turn.Native = nativeID(event.ID, turn.Native)
		case "message_end":
			p.piMessage(event)
		case "tool_execution_start":
			if i, ok := p.tools[event.ToolCallID]; ok && !turn.Steps[i].Done {
				turn.Steps[i].Started = p.at
			}
		case "tool_execution_end":
			if i, ok := p.tools[event.ToolCallID]; ok {
				var result struct {
					Content json.RawMessage `json:"content"`
				}
				json.Unmarshal(event.Result, &result)
				turn.Steps[i].Done, turn.Steps[i].Error = true, event.ToolIsError
				turn.Steps[i].Output = cut(resultText(result.Content), chatStepOutput)
				p.end(i)
			}
		case "agent_end":
			if !turn.ReplyError {
				turn.Reply = p.reply
			}
			turn.Result = true
		}
	}
	for _, i := range p.denied {
		turn.Denials = append(turn.Denials, turn.Steps[i].Name+": "+turn.Steps[i].Input)
	}
	// The result repeats the last text of the turn.
	if n := len(turn.Steps); turn.Result && n > 0 && turn.Steps[n-1].Kind == protocol.ChatText && turn.Steps[n-1].Text == cut(strings.TrimSpace(turn.Reply), chatStepText) {
		turn.Steps = turn.Steps[:n-1]
	}
	if !turn.Result && len(p.other) > 0 {
		turn.Problem = cut(strings.Join(p.other, "\n"), chatProblem)
	}
}

// text handles a line that is not an event.
func (p *chatParser) text(text string) {
	switch {
	case strings.Contains(text, codexRejected):
		for i := len(p.turn.Steps) - 1; i >= 0; i-- {
			if p.turn.Steps[i].Kind == protocol.ChatTool && !p.turn.Steps[i].Done {
				p.denied = append(p.denied, i)
				break
			}
		}
	case hasEcho(text, p.echo):
		p.other = nil
	case text == "exit" || text == "logout":
	case text != "":
		p.other = append(p.other, text)
	}
}

// step adds the step of id, or replaces it when it exists. A tool step that starts before
// it is done gets the times of both lines. A tool step that is done in its first line has
// no times.
func (p *chatParser) step(id string, step protocol.ChatStep) {
	if i, ok := p.tools[id]; ok {
		step.Started, step.Ended = p.turn.Steps[i].Started, p.turn.Steps[i].Ended
		p.turn.Steps[i] = step
		if step.Done {
			p.end(i)
		}
		return
	}
	if step.Kind == protocol.ChatTool && !step.Done {
		step.Started = p.at
	}
	p.tools[id] = len(p.turn.Steps)
	p.turn.Steps = append(p.turn.Steps, step)
}

// end gives the step at i the time of the current line as its end.
func (p *chatParser) end(i int) {
	if step := &p.turn.Steps[i]; step.Started != "" && step.Ended == "" {
		step.Ended = p.at
	}
}

// claudeMessage adds the steps of an assistant or a user message of Claude.
func (p *chatParser) claudeMessage(event streamEvent) {
	var message struct {
		Content []streamBlock `json:"content"`
	}
	if json.Unmarshal(event.Message, &message) != nil {
		return
	}
	for _, block := range message.Content {
		switch block.Type {
		case "thinking":
			p.thinking(block.Thinking)
		case "text":
			if event.Type == "assistant" {
				p.agentText(block.Text)
			}
		case "tool_use":
			p.step(block.ID, protocol.ChatStep{Kind: protocol.ChatTool, Name: block.Name, Input: toolInput(block.Input)})
		case "tool_result":
			if i, ok := p.tools[block.ToolUseID]; ok {
				p.turn.Steps[i].Done, p.turn.Steps[i].Error = true, block.IsError
				p.turn.Steps[i].Output = cut(resultText(block.Content), chatStepOutput)
				p.end(i)
			}
		}
	}
}

// piMessage adds the steps of an assistant message of pi. A message that stopped with
// an error makes the error the reply.
func (p *chatParser) piMessage(event streamEvent) {
	var message struct {
		Role         string        `json:"role"`
		Content      []streamBlock `json:"content"`
		StopReason   string        `json:"stopReason"`
		ErrorMessage string        `json:"errorMessage"`
	}
	if json.Unmarshal(event.Message, &message) != nil || message.Role != "assistant" {
		return
	}
	for _, block := range message.Content {
		switch block.Type {
		case "thinking":
			p.thinking(block.Thinking)
		case "text":
			p.agentText(block.Text)
		case "toolCall":
			// Pi can run the calls of a message one after the other, so a call starts at
			// its tool_execution_start line.
			_, known := p.tools[block.ID]
			p.step(block.ID, protocol.ChatStep{Kind: protocol.ChatTool, Name: block.Name, Input: toolInput(block.Arguments)})
			if !known {
				p.turn.Steps[p.tools[block.ID]].Started = ""
			}
		}
	}
	if message.StopReason == "error" || message.StopReason == "aborted" {
		p.turn.ReplyError, p.turn.Reply = true, message.ErrorMessage
		if p.turn.Reply == "" {
			p.turn.Reply = "The model stopped: " + message.StopReason + "."
		}
	}
}

// codexStep adds or updates the step of a Codex item.
func (p *chatParser) codexStep(event streamEvent) {
	var item codexItem
	if json.Unmarshal(event.Item, &item) != nil || item.Type == "" {
		return
	}
	done := event.Type == "item.completed"
	step := protocol.ChatStep{Kind: protocol.ChatTool, Name: item.Type, Done: done}
	switch item.Type {
	case "agent_message":
		if done {
			p.agentText(item.Text)
		}
		return
	case "reasoning":
		if done {
			p.thinking(item.Text)
		}
		return
	case "command_execution":
		step.Name, step.Input = "Shell", cut(strings.Join(strings.Fields(unwrapShell(item.Command)), " "), chatInputText)
		step.Output = cut(item.Output, chatStepOutput)
		step.Error = item.Status == "failed" || (item.ExitCode != nil && *item.ExitCode != 0)
	default:
		var fields map[string]json.RawMessage
		json.Unmarshal(event.Item, &fields)
		delete(fields, "id")
		delete(fields, "type")
		delete(fields, "status")
		rest, _ := json.Marshal(fields)
		step.Input = toolInput(rest)
		step.Error = item.Status == "failed" || item.Error != nil
		if item.Error != nil {
			step.Output = cut(item.Error.Message, chatStepOutput)
		}
	}
	p.step(item.ID, step)
}

// agy handles an event of Antigravity. A tool that failed for lack of permission is a
// denial.
func (p *chatParser) agy(event streamEvent) {
	switch event.Event {
	case "init":
		p.turn.Native = nativeID(event.ConversationID, p.turn.Native)
	case "step_update":
		step := event.StepUpdate
		if step == nil {
			return
		}
		id := fmt.Sprint(step.Index)
		switch step.Type {
		case "agent_response":
			if step.Text == "" && p.texts[id] == "" {
				return
			}
			p.texts[id] += step.Text
			p.reply = strings.TrimSpace(p.texts[id])
			p.step(id, protocol.ChatStep{Kind: protocol.ChatText, Text: cut(p.reply, chatStepText)})
		case "tool":
			tool := protocol.ChatStep{Kind: protocol.ChatTool, Name: step.ToolName, Input: toolInput(step.ToolInfo.Parameters), Done: step.State == "DONE" || step.State == "ERROR", Error: step.State == "ERROR"}
			tool.Output = cut(step.ToolInfo.Output, chatStepOutput)
			if step.ToolInfo.Error != nil {
				tool.Output = cut(step.ToolInfo.Error.Message, chatStepOutput)
			}
			p.step(id, tool)
			if step.ToolInfo.Error != nil && strings.Contains(step.ToolInfo.Error.Message, "denied permission") {
				p.denied = append(p.denied, p.tools[id])
			}
		}
	case "result":
		var result agyResult
		if json.Unmarshal(event.Result, &result) != nil {
			return
		}
		p.turn.Result, p.turn.Reply = true, strings.TrimSpace(result.Response)
		p.turn.ReplyError = result.Status != "SUCCESS"
		if len(p.denied) == 0 {
			for _, action := range result.DeniedActions {
				p.turn.Denials = append(p.turn.Denials, action.DisplayName)
			}
		}
	}
}

func (p *chatParser) thinking(text string) {
	if text = strings.TrimSpace(text); text != "" {
		p.turn.Steps = append(p.turn.Steps, protocol.ChatStep{Kind: protocol.ChatThinking, Text: cut(text, chatStepText)})
	}
}

// agentText adds a text of the agent as a step. The latest one is the reply of a format
// whose result does not repeat it.
func (p *chatParser) agentText(text string) {
	if text = strings.TrimSpace(text); text != "" {
		p.reply = text
		p.turn.Steps = append(p.turn.Steps, protocol.ChatStep{Kind: protocol.ChatText, Text: cut(text, chatStepText)})
	}
}

// unwrapShell gives the script of a command of the form SHELL -lc 'SCRIPT'.
func unwrapShell(command string) string {
	_, script, ok := strings.Cut(command, " -lc ")
	if !ok || len(script) < 2 {
		return command
	}
	if quote := script[0]; (quote == '\'' || quote == '"') && script[len(script)-1] == quote {
		return script[1 : len(script)-1]
	}
	return script
}

// nativeID returns id when it can be a native session ID, or else the earlier ID. The
// output of a turn is untrusted, and the next turn passes the ID to the shell.
func nativeID(id string, earlier protocol.NativeSessionID) protocol.NativeSessionID {
	if plugin.ValidNativeID(id) {
		return protocol.NativeSessionID(id)
	}
	return earlier
}

// toolInput gives the main argument of a tool call, such as a command or a path, or the
// compact JSON of its input.
func toolInput(input json.RawMessage) string {
	var fields map[string]any
	if json.Unmarshal(input, &fields) == nil {
		lower := make(map[string]any, len(fields))
		for key, value := range fields {
			lower[strings.ToLower(key)] = value
		}
		for _, key := range []string{"command", "commandline", "file_path", "path", "absolutepath", "targetfile", "pattern", "url", "query", "description", "prompt"} {
			if text, ok := lower[key].(string); ok && text != "" {
				return cut(strings.Join(strings.Fields(text), " "), chatInputText)
			}
		}
	}
	var compact bytes.Buffer
	if json.Compact(&compact, input) != nil {
		return ""
	}
	return cut(compact.String(), chatInputText)
}

// resultText gives the text of a tool result: a string, or a list of text blocks.
func resultText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" {
			parts = append(parts, block.Text)
		} else {
			parts = append(parts, fmt.Sprintf("[%s]", block.Type))
		}
	}
	return strings.Join(parts, "\n")
}

// cut shortens text to at most limit bytes, at a character boundary, and marks the cut.
func cut(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	end := limit
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…"
}

// chatTranscript gives the steps and the reply of a chat turn as Markdown, for the handoff
// folder. The message of the turn is in messages.md.
func chatTranscript(turn protocol.ChatTurn) string {
	var b strings.Builder
	b.WriteString("This chat turn ran the CLI once. bbflow derived this text from its recorded output, and it cut long text.\n\n## Steps\n\n")
	if len(turn.Steps) == 0 {
		b.WriteString("None.\n")
	}
	for _, step := range turn.Steps {
		switch step.Kind {
		case protocol.ChatThinking:
			b.WriteString("- Thinking:\n\n" + indent(step.Text) + "\n")
		case protocol.ChatText:
			b.WriteString("- Text:\n\n" + indent(step.Text) + "\n")
		case protocol.ChatTool:
			fmt.Fprintf(&b, "- Tool %s: %s", step.Name, code(step.Input))
			if step.Error {
				b.WriteString(" (failed)")
			}
			b.WriteString("\n")
			if step.Output != "" {
				b.WriteString("\n" + indent(fenced(step.Output)) + "\n")
			}
		}
	}
	b.WriteString("\n## Reply\n\n")
	switch {
	case turn.Result && turn.ReplyError:
		b.WriteString("The turn failed: " + turn.Reply + "\n")
	case turn.Result:
		b.WriteString(turn.Reply + "\n")
	case turn.Problem != "":
		b.WriteString("The turn ended without a result. The CLI printed:\n\n" + fenced(turn.Problem) + "\n")
	default:
		b.WriteString("The turn ended without a result.\n")
	}
	if len(turn.Denials) > 0 {
		b.WriteString("\n## Denied without a prompt\n\n")
		for _, denial := range turn.Denials {
			b.WriteString("- " + code(denial) + "\n")
		}
	}
	return b.String()
}

// indent indents each line of text for a list item.
func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n  ")
}
