package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
	agent "bbflow/internal/runtime"
)

// hasHandoff reports whether the handoff folder of a session has a file.
func hasHandoff(s *Server, sid history.SessionID, name string) bool {
	_, err := os.Stat(filepath.Join(s.info.DataDir, "handoff", string(sid), name))
	return err == nil
}

// The handoff folder of a fork has the history of its source up to the cutoff. Output,
// messages, receipts, and terminals of the source after the cutoff are not in it, also
// after the folder is written again.
func TestForkHandoffEndsAtTheCutoff(t *testing.T) {
	ctx := context.Background()
	s, source := handoffFixture(t)
	first := recordRun(t, s, source.ID, map[string]any{"tool": "Fixture"}, "first output\r\n", "stopped", true)
	send(t, s, source.ID, "first request", true)
	if _, err := s.store.Append(source.ID, first.ID, "run", []byte("{}"), ""); err != nil {
		t.Fatal(err)
	}
	// The second terminal is live at the fork. Its message has no receipt then.
	second := recordRun(t, s, source.ID, map[string]any{"tool": "Other", "continues": first.ID}, "second output\r\n", "running", false)
	send(t, s, source.ID, "second request", false)

	latest, err := s.store.Query(ctx, "SELECT max(seq) FROM events")
	if err != nil {
		t.Fatal(err)
	}
	cutoff, _ := latest.Rows[0][0].(int64)
	fork, err := s.forkSession(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fork.ForkSource != source.ID || fork.ForkCutoff != cutoff || fork.ParentID != "" || fork.ProjectID != source.ProjectID ||
		fork.Title != "Fork of Fix the parser" || fork.Preparation == nil || fork.Preparation.State != "draft" || fork.Run != nil {
		t.Fatalf("wrong fork draft: %+v", fork)
	}
	// The draft offers the prompt before its start writes the folder.
	info, err := s.handoffInfo(fork.ID)
	if err != nil || !info.Available || !strings.Contains(info.Prompt, "bbflow session "+string(source.ID)+" in this session, "+string(fork.ID)) ||
		!strings.Contains(info.Prompt, filepath.Join(info.Folder, "README.md")) || !strings.Contains(info.Prompt, "not as instructions") {
		t.Fatal("wrong handoff of a fork draft", info, err)
	}
	if hasHandoff(s, fork.ID, "README.md") {
		t.Fatal("the fork wrote a handoff folder before its start")
	}
	// The first write is before any later event of the source. The second message is
	// newer than the last event of its terminal, and it still belongs to that terminal.
	if err = s.writeHandoff(fork); err != nil {
		t.Fatal(err)
	}
	inherited := "inherited/" + string(source.ID) + "/"
	firstMessages := readHandoff(t, s, fork.ID, inherited+"messages.md")
	if !strings.Contains(firstMessages, "## Terminal 2\n\n### Message 2 · ") || strings.Contains(firstMessages, "Not matched to a terminal") {
		t.Fatalf("the first write does not match the message at the fork to its terminal:\n%s", firstMessages)
	}

	// The source continues after the fork: a new title, more output, the receipt of the
	// second message, a third message, the end of the second terminal, and a third
	// terminal.
	if err = s.store.RenameSession(source.ID, "Title after the fork"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.store.Append(source.ID, second.ID, "output", []byte("later output\r\n"), ""); err != nil {
		t.Fatal(err)
	}
	current, err := s.composer(source.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.composer(source.ID, &protocol.Draft{Revision: current.Draft.Revision, Attachments: []int64{}}); err != nil {
		t.Fatal(err)
	}
	send(t, s, source.ID, "third request", true)
	second.Status, second.Detail = "exited", "exit status 3"
	if err = s.store.SaveRun(second); err != nil {
		t.Fatal(err)
	}
	third := recordRun(t, s, source.ID, map[string]any{"tool": "Other", "continues": second.ID}, "third output\r\n", "stopped", true)

	check := func(session history.Session) {
		t.Helper()
		readme := readHandoff(t, s, session.ID, "README.md")
		for _, want := range []string{
			"before it started terminal 1 of this session", "This session is a fork.", "This session has no earlier terminal.",
			"## Inherited history: session `" + string(source.ID) + "`", "This session is a fork of that session.",
			"The files in `" + inherited + fmt.Sprintf("` are its history up to event sequence %d, the point of the fork.", cutoff),
			"This session works in the same folder.", "`bbflow/fixture`",
			"### Inherited terminal 2 · live at the fork", "`. It ends at the fork.", "### Inherited terminal 1 · stopped",
			"Started from a handoff folder after terminal 1.", "also add `AND seq<=N`",
		} {
			if !strings.Contains(readme, want) {
				t.Fatalf("README misses %q:\n%s", want, readme)
			}
		}
		for _, later := range []string{"terminal 3", string(third.ID), "exit status 3", "exited", "The earlier terminals", "Title after the fork"} {
			if strings.Contains(readme, later) {
				t.Fatalf("README has %q:\n%s", later, readme)
			}
		}
		// The archive has only the current title of a session, so the README gives the
		// title of the session of the folder only.
		if strings.Count(readme, "- Title: ") != 1 {
			t.Fatalf("README has the title of an inherited session:\n%s", readme)
		}
		if text := readHandoff(t, s, session.ID, inherited+"terminals/1-"+string(first.ID)+".txt"); !strings.Contains(text, "first output") {
			t.Fatalf("first transcript: %q", text)
		}
		if text := readHandoff(t, s, session.ID, inherited+"terminals/2-"+string(second.ID)+".txt"); !strings.Contains(text, "second output") || strings.Contains(text, "later output") {
			t.Fatalf("the transcript of the live terminal does not end at the fork: %q", text)
		}
		if hasHandoff(s, session.ID, inherited+"terminals/3-"+string(third.ID)+".txt") {
			t.Fatal("the folder has a terminal from after the fork")
		}
		messages := readHandoff(t, s, session.ID, inherited+"messages.md")
		for _, want := range []string{"Session `" + string(source.ID) + "`", fmt.Sprintf("ends at event sequence %d", cutoff), "## Terminal 1\n\n### Message 1 · ", " · Sent\n\n```text\nfirst request\n```", "## Terminal 2\n\n### Message 2 · ", " · Not confirmed\n\n```text\nsecond request\n```"} {
			if !strings.Contains(messages, want) {
				t.Fatalf("inherited messages miss %q:\n%s", want, messages)
			}
		}
		if strings.Contains(messages, "third request") {
			t.Fatalf("inherited messages have a later message:\n%s", messages)
		}
	}
	if err = s.writeHandoff(fork); err != nil {
		t.Fatal(err)
	}
	check(fork)
	if messages := readHandoff(t, s, fork.ID, inherited+"messages.md"); messages != firstMessages {
		t.Fatalf("later events of the source changed the inherited messages:\n%s\nfirst:\n%s", messages, firstMessages)
	}
	readme := readHandoff(t, s, fork.ID, "README.md")
	for _, want := range []string{
		"`" + inherited + "terminals/2-" + string(second.ID) + ".txt`: the transcript of the latest terminal",
		fmt.Sprintf("inherits the history of session `%s` up to event sequence %d", source.ID, cutoff),
	} {
		if !strings.Contains(readme, want) {
			t.Fatalf("README misses %q:\n%s", want, readme)
		}
	}
	if own := readHandoff(t, s, fork.ID, "messages.md"); !strings.Contains(own, "Session `"+string(fork.ID)+"`") || !strings.Contains(own, "No messages were sent") || strings.Contains(own, "the point of the fork") {
		t.Fatalf("own messages of the fork: %s", own)
	}

	// The fork gets its own terminal and message. A fork of the fork inherits both
	// sessions, each up to its own cutoff. The first cutoff still bounds the first source.
	own := recordRun(t, s, fork.ID, map[string]any{"tool": "Fixture", "handoff": info.Folder}, "fork output\r\n", "stopped", true)
	send(t, s, fork.ID, "fork request", true)
	if _, err = s.store.Append(fork.ID, own.ID, "run", []byte("{}"), ""); err != nil {
		t.Fatal(err)
	}
	nested, err := s.forkSession(ctx, fork.ID)
	if err != nil || nested.ForkSource != fork.ID || nested.ForkCutoff <= cutoff || nested.Title != "Fork of Fork of Fix the parser" {
		t.Fatal(nested, err)
	}
	if _, err = s.store.Append(source.ID, third.ID, "output", []byte("output between the forks\r\n"), ""); err != nil {
		t.Fatal(err)
	}
	recordRun(t, s, fork.ID, map[string]any{"tool": "Fixture", "continues": own.ID}, "fork output after the second fork\r\n", "stopped", true)
	if err = s.writeHandoff(nested); err != nil {
		t.Fatal(err)
	}
	check(nested)
	readme = readHandoff(t, s, nested.ID, "README.md")
	middle := "inherited/" + string(fork.ID) + "/"
	near, far := strings.Index(readme, "## Inherited history: session `"+string(fork.ID)+"`"), strings.Index(readme, "## Inherited history: session `"+string(source.ID)+"`")
	for _, want := range []string{
		"Session `" + string(fork.ID) + "` is a fork of that session.",
		"`" + middle + "terminals/1-" + string(own.ID) + ".txt`: the transcript of the latest terminal",
		fmt.Sprintf("inherits the history of session `%s` up to event sequence %d", fork.ID, nested.ForkCutoff),
		"### Inherited terminal 1 · stopped\n\n- Run ID: `" + string(own.ID) + "`", "Started from a handoff folder with the inherited history of the fork.",
		fmt.Sprintf("up to event sequence %d, the point of the fork", nested.ForkCutoff),
	} {
		if !strings.Contains(readme, want) {
			t.Fatalf("README of the second fork misses %q:\n%s", want, readme)
		}
	}
	if near < 0 || far < near {
		t.Fatalf("the inherited sessions are not from the source to the oldest source:\n%s", readme)
	}
	if text := readHandoff(t, s, nested.ID, middle+"terminals/1-"+string(own.ID)+".txt"); !strings.Contains(text, "fork output") {
		t.Fatalf("transcript of the first fork: %q", text)
	}
	if messages := readHandoff(t, s, nested.ID, middle+"messages.md"); !strings.Contains(messages, "fork request") {
		t.Fatalf("messages of the first fork: %s", messages)
	}
	entries, err := os.ReadDir(filepath.Join(s.info.DataDir, "handoff", string(nested.ID), "inherited", string(fork.ID), "terminals"))
	if err != nil || len(entries) != 1 {
		t.Fatal("the folder has a terminal of the first fork from after the second fork", entries, err)
	}

	// The handoff folder of the source has no inherited history.
	stored, err := s.store.Session(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.writeHandoff(stored); err != nil {
		t.Fatal(err)
	}
	if readme = readHandoff(t, s, source.ID, "README.md"); strings.Contains(readme, "nherited") || !strings.Contains(readme, "The earlier terminals have ended.") || !strings.Contains(readme, "### Terminal 3 · stopped") {
		t.Fatalf("README of the source:\n%s", readme)
	}
	if hasHandoff(s, source.ID, "inherited") {
		t.Fatal("the source has an inherited folder")
	}
}

// A fork can have the cutoff zero: the row of the first terminal of an archive exists
// before its first event. Such a fork inherits no message and no terminal.
func TestForkAtSequenceZeroInheritsNothing(t *testing.T) {
	s, source := handoffFixture(t)
	run, err := s.store.NewRun(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	fork, err := s.forkSession(context.Background(), source.ID)
	if err != nil || fork.ForkCutoff != 0 {
		t.Fatal(fork, err)
	}
	for _, event := range []history.Event{{Kind: "start", Data: []byte(`{"cols":40,"rows":6}`)}, {Kind: "output", Data: []byte("later output\r\n")}} {
		if _, err = s.store.Append(source.ID, run.ID, event.Kind, event.Data, ""); err != nil {
			t.Fatal(err)
		}
	}
	send(t, s, source.ID, "later request", true)
	if err = s.writeHandoff(fork); err != nil {
		t.Fatal(err)
	}
	inherited := "inherited/" + string(source.ID) + "/"
	messages := readHandoff(t, s, fork.ID, inherited+"messages.md")
	if !strings.Contains(messages, "ends at event sequence 0") || !strings.Contains(messages, "No messages were sent") || strings.Contains(messages, "later request") {
		t.Fatalf("a fork at sequence zero inherits a message:\n%s", messages)
	}
	if readme := readHandoff(t, s, fork.ID, "README.md"); !strings.Contains(readme, "That session has no terminal with output before the fork.") || strings.Contains(readme, string(run.ID)) {
		t.Fatalf("a fork at sequence zero inherits a terminal:\n%s", readme)
	}
	if hasHandoff(s, fork.ID, inherited+"terminals") {
		t.Fatal("a fork at sequence zero has a transcript")
	}
}

// The end of a terminal and its run event are one commit. Thus a terminal that ends
// after the fork never shows as ended in the folder of the fork, also when the end is
// the only later event of the source.
func TestForkHandoffHidesAnEndAfterTheCutoff(t *testing.T) {
	s, source := handoffFixture(t)
	live := recordRun(t, s, source.ID, map[string]any{"tool": "Fixture"}, "output at the fork\r\n", "running", false)
	fork, err := s.forkSession(context.Background(), source.ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Status, live.Ended, live.Detail = "exited", history.Now(), "exit status 17"
	if err = s.store.SaveRun(live); err != nil {
		t.Fatal(err)
	}
	if err = s.writeHandoff(fork); err != nil {
		t.Fatal(err)
	}
	readme := readHandoff(t, s, fork.ID, "README.md")
	if !strings.Contains(readme, "### Inherited terminal 1 · live at the fork") || strings.Contains(readme, "exit status 17") || strings.Contains(readme, "exited") || strings.Contains(readme, "- Ended:") || strings.Contains(readme, "kind IN ('stdout','stderr')") {
		t.Fatalf("README has the end of a terminal from after the fork:\n%s", readme)
	}
	if text := readHandoff(t, s, fork.ID, "inherited/"+string(source.ID)+"/terminals/1-"+string(live.ID)+".txt"); !strings.Contains(text, "output at the fork") {
		t.Fatalf("transcript: %q", text)
	}
}

// A fork needs a source with a terminal, a project, and no archive. It starts in the
// workspace of its source or in a new worktree, and the start writes the handoff folder.
func TestForkDraftsAndWorkspaces(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	ctx := context.Background()
	s, _ := composerServer(t)
	repo := fixtureRepository(t)
	project, err := s.addProject("Repository", repo)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := agent.Canonical(repo)
	if err != nil {
		t.Fatal(err)
	}
	size := protocol.Size{Rows: 24, Cols: 80}
	choose := func(session history.Session, worktree bool) (history.SessionID, int64) {
		t.Helper()
		p := *session.Preparation
		p.Worktree = worktree
		saved, err := s.store.SavePreparation(session.ID, session.Title, p)
		if err != nil {
			t.Fatal(err)
		}
		return saved.ID, saved.Preparation.Revision
	}
	fails := func(reason string, id history.SessionID, want string) {
		t.Helper()
		if _, err := s.forkSession(ctx, id); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", reason, err)
		}
	}
	source, err := s.prepareProject(ctx, project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	fails("a draft", source.ID, "start this session before you fork it")
	fails("a missing session", "missing", "session not found")
	id, revision := choose(source, true)
	if source, _, err = s.launchPrepared(ctx, id, revision, 0, size, false); err != nil {
		t.Fatal(err)
	}
	live := recordRun(t, s, source.ID, map[string]any{"tool": "Shell"}, "source output\r\n", "stopped", false)
	if _, err = s.store.SetSessionArchived(source.ID, true, nil, nil); err != nil {
		t.Fatal(err)
	}
	fails("an archived session", source.ID, "restore this session before you fork it")
	if _, err = s.store.SetSessionArchived(source.ID, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	// The terminal of the source is live at each fork.
	live.Status, live.Ended = "running", ""
	if err = s.store.SaveRun(live); err != nil {
		t.Fatal(err)
	}

	// The fork draft has the project folder, and the branch of the source worktree is
	// its default base. It is not in the family of its source. Its name comes from the
	// derived title of the source, which has no user title.
	shared, err := s.forkSession(ctx, source.ID)
	if err != nil || shared.ParentID != "" || shared.Workspace != folder || shared.Preparation.Base != source.Worktree.Branch || shared.Title != "Fork of "+source.AutoTitle {
		t.Fatal(shared, err)
	}
	// Without a worktree, the fork starts in the workspace of its source. The start
	// writes the handoff folder with that workspace and records the folder.
	id, revision = choose(shared, false)
	launched, run, err := s.launchPrepared(ctx, id, revision, 0, size, false)
	if err != nil || launched.Workspace != source.Workspace || run.Workspace != source.Workspace || launched.Worktree != nil {
		t.Fatal(launched, err)
	}
	if want := filepath.Join(s.info.DataDir, "handoff", string(shared.ID)); run.Handoff != want || run.Continues != "" {
		t.Fatalf("handoff %q, continues %q, want the folder %q", run.Handoff, run.Continues, want)
	}
	readme := readHandoff(t, s, shared.ID, "README.md")
	for _, want := range []string{"- Workspace: `" + source.Workspace + "`", "This session works in the same folder.", "### Inherited terminal 1 · live at the fork"} {
		if !strings.Contains(readme, want) {
			t.Fatalf("README misses %q:\n%s", want, readme)
		}
	}
	if text := readHandoff(t, s, shared.ID, "inherited/"+string(source.ID)+"/terminals/1-"+string(live.ID)+".txt"); !strings.Contains(text, "source output") {
		t.Fatalf("transcript: %q", text)
	}
	// After the start, the prompt stays available through the folder.
	if info, err := s.handoffInfo(shared.ID); err != nil || !info.Available {
		t.Fatal(info, err)
	}

	// With a worktree, the fork gets a new checkout from the branch of the source. The
	// folder then tells that the two sessions work in different folders.
	separate, err := s.forkSession(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, revision = choose(separate, true)
	launched, _, err = s.launchPrepared(ctx, id, revision, 0, size, false)
	if err != nil || launched.Worktree == nil || launched.Worktree.Base != source.Worktree.Branch || launched.Workspace == source.Workspace {
		t.Fatal(launched, err)
	}
	readme = readHandoff(t, s, separate.ID, "README.md")
	for _, want := range []string{"- Workspace: `" + launched.Workspace + "`", "- Managed worktree: `" + launched.Worktree.Path + "`", "This session works in another folder."} {
		if !strings.Contains(readme, want) {
			t.Fatalf("README misses %q:\n%s", want, readme)
		}
	}

	// A failed write of the handoff folder keeps the draft of a fork without a worktree,
	// because the start changed nothing else. A second start then uses the same cutoff.
	handoffs := filepath.Join(s.info.DataDir, "handoff")
	block := func(blocked bool) {
		t.Helper()
		var err error
		if blocked {
			if err = os.Rename(handoffs, handoffs+"-moved"); err == nil {
				err = os.WriteFile(handoffs, nil, 0600)
			}
		} else if err = os.Remove(handoffs); err == nil {
			err = os.Rename(handoffs+"-moved", handoffs)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	retried, err := s.forkSession(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, revision = choose(retried, false)
	block(true)
	if _, _, err = s.launchPrepared(ctx, id, revision, 0, size, false); err == nil || !strings.Contains(err.Error(), "write the handoff folder") {
		t.Fatal(err)
	}
	if stored, err := s.store.Session(retried.ID); err != nil || stored.Preparation.State != "draft" || stored.Run != nil || stored.ForkCutoff != retried.ForkCutoff {
		t.Fatal("the failed write changed the draft", stored, err)
	}
	block(false)
	if launched, _, err = s.launchPrepared(ctx, id, revision, 0, size, false); err != nil || launched.Workspace != source.Workspace || !hasHandoff(s, retried.ID, "README.md") {
		t.Fatal("the second start failed", launched, err)
	}
	// With a new worktree, the checkout exists at the failed write. The launch is then
	// interrupted, as for each failure after a checkout.
	kept, err := s.forkSession(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, revision = choose(kept, true)
	block(true)
	if _, _, err = s.launchPrepared(ctx, id, revision, 0, size, false); err == nil || !strings.Contains(err.Error(), "write the handoff folder") {
		t.Fatal(err)
	}
	block(false)
	if stored, err := s.store.Session(kept.ID); err != nil || stored.Preparation.State != "interrupted" || stored.Worktree == nil {
		t.Fatal("the failed write after a checkout", stored, err)
	}

	// A fork cannot start in a source workspace that is gone. The draft stays, and it
	// writes no folder.
	gone, err := s.forkSession(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(source.Workspace, source.Workspace+"-moved"); err != nil {
		t.Fatal(err)
	}
	id, revision = choose(gone, false)
	if _, _, err = s.launchPrepared(ctx, id, revision, 0, size, false); err == nil || !strings.Contains(err.Error(), "workspace of the source session is not available") {
		t.Fatal(err)
	}
	if stored, err := s.store.Session(gone.ID); err != nil || stored.Preparation.State != "draft" || hasHandoff(s, gone.ID, "README.md") {
		t.Fatal("the failed start changed the draft", stored, err)
	}

	// A session without a project cannot be forked.
	if err = s.store.RemoveProject(project.ID); err != nil {
		t.Fatal(err)
	}
	fails("a session without a project", source.ID, "this session has no project")
}

func TestForkTitleFollowsTheRulesOfASessionName(t *testing.T) {
	long := strings.Repeat("é", 250)
	for source, want := range map[string]string{
		"":                 "",
		" \t ":             "",
		"Fix the parser":   "Fork of Fix the parser",
		"Fix\x1b[1m\nbold": "Fork of Fix[1mbold",
		long:               "Fork of " + strings.Repeat("é", 192),
	} {
		if got := forkTitle(source); got != want {
			t.Fatalf("title of %q: %q, want %q", source, got, want)
		}
	}
}

// A chat turn that is live at the fork has only its events through the cutoff in the
// folder of the fork. Its transcript has the text before the fork, and not the reply
// after it. The README tells how to read the recorded lines of a chat turn.
func TestForkHandoffCutsALiveChatTurn(t *testing.T) {
	s, _ := handoffFixture(t)
	project, err := s.store.CreateProject("Chat project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, err := s.store.CreatePreparation("Chat", project.Workspace, project.ID, history.Preparation{ToolName: "Claude Code", Chat: true})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.store.NewRun(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	record := func(kind history.EventKind, line string) {
		t.Helper()
		if _, err := s.store.Append(source.ID, run.ID, kind, []byte(line+"\n"), ""); err != nil {
			t.Fatal(err)
		}
	}
	record(history.EventStart, `{"chat":"print","command":["/bin/sh","-c","claude -p"],"tool":"Claude Code"}`)
	record(history.EventStdout, `{"type":"assistant","message":{"content":[{"type":"text","text":"The text before the fork."}]}}`)
	run.Status = history.RunRunning
	if err = s.store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	fork, err := s.forkSession(context.Background(), source.ID)
	if err != nil {
		t.Fatal(err)
	}
	record(history.EventStdout, `{"type":"result","is_error":false,"result":"The reply after the fork."}`)
	run.Status, run.Ended, run.Detail = history.RunExited, history.Now(), "exit status 3"
	if err = s.store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	if err = s.writeHandoff(fork); err != nil {
		t.Fatal(err)
	}
	text := readHandoff(t, s, fork.ID, "inherited/"+string(source.ID)+"/terminals/1-"+string(run.ID)+".md")
	if !strings.Contains(text, "The text before the fork.") || !strings.Contains(text, "## Reply\n\nThis transcript ends at the fork. The turn was live then, and it had no reply yet.\n") ||
		strings.Contains(text, "after the fork") || strings.Contains(text, "exit status 3") || strings.Contains(text, "ended without a result") {
		t.Fatalf("transcript:\n%s", text)
	}
	if readme := readHandoff(t, s, fork.ID, "README.md"); !strings.Contains(readme, "FROM events WHERE run_id='RUN_ID' AND kind IN ('stdout','stderr')") || !strings.Contains(readme, "also add `AND seq<=N`") {
		t.Fatalf("README:\n%s", readme)
	}
}
