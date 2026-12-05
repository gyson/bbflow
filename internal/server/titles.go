package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"bbflow/internal/guard"
	"bbflow/internal/history"
	"bbflow/internal/models"
	"bbflow/internal/protocol"
)

const (
	// titleTimeout limits one title command. Agent CLIs can need several seconds to start.
	titleTimeout = 90 * time.Second
	// titleInput limits the message text that the title command receives.
	titleInput = 2000
	// titleOutput limits the output that the server reads from the title command.
	titleOutput = 64 << 10
	// titleRunes is the maximum length of a session name.
	titleRunes = 200
)

// titleTools holds the command of each title tool in history.TitleTools, except none and
// custom. A release can change these commands. Settings save only the ID.
// Each command reads the request on standard input and selects a small model. The Claude
// and Codex commands turn off the agent tools, hooks, plugins, and MCP servers of their
// CLI, so that the model gets only the request text. Apple runs the on-device model of
// macOS, which has no tools in this command. The empty temporary folder is not a file
// access limit. Tests replace the commands.
var titleTools = withTitleCommands([]protocol.TitleTool{
	// --restricted ignores the settings files, with their hooks and plugins. It also
	// limits @ file references to the working folder. --tools "" turns off all
	// built-in tools.
	{ID: "claude", Name: "Claude", Type: models.Claude, Prefix: `claude -p`, Suffix: ` --restricted --tools "" --strict-mcp-config`, Model: "haiku"},
	// --ignore-user-config skips config.toml, with its hooks, MCP servers, and slow
	// reasoning effort, but keeps the sign-in. The read-only sandbox and the disabled
	// features remove the tools that read files or run code. --ephemeral saves no
	// session.
	{ID: "codex", Name: "Codex", Type: models.Codex, Prefix: "codex exec --skip-git-repo-check --ephemeral --ignore-user-config --ignore-rules " +
		"--sandbox read-only --disable shell_tool --disable unified_exec --disable view_image --disable code_mode_host " +
		"--disable apps --disable plugins --disable hooks --disable multi_agent --disable browser_use --disable computer_use " +
		"--disable image_generation --disable mentions_v2 -c web_search=disabled", Suffix: " -", Model: "gpt-6-luna", Effort: "low"},
	// fm is the Apple Foundation Models CLI of macOS 27. The full system path makes sure
	// that no other program named fm on the PATH gets the message. It also works when the
	// PATH of the server does not include /usr/bin. Without a prompt argument, fm reads
	// the prompt from standard input. --model system keeps the request on the on-device
	// model. The permissive guardrail level is for transformations of the supplied text,
	// such as a summary. --greedy gives the same title for the same message. --no-stream
	// prints the answer once.
	{ID: "apple", Name: "Apple", Command: "/usr/bin/fm respond --model system --guardrails permissive-content-transformations --greedy --no-stream"},
})

// withTitleCommands sets the command of each title tool with a type to the command with
// its default model and effort.
func withTitleCommands(tools []protocol.TitleTool) []protocol.TitleTool {
	for i := range tools {
		if tools[i].Type != "" {
			tools[i].Command = titleCommand(tools[i], tools[i].Model, tools[i].Effort)
		}
	}
	return tools
}

// titleToolsWith returns the title tools with the program of each agent type at the
// start of its command. The program is the CLI path of the built-in tool of the type. See
// toolPrograms. A type without a path keeps its plain CLI name.
func titleToolsWith(programs map[string]string) []protocol.TitleTool {
	tools := slices.Clone(titleTools)
	for i := range tools {
		tool := &tools[i]
		if program := programs[tool.Type]; tool.Type != "" && program != "" && program != tool.Type {
			// The prefix of an agent title tool starts with its plain CLI name.
			tool.Prefix = program + strings.TrimPrefix(tool.Prefix, tool.Type)
			tool.Command = titleCommand(*tool, tool.Model, tool.Effort)
		}
	}
	return tools
}

// titleCommand returns the command of a title tool with a model and an effort. The
// options go between the prefix and the suffix, because the end of a title command reads
// the request. A tool without a type has one fixed command.
func titleCommand(tool protocol.TitleTool, model, effort string) string {
	if tool.Type == "" {
		return tool.Command
	}
	return models.Command(tool.Type, tool.Prefix, model, effort, "") + tool.Suffix
}

