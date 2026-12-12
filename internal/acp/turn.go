// Package acp is the client side of the Agent Client Protocol (ACP) for one chat turn.
// The agent reads and writes JSON-RPC 2.0 messages, one on each line of its standard input
// and output. The caller starts the agent, records each line, passes each line of the
// agent to Receive, and calls End when the output of the agent ends.
package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// protocolVersion is the ACP version that bbflow speaks.
const protocolVersion = 1

// Turn is one chat turn.
type Turn struct {
	// Message is the text of the prompt.
	Message string
	// Resume is the ID of the ACP session that the turn continues, or empty for a new
	// session.
	Resume string
	// Folder is the handoff folder that a new session gets as an additional directory,
	// or empty.
	Folder string
	// Model, Effort, and Mode are the values of the session config options of the
	// categories model, thought_level, and mode. An empty value keeps the choice of the
	// agent.
	Model, Effort, Mode string
	// Dir is the working directory of the session.
	Dir string
}

// Client is the client side of the connection to one agent.
type Client struct {
	send    func(line []byte) error
	writeMu sync.Mutex
	mu      sync.Mutex
	next    int
	pending map[string]chan response
	ended   bool
	end     chan struct{}
}

// NewClient returns a client that writes each line to the agent with send. send gets
// the line without its line end.
func NewClient(send func(line []byte) error) *Client {
	return &Client{send: send, pending: map[string]chan response{}, end: make(chan struct{})}
}

// response is the answer of the agent to a request of the client.
type response struct {
	result json.RawMessage
	err    *rpcError
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	return e.Message
}

// message is a JSON-RPC message.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// incoming is a JSON-RPC message from the agent.
type incoming struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

// Receive handles one line of the agent. It answers a request of the agent, and it passes
// a response to its request. Other lines change nothing.
func (c *Client) Receive(line []byte) {
	var m incoming
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch {
	case m.Method != "" && len(m.ID) > 0:
		c.answer(m)
	case m.Method == "" && len(m.ID) > 0:
		c.mu.Lock()
		reply, ok := c.pending[string(m.ID)]
		delete(c.pending, string(m.ID))
		c.mu.Unlock()
		if ok {
			reply <- response{result: m.Result, err: m.Error}
		}
	}
}

// End tells that the output of the agent ended. Each request then fails.
func (c *Client) End() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ended {
		c.ended = true
		close(c.end)
	}
}

// write sends a message to the agent.
func (c *Client) write(m message) error {
	m.JSONRPC = "2.0"
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.send(data)
}

// answer answers a request of the agent. A chat has no approval prompts, so the client
// rejects each permission request once. It offers no other client method.
func (c *Client) answer(m incoming) {
	if m.Method != "session/request_permission" {
		c.write(message{ID: m.ID, Error: &rpcError{Code: -32601, Message: "Method not found: bbflow offers no " + m.Method}})
		return
	}
	var params struct {
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	json.Unmarshal(m.Params, &params)
	outcome := map[string]string{"outcome": "cancelled"}
	for _, option := range params.Options {
		if option.Kind == "reject_once" {
			outcome = map[string]string{"outcome": "selected", "optionId": option.OptionID}
			break
		}
	}
	c.write(message{ID: m.ID, Result: map[string]any{"outcome": outcome}})
}

// call sends a request and waits for its response.
func (c *Client) call(method string, params any) (json.RawMessage, error) {
	return c.request(method, params, nil)
}

// request sends a request and waits for its response. sent, when it is not nil, runs
// after the write of the request, with its error.
func (c *Client) request(method string, params any, sent func(error)) (json.RawMessage, error) {
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return nil, fmt.Errorf("the agent ended before it answered %s", method)
	}
	c.next++
	id := strconv.Itoa(c.next)
	reply := make(chan response, 1)
	c.pending[id] = reply
	c.mu.Unlock()
	err := c.write(message{ID: json.RawMessage(id), Method: method, Params: params})
	if sent != nil {
		sent(err)
	}
	if err != nil {
		return nil, fmt.Errorf("send %s: %w", method, err)
	}
	select {
	case r := <-reply:
		if r.err != nil {
			return nil, fmt.Errorf("%s failed: %w", method, r.err)
		}
		return r.result, nil
	case <-c.end:
		return nil, fmt.Errorf("the agent ended before it answered %s", method)
	}
}

// capabilities are the agent capabilities that a turn uses.
type capabilities struct {
	LoadSession         bool `json:"loadSession"`
	SessionCapabilities struct {
		Resume                *struct{} `json:"resume"`
		AdditionalDirectories *struct{} `json:"additionalDirectories"`
	} `json:"sessionCapabilities"`
}

// session is the result of session/new, session/resume, and session/load.
type session struct {
	SessionID     string         `json:"sessionId"`
	ConfigOptions []configOption `json:"configOptions"`
	Modes         *struct {
		AvailableModes []struct {
			ID string `json:"id"`
		} `json:"availableModes"`
	} `json:"modes"`
}

