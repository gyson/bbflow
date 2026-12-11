package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"bbflow/internal/protocol"
)

// An ACP turn records the JSON-RPC messages between bbflow and the CLI: a stdin event
// for each message that bbflow sent, and a stdout event for each message of the CLI. The
// steps of the turn come from the session updates after the prompt. Updates before it
// replay the history of session/load.

// acpMessage is a JSON-RPC message of an ACP turn.
type acpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// acpToolCall is a tool call of a tool_call or a tool_call_update, or of a permission
// request. An update has only the fields that changed. Name is not in ACP, but agents
// such as Antigravity send it.
type acpToolCall struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title"`
	Name       string          `json:"name"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Content    json.RawMessage `json:"content"`
	RawInput   json.RawMessage `json:"rawInput"`
	RawOutput  json.RawMessage `json:"rawOutput"`
}

// acpState is the ACP part of a chatParser. The agent sends a text or a thought in
// chunks. The chunks of one kind in a row make one step. text collects the chunks of the
// open step, and chunk is the index of that step, or -1 until a chunk has a character
// other than a space. base is the number of steps when the chunks began.
type acpState struct {
	resume   bool
	prompted bool
	open     bool
	kind     protocol.ChatStepKind
	chunk    int
	base     int
	text     strings.Builder
}

// acpMessageOf reads a JSON-RPC message, and tells if the line was one.
func acpMessageOf(line []byte) (acpMessage, bool) {
	var m acpMessage
	if !bytes.Contains(line, []byte(`"jsonrpc"`)) || json.Unmarshal(line, &m) != nil || m.JSONRPC != "2.0" {
		return m, false
	}
	return m, true
}

// acpSent handles a message that bbflow sent to the CLI.
func (p *chatParser) acpSent(line []byte) {
	m, ok := acpMessageOf(line)
	if !ok || m.Method != "session/prompt" {
		return
	}
	var params struct {
		SessionID string `json:"sessionId"`
	}
	json.Unmarshal(m.Params, &params)
	p.acp.prompted = true
	// The next turn resumes the session only when the agent can.
	if p.acp.resume {
		p.turn.Native = nativeID(params.SessionID, p.turn.Native)
	}
}

// acpReceived handles a line of the CLI, and tells if it was a JSON-RPC message.
func (p *chatParser) acpReceived(line []byte) bool {
	m, ok := acpMessageOf(line)
	if !ok {
		return false
	}
	switch {
	case !p.acp.prompted:
		// The initialize result tells if the agent can resume a session. The other
		// messages before the prompt set up the session. The run detail has the error
		// that ends a turn there.
		var result struct {
			Capabilities *struct {
				LoadSession bool `json:"loadSession"`
				Session     struct {
					Resume *json.RawMessage `json:"resume"`
				} `json:"sessionCapabilities"`
			} `json:"agentCapabilities"`
		}
		if m.Method == "" && json.Unmarshal(m.Result, &result) == nil && result.Capabilities != nil {
			p.acp.resume = result.Capabilities.LoadSession || result.Capabilities.Session.Resume != nil
		}
	case m.Method == "session/update":
		p.acpUpdate(m.Params)
	case m.Method == "session/request_permission":
		var params struct {
			ToolCall acpToolCall `json:"toolCall"`
		}
		json.Unmarshal(m.Params, &params)
		// bbflow rejects each permission request.
		p.acpTool(params.ToolCall)
		p.denied = append(p.denied, p.tools[params.ToolCall.ToolCallID])
	case m.Method != "":
	case m.Error != nil:
		p.endChunk()
		p.turn.Result, p.turn.ReplyError, p.turn.Reply = true, true, m.Error.Message
	default:
		var result struct {
			StopReason string `json:"stopReason"`
		}
		if json.Unmarshal(m.Result, &result) != nil || result.StopReason == "" {
			break
		}
		p.endChunk()
		p.turn.Result, p.turn.Reply = true, p.reply
		if result.StopReason != "end_turn" {
			p.turn.ReplyError, p.turn.Reply = true, "The agent stopped: "+result.StopReason+"."
		}
	}
	return true
}

// acpUpdate handles a session update of the turn.
func (p *chatParser) acpUpdate(raw json.RawMessage) {
	var params struct {
		Update struct {
			acpToolCall
			SessionUpdate string `json:"sessionUpdate"`
		} `json:"update"`
	}
	if json.Unmarshal(raw, &params) != nil {
		return
	}
	update := params.Update
	switch update.SessionUpdate {
	case "agent_message_chunk":
		p.acpChunk(protocol.ChatText, acpBlockText(update.Content))
	case "agent_thought_chunk":
		p.acpChunk(protocol.ChatThinking, acpBlockText(update.Content))
	case "tool_call", "tool_call_update":
		p.acpTool(update.acpToolCall)
	}
}

// acpChunk adds a chunk of a text or a thought.
func (p *chatParser) acpChunk(kind protocol.ChatStepKind, text string) {
	a := &p.acp
	last := len(p.turn.Steps)
	if !a.open || a.kind != kind || (a.chunk >= 0 && a.chunk != last-1) || (a.chunk < 0 && a.base != last) {
		p.endChunk()
		a.open, a.kind, a.chunk, a.base = true, kind, -1, last
	}
	a.text.WriteString(text)
	if a.chunk < 0 && strings.TrimSpace(text) != "" {
		a.chunk = last
		p.turn.Steps = append(p.turn.Steps, protocol.ChatStep{Kind: kind})
	}
}

// endChunk sets the text of the step of the open chunks. The latest text is the reply.
func (p *chatParser) endChunk() {
	a := &p.acp
	if !a.open {
		return
	}
	if a.chunk >= 0 {
		text := strings.TrimSpace(a.text.String())
		p.turn.Steps[a.chunk].Text = cut(text, chatStepText)
		if a.kind == protocol.ChatText {
			p.reply = text
		}
	}
	a.open, a.chunk = false, -1
	a.text.Reset()
}

// acpTool adds or updates the step of a tool call.
func (p *chatParser) acpTool(call acpToolCall) {
	step := protocol.ChatStep{Kind: protocol.ChatTool}
	if i, ok := p.tools[call.ToolCallID]; ok {
		step = p.turn.Steps[i]
	}
	switch {
	case call.Name != "":
		step.Name = call.Name
	case call.Kind != "" && step.Name == "":
		step.Name = call.Kind
	case step.Name == "":
		step.Name = "tool"
	}
	if input := string(call.RawInput); input != "" && input != "null" {
		step.Input = toolInput(call.RawInput)
	} else if call.Title != "" && step.Input == "" {
		step.Input = cut(strings.Join(strings.Fields(call.Title), " "), chatInputText)
	}
	switch call.Status {
	case "completed", "failed":
		step.Done, step.Error = true, call.Status == "failed"
	case "pending", "in_progress":
		step.Done, step.Error = false, false
	}
	if output := acpOutput(call.Content); output != "" {
		step.Output = cut(output, chatStepOutput)
	} else if output := acpRawText(call.RawOutput); output != "" {
		step.Output = cut(output, chatStepOutput)
	}
	p.step(call.ToolCallID, step)
}

// acpBlockText gives the text of a content block, or its type for another block.
func acpBlockText(raw json.RawMessage) string {
	var block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &block) != nil || block.Type == "" {
		return ""
	}
	if block.Type == "text" {
		return block.Text
	}
	return fmt.Sprintf("[%s]", block.Type)
}

// acpOutput gives the text of the content of a tool call.
func acpOutput(raw json.RawMessage) string {
	var items []struct {
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
		Path    string          `json:"path"`
	}
	if json.Unmarshal(raw, &items) != nil {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		switch item.Type {
		case "content":
			parts = append(parts, acpBlockText(item.Content))
		case "diff":
			parts = append(parts, fmt.Sprintf("[diff %s]", item.Path))
		default:
			parts = append(parts, fmt.Sprintf("[%s]", item.Type))
		}
	}
	return strings.Join(parts, "\n")
}

// acpRawText gives the raw output of a tool call: a string, or compact JSON. An empty
// object has no text.
func acpRawText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return ""
	}
	if output := compact.String(); output != "{}" && output != "null" && output != "[]" {
		return output
	}
	return ""
}