// pathMask replaces the characters that start or separate a local path in the message.
// The look-alike characters keep the text readable for the model. No path, home
// reference, or link in the masked text names a file. cleanTitle changes them back.
var pathMask = strings.NewReplacer("/", "\u2215", "~", "\u223c")
var pathUnmask = strings.NewReplacer("\u2215", "/", "\u223c", "~")

// customTitleTool is the name of the title tool that runs the custom command of the user.
const customTitleTool = "Custom"

// findTitleTool returns the title tool of a choice, with the command that the server
// runs. For custom, the command is the custom command. The other tools have a command
// from titleTools, with the model and the effort of the choice. None has no title tool.
func findTitleTool(choice history.TitleChoice) (protocol.TitleTool, error) {
	return findTitleToolWith(choice, nil)
}

// findTitleToolWith is findTitleTool with the programs of the agent types.
func findTitleToolWith(choice history.TitleChoice, programs map[string]string) (protocol.TitleTool, error) {
	id, command := choice.Tool, choice.Command
	if err := models.Validate(history.TitleType(id), choice.Model, choice.Effort, ""); err != nil {
		return protocol.TitleTool{}, fmt.Errorf("only the title tools of Claude and Codex take a model and an effort: %w", err)
	}
	if id == "custom" {
		if err := history.ValidateTitleCommand(command); err != nil {
			return protocol.TitleTool{}, err
		}
		return protocol.TitleTool{ID: id, Name: customTitleTool, Command: command}, nil
	}
	for _, tool := range titleToolsWith(programs) {
		if tool.ID == id {
			tool.Command = titleCommand(tool, choice.Model, choice.Effort)
			return tool, nil
		}
	}
	if id == "" || id == "none" {
		return protocol.TitleTool{}, errors.New("choose a title tool")
	}
	return protocol.TitleTool{}, fmt.Errorf("title tool must be one of %s", strings.Join(history.TitleTools, ", "))
}

// titleToolName returns the name of a title tool ID for a message, also for none.
func titleToolName(id string) string {
	switch id {
	case "", "none":
		return "None"
	case "custom":
		return customTitleTool
	}
	for _, tool := range titleTools {
		if tool.ID == id {
			return tool.Name
		}
	}
	return id
}

// chosenTitleTool returns the title tool of a test or a change. Only custom takes a
// command, and it needs one. The client sends the custom command, the model, and the
// effort that it shows, so the test runs exactly that command, also after another client
// saves other values.
func chosenTitleTool(choice history.TitleChoice, programs map[string]string) (protocol.TitleTool, error) {
	if choice.Tool != "custom" && choice.Command != "" {
		return protocol.TitleTool{}, errors.New("only the custom title tool takes a command")
	}
	return findTitleToolWith(choice, programs)
}

// titleSample is the message of a title test. It is like a first message of a session.
const titleSample = "The login page redirects to a blank page after sign-in. Find the cause and fix it."

// testTitleTool runs a title tool once with the sample message and returns the title. It
// saves nothing.
func (s *Server) testTitleTool(ctx context.Context, choice history.TitleChoice) (protocol.TitleTest, error) {
	tool, err := chosenTitleTool(choice, s.programs())
	if err != nil {
		return protocol.TitleTest{}, err
	}
	title, err := runTitleCommand(ctx, tool.Command, titleSample)
	return protocol.TitleTest{Title: title}, err
}

// setTitleTool saves the title tool of the settings. Each tool except none must first
// pass a title test. A failed test saves nothing, and its error tells that the tool is
// not configured. The test holds no lock, so other settings can save while it runs. The
// save applies only when no other title tool change saved during the test. A client
// that disconnects during the test cancels it, and the tool does not save.
func (s *Server) setTitleTool(ctx context.Context, choice history.TitleChoice) (protocol.TitleToolSet, error) {
	id, command := choice.Tool, choice.Command
	var result protocol.TitleToolSet
	before, err := s.store.Settings()
	if err != nil {
		return result, err
	}
	name := "None"
	if id == "none" {
		if command != "" {
			return result, errors.New("only the custom title tool takes a command")
		}
	} else {
		tool, err := chosenTitleTool(choice, toolPrograms(before))
		if err != nil {
			return result, err
		}
		name = tool.Name
		if result.Title, err = runTitleCommand(ctx, tool.Command, titleSample); err != nil {
			return result, s.notConfigured(tool, err)
		}
		if err = ctx.Err(); err != nil {
			return result, err
		}
	}
	// The save names the CLI path that the test ran, so a path change during the test
	// stops it.
	choice.Path = before.BuiltinPath(history.TitleType(id))
	result.Settings, err = s.store.SetTitleTool(choice, before.Choice())
	if errors.Is(err, history.ErrTitleChanged) {
		latest, readErr := s.store.Settings()
		if readErr == nil && latest.Choice() == before.Choice() {
			return result, fmt.Errorf("%s did not save, because the CLI path of its tool changed during the test; test it again", name)
		}
		current := "another tool"
		if readErr == nil {
			current = titleToolName(latest.TitleTool)
		}
		return result, fmt.Errorf("%s did not save, because another change selected %s during the test", name, current)
	}
	return result, err
}