// configOption is a session config option. A select option lists its values, or groups
// of values.
type configOption struct {
	ID           string          `json:"id"`
	Category     string          `json:"category"`
	Type         string          `json:"type"`
	CurrentValue json.RawMessage `json:"currentValue"`
	Options      []struct {
		Value   string `json:"value"`
		Options []struct {
			Value string `json:"value"`
		} `json:"options"`
	} `json:"options"`
}

// values lists the values of a select option.
func (o configOption) values() []string {
	var values []string
	for _, option := range o.Options {
		if option.Value != "" {
			values = append(values, option.Value)
		}
		for _, grouped := range option.Options {
			values = append(values, grouped.Value)
		}
	}
	return values
}

// Turn initializes the connection, opens the session, sets the choices, and sends the
// prompt. It returns when the agent answers the prompt, or when the turn fails. version
// is the version of bbflow.
//
// before runs before the write of the prompt. Its error ends the turn, and the prompt
// does not go out. sent runs after the write of the prompt, with its error. Both can be
// nil. The server uses them to record the message of the turn.
func (c *Client) Turn(turn Turn, version string, before func() error, sent func(error)) error {
	result, err := c.call("initialize", map[string]any{
		"protocolVersion":    protocolVersion,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]string{"name": "bbflow", "version": version},
	})
	if err != nil {
		return err
	}
	var init struct {
		ProtocolVersion   int          `json:"protocolVersion"`
		AgentCapabilities capabilities `json:"agentCapabilities"`
	}
	if err = json.Unmarshal(result, &init); err != nil {
		return fmt.Errorf("read the answer to initialize: %w", err)
	}
	if init.ProtocolVersion != protocolVersion {
		return fmt.Errorf("the agent speaks ACP version %d; bbflow speaks version %d", init.ProtocolVersion, protocolVersion)
	}
	caps := init.AgentCapabilities
	params := map[string]any{"cwd": turn.Dir, "mcpServers": []any{}}
	method := "session/new"
	switch {
	case turn.Resume == "":
		if turn.Folder != "" && caps.SessionCapabilities.AdditionalDirectories != nil {
			params["additionalDirectories"] = []string{turn.Folder}
		}
	case caps.SessionCapabilities.Resume != nil:
		method, params["sessionId"] = "session/resume", turn.Resume
	case caps.LoadSession:
		method, params["sessionId"] = "session/load", turn.Resume
	default:
		return errors.New("the agent cannot resume a session")
	}
	if result, err = c.call(method, params); err != nil {
		return err
	}
	var s session
	if err = json.Unmarshal(result, &s); err != nil {
		return fmt.Errorf("read the answer to %s: %w", method, err)
	}
	if turn.Resume != "" {
		s.SessionID = turn.Resume
	}
	if s.SessionID == "" {
		return fmt.Errorf("the answer to %s has no session ID", method)
	}
	for _, choice := range []struct{ category, value, name string }{
		{"model", turn.Model, "model"}, {"thought_level", turn.Effort, "thinking effort"}, {"mode", turn.Mode, "permission mode"},
	} {
		if choice.value != "" {
			if err = c.choose(&s, choice.category, choice.value, choice.name); err != nil {
				return err
			}
		}
	}
	if before != nil {
		if err = before(); err != nil {
			return err
		}
	}
	_, err = c.request("session/prompt", map[string]any{
		"sessionId": s.SessionID,
		"prompt":    []map[string]string{{"type": "text", "text": turn.Message}},
	}, sent)
	return err
}

// choose sets the select config option of category to value. Without such an option, a
// mode can be a session mode.
func (c *Client) choose(s *session, category, value, name string) error {
	for _, option := range s.ConfigOptions {
		if option.Category != category || option.Type != "select" {
			continue
		}
		values := option.values()
		if !slices.Contains(values, value) {
			return fmt.Errorf("the agent has no %s %q; it offers %s", name, value, strings.Join(values, ", "))
		}
		var current string
		if json.Unmarshal(option.CurrentValue, &current) == nil && current == value {
			return nil
		}
		result, err := c.call("session/set_config_option", map[string]string{"sessionId": s.SessionID, "configId": option.ID, "value": value})
		if err != nil {
			return err
		}
		var update struct {
			ConfigOptions []configOption `json:"configOptions"`
		}
		if json.Unmarshal(result, &update) == nil && update.ConfigOptions != nil {
			s.ConfigOptions = update.ConfigOptions
		}
		return nil
	}
	if category == "mode" && s.Modes != nil {
		var modes []string
		for _, mode := range s.Modes.AvailableModes {
			modes = append(modes, mode.ID)
		}
		if !slices.Contains(modes, value) {
			return fmt.Errorf("the agent has no %s %q; it offers %s", name, value, strings.Join(modes, ", "))
		}
		_, err := c.call("session/set_mode", map[string]string{"sessionId": s.SessionID, "modeId": value})
		return err
	}
	return fmt.Errorf("the agent offers no %s choice over ACP", name)
}