// notConfigured returns the error of a failed title test. It names the title tool that
// is saved now, because another change can save during the test.
func (s *Server) notConfigured(tool protocol.TitleTool, err error) error {
	current, readErr := s.store.Settings()
	switch {
	case readErr != nil:
		return fmt.Errorf("%s is not configured. The test failed: %w", tool.Name, err)
	case current.TitleTool == tool.ID && tool.ID != "custom" && titleCommand(tool, current.TitleModel, current.TitleEffort) != tool.Command:
		return fmt.Errorf("%s is still the title tool, with its saved model. The test of the new model failed: %w", tool.Name, err)
	case current.TitleTool == tool.ID && (tool.ID != "custom" || current.TitleCommand == tool.Command):
		return fmt.Errorf("%s is still the title tool, but its test failed: %w", tool.Name, err)
	case tool.ID == "custom" && current.TitleTool == "custom":
		return fmt.Errorf("Custom is not configured with the new command. The title tool is still Custom, with its saved command. The test failed: %w", err)
	default:
		return fmt.Errorf("%s is not configured. The title tool is still %s. The test failed: %w", tool.Name, titleToolName(current.TitleTool), err)
	}
}

// titleMarker starts the answer line. Agent CLIs can print status lines, the request,
// and errors on standard output, also with exit status 0. The marker separates the
// answer from that output. The instruction describes the marker but does not contain
// it, so that a CLI that prints the request back does not print a marker.
const titleMarker = "bbflow-title:"

// Keep plain text at the start of the request. Some CLIs treat a prompt that starts
// with "!" or "/" as a command.
const titleInstruction = `Write a short title for a work session. The session starts with the user message below.
Use at most 8 words. Use the language of the message. Do not use quotes, Markdown, or a period at the end.
Reply with one line only. Start the line with the word bbflow-title and a colon, then write the title.

<message>
%s
</message>
`

// titleRequest returns the standard input for the title command. It removes terminal
// escape sequences, as parseTitle does, cuts the message at a rune boundary, and masks
// local paths. It breaks each marker in the message, so that the message cannot supply
// the answer line.
func titleRequest(message string) string {
	message = terminalEscapes.ReplaceAllString(message, "")
	message = pathMask.Replace(strings.TrimSpace(message))
	if len(message) > titleInput {
		cut := titleInput
		for cut > 0 && !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = message[:cut] + "…"
	}
	for i := markerIndex(message); i >= 0; i = markerIndex(message) {
		message = message[:i+len(titleMarker)-1] + " :" + message[i+len(titleMarker):]
	}
	return fmt.Sprintf(titleInstruction, message)
}

// markerIndex returns the byte index of the first title marker in text, in any letter
// case, or -1.
func markerIndex(text string) int {
	for i := 0; i+len(titleMarker) <= len(text); i++ {
		if strings.EqualFold(text[i:i+len(titleMarker)], titleMarker) {
			return i
		}
	}
	return -1
}

// terminalEscapes matches the escape sequences for colors, cursor control, and links. A
// CLI can print them also when its output is not a terminal. For example, fm prints
// its license error in color.
var terminalEscapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[ -/]*[0-~])`)

// parseTitle reads the title from the command output. It uses the last line that
// starts with the marker, after Markdown marks and spaces. Other output is rejected,
// because it can be an error message or a status line.
func parseTitle(output string) (string, error) {
	output = terminalEscapes.ReplaceAllString(output, "")
	lines := 0
	for _, line := range slices.Backward(strings.Split(output, "\n")) {
		line = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, line)
		if line = strings.Join(strings.Fields(line), " "); line == "" {
			continue
		}
		lines++
		answer := strings.TrimLeft(line, "#>*-•`_ ")
		if len(answer) < len(titleMarker) || !strings.EqualFold(answer[:len(titleMarker)], titleMarker) {
			continue
		}
		if answer = cleanTitle(answer[len(titleMarker):]); answer == "" {
			return "", errors.New("the command printed an empty title")
		}
		return answer, nil
	}
	if lines == 0 {
		return "", errors.New("the command printed no title")
	}
	first := ""
	for _, line := range strings.Split(output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			first = cleanTitle(line)
			break
		}
	}
	count := "lines"
	if lines == 1 {
		count = "line"
	}
	return "", fmt.Errorf("the command printed %d %s, but no line starts with %q. First line: %s", lines, count, titleMarker, first)
}

// cleanTitle removes common labels, quotes, and Markdown marks from one line. It changes
// masked path characters back. It keeps at most titleRunes characters.
func cleanTitle(line string) string {
	line = pathUnmask.Replace(line)
	for {
		before := line
		line = strings.TrimLeft(line, "#>*-• ")
		if len(line) >= 6 && strings.EqualFold(line[:6], "title:") {
			line = line[6:]
		}
		line = strings.TrimSpace(line)
		line = strings.Trim(line, "\"'`*_“”‘’「」")
		line = strings.TrimRight(line, ".。 ")
		if line == before {
			break
		}
	}
	if runes := []rune(line); len(runes) > titleRunes {
		line = strings.TrimSpace(string(runes[:titleRunes]))
	}
	return line
}

// limitedBuffer keeps the first limit bytes and discards the rest.
type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// runTitleCommand runs the title command once through runCLI. The request goes to
// standard input. The server never puts message text in the command line.
func runTitleCommand(ctx context.Context, command, message string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", errors.New("the title command is empty")
	}
	if strings.TrimSpace(message) == "" {
		return "", errors.New("message is empty")
	}
	output, err := runCLI(ctx, command, titleRequest(message), titleTimeout, titleOutput)
	if err != nil {
		return "", err
	}
	return parseTitle(output)
}

// runCLI runs a command once through the server shell and returns its standard output.
// The command is not an interactive shell, and it is not a session terminal. It runs in
// an empty temporary folder, so that agent CLIs do not read project files. Standard
// output keeps the first limit bytes.
func runCLI(ctx context.Context, command, input string, timeout time.Duration, limit int) (string, error) {
	shell, env, err := serverShell()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "bbflow-cli-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-c", command)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin = strings.NewReader(input)
	stdout := &limitedBuffer{limit: limit}
	stderr := &limitedBuffer{limit: 4 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// Stop the whole process group. An agent CLI can start child processes.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("the command did not finish in %s", timeout)
	}
	if err != nil {
		return "", commandError(err, stderr)
	}
	return stdout.String(), nil
}

// commandError explains the failure of a CLI command with its standard error.
func commandError(err error, stderr *limitedBuffer) error {
	detail := strings.TrimSpace(terminalEscapes.ReplaceAllString(stderr.String(), ""))
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 127 {
		return fmt.Errorf("the CLI is not installed or not on the PATH of the server: %s", detail)
	}
	if detail == "" {
		return fmt.Errorf("the command ended with %w", err)
	}
	return fmt.Errorf("the command ended with %w: %s", err, detail)
}

// receiptPrefix starts the input ID of a send from the message editor. The rest is the
// pending draft revision of the send.
const receiptPrefix = "draft-"

// titleAfterReceipt runs on the PTY goroutine after the PTY accepts an input with an
// ID. For a send from the message editor, the ID names its pending draft revision, and
// data holds the accepted bytes. The first such send with text claims the title of the
// session, in the order that the PTY accepts input. Only the command runs later in a job.
func (s *Server) titleAfterReceipt(sid history.SessionID, inputID string, data []byte) {
	revision, err := strconv.ParseInt(strings.TrimPrefix(inputID, receiptPrefix), 10, 64)
	if !strings.HasPrefix(inputID, receiptPrefix) || err != nil || revision <= 0 {
		return
	}
	text, command, ok := s.claimTitle(sid, revision, data)
	if !ok {
		return
	}
	s.jobs.Add(1)
	guard.Go(fmt.Sprintf("session %s: title", sid), func() {
		defer s.jobs.Done()
		s.generateTitle(sid, command, text)
	})
}

// editorBytes returns the two inputs that the message editor can write for a send:
// with bracketed paste, and without it. It follows composeInput in web/src/composer.ts.
// Attachment paths follow the text in single quotes, one on each line. Line breaks
// become carriage returns, and a carriage return ends the input.
func editorBytes(text string, paths []string) (bracketed, plain string) {
	paste := strings.ReplaceAll(editorMessage(text, paths), "\n", "\r")
	return "\x1b[200~" + paste + "\x1b[201~\r", paste + "\r"
}

// editorMessage returns the message that the message editor sends: the text, then each
// attachment path in single quotes on its own line. Each line break is a line feed.
func editorMessage(text string, paths []string) string {
	quoted := make([]string, len(paths))
	for i, path := range paths {
		quoted[i] = "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	}
	message := text
	if text != "" && len(quoted) > 0 {
		message += "\n\n"
	}
	message += strings.Join(quoted, "\n")
	return strings.ReplaceAll(strings.ReplaceAll(message, "\r\n", "\n"), "\r", "\n")
}

// claimTitle checks a receipt and records the first verified send with text. The input
// ID comes from the browser, so the accepted bytes must be exactly the input that the
// editor writes for the named revision. The title event records the send also when it
// starts no request. Thus a later send never becomes the first message, also after the
// user selects a title tool or removes a user title. ok reports a request to start.
func (s *Server) claimTitle(sid history.SessionID, revision int64, data []byte) (text, command string, ok bool) {
	send, pending, err := s.store.PendingSend(sid, revision)
	if err != nil || !pending || strings.TrimSpace(send.Text) == "" {
		return "", "", false
	}
	paths := make([]string, 0, len(send.Attachments))
	for _, id := range send.Attachments {
		attachment, err := s.attachment(sid, id, false)
		if err != nil {
			return "", "", false
		}
		paths = append(paths, attachment.Path)
	}
	if bracketed, plain := editorBytes(send.Text, paths); string(data) != bracketed && string(data) != plain {
		return "", "", false
	}
	return s.claimFirstSend(sid, revision, send.Text)
}

// titleAfterStart claims the title of a session for the first message that its startup
// command passed to the agent. The server made this send from the pending draft
// revision, so there are no input bytes to check. It runs on the PTY goroutine.
func (s *Server) titleAfterStart(sid history.SessionID, revision int64, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	text, command, ok := s.claimFirstSend(sid, revision, text)
	if !ok {
		return
	}
	s.jobs.Add(1)
	guard.Go(fmt.Sprintf("session %s: title", sid), func() {
		defer s.jobs.Done()
		s.generateTitle(sid, command, text)
	})
}

// claimFirstSend records the title event for a verified send with text. See claimTitle.
func (s *Server) claimFirstSend(sid history.SessionID, revision int64, sent string) (text, command string, ok bool) {
	settings, err := s.store.Settings()
	if err != nil {
		return "", "", false
	}
	session, err := s.store.Session(sid)
	// A session from before the upgrade has no derived title. The archive cannot show
	// that this send is its first, so it gets no automatic title.
	if err != nil || session.AutoTitle == "" {
		return "", "", false
	}
	tool, err := findTitleToolWith(settings.Choice(), toolPrograms(settings))
	requested := err == nil && session.Title == ""
	if claimed, err := s.store.ClaimTitle(sid, revision, settings.TitleTool, requested); err != nil || !claimed || !requested {
		return "", "", false
	}
	return sent, tool.Command, true
}

// generateTitle replaces the derived title of a session with a summary of its first
// send. The title event already claims the request, so it runs at most once for each
// session, also after a restart or a lost receipt in the browser. A failure keeps the
// current title and does not run again.
func (s *Server) generateTitle(sid history.SessionID, command, text string) {
	title, err := runTitleCommand(s.ctx, command, text)
	if err == nil {
		err = s.store.SetAutoTitle(sid, title)
	}
	if err != nil {
		if s.ctx.Err() == nil {
			log.Printf("session %s: title command: %v", sid, err)
		}
		return
	}
	s.titles.Add(1)
}
