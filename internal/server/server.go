// Package server owns agent processes and the open history archive.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"bbflow/internal/desktop"
	"bbflow/internal/guard"
	"bbflow/internal/history"
	"bbflow/internal/instance"
	"bbflow/internal/protocol"
	"bbflow/internal/webui"
	"github.com/gorilla/websocket"
)

type Server struct {
	store    *history.Store
	info     protocol.ServerInfo
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.Mutex
	launchMu sync.Mutex
	sessions map[history.SessionID]*runningSession
	sides    map[history.SessionID]*runningSession // Side terminals by session ID.
	watchMu  sync.Mutex
	watchers map[history.SessionID]map[*draftWatcher]struct{} // Draft watchers by session ID.
	// ctx ends at server stop. Background jobs use it, and Serve waits for them before
	// the caller closes the archive.
	ctx  context.Context
	jobs sync.WaitGroup
	// compaction wakes the compaction of the ended terminals.
	compaction chan struct{}
	// titles counts title changes. A status watch sends it, so that views read titles again.
	titles atomic.Int64
	// plugins counts external plugin additions, updates, and removals. A status watch
	// sends it so open browser tabs refresh descriptors and invalidate model caches.
	plugins atomic.Int64
	// version is the bbflow version of the running server.
	version string
	// releases is nil for a build that cannot update, such as a development build.
	releases Releases
	updates  updates
	// remote admits the requests for the remote host of Settings.
	remote remoteAccess
	// models keeps the model lists of the tool types.
	models modelLists
	// usage keeps the last usage check of each tool type.
	usage usageReports
	// open opens a file in the default browser of the user. Tests replace it. A nil
	// open rejects workspace-open.
	open func(ctx context.Context, path string) error
	// reveal shows a file in Finder. Tests replace it. A nil reveal rejects
	// workspace-reveal.
	reveal func(ctx context.Context, path string) error
}

// On cancellation, Serve stops new requests and waits for agent cleanup. The caller
// owns the archive and the exclusive server lock for its directory. Serve publishes
// server.json and returns the published identity. The caller removes that descriptor
// after its own cleanup, immediately before it releases the lock. Until then, clients
// can identify a server that is shutting down. version is the bbflow version of the
// server. A nil releases turns off the release check and the update operations.
func Serve(ctx context.Context, listener net.Listener, store *history.Store, version string, releases Releases) (protocol.ServerInfo, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	executable, _ := os.Executable()
	s := &Server{ctx: ctx, store: store, cancel: cancel, sessions: make(map[history.SessionID]*runningSession), sides: make(map[history.SessionID]*runningSession), info: protocol.ServerInfo{
		Protocol: protocol.Version, Instance: history.ID(), PID: os.Getpid(),
		DataDir: filepath.Dir(store.Path), Port: listener.Addr().(*net.TCPAddr).Port,
		Executable: executable,
	}, version: version, releases: releases, open: desktop.OpenInBrowser, reveal: desktop.Reveal, compaction: make(chan struct{}, 1)}
	s.updates.load(store)
	s.removeFirstMessages()
	// Remote access stays off when the settings cannot be read.
	if settings, err := store.Settings(); err == nil {
		s.remote.saved(settings, nil)
	}
	if err := s.checkTools(ctx); err != nil {
		return protocol.ServerInfo{}, err
	}
	if err := instance.Publish(s.info); err != nil {
		return protocol.ServerInfo{}, err
	}
	if releases != nil {
		s.jobs.Add(1)
		guard.Go("release check", func() {
			defer s.jobs.Done()
			s.checkReleases(ctx)
		})
	}
	s.jobs.Add(3)
	guard.Go("terminal recency", func() {
		defer s.jobs.Done()
		if err := s.store.FillRecency(ctx); err != nil && ctx.Err() == nil {
			log.Printf("cannot find the recency of some terminals: %v", err)
		}
	})
	guard.Go("row log replay", func() {
		defer s.jobs.Done()
		s.fillRowLogs(ctx)
	})
	s.compactLater()
	guard.Go("terminal compaction", func() {
		defer s.jobs.Done()
		s.compactTerminals(ctx)
	})
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	// The default origin check compares only the host of the Origin. A remote upgrade
	// needs the complete HTTPS origin of its Host, which remote access admitted.
	remoteUpgrader := upgrader
	remoteUpgrader.CheckOrigin = remoteOrigin
	// local tells if a request is for the loopback host of the server and came without a
	// reverse proxy. Each other request needs remote access.
	local := func(r *http.Request) bool {
		return !forwarded(r) && (r.Host == listener.Addr().String() || r.Host == fmt.Sprintf("localhost:%d", s.info.Port))
	}
	mux := http.NewServeMux()
	webui.Register(mux, func() (string, error) {
		settings, err := s.store.Settings()
		return settings.Appearance, err
	})
	mux.HandleFunc("GET /client-config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.info)
	})
	mux.HandleFunc("GET "+protocol.Path, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if ctx.Err() != nil {
			s.mu.Unlock()
			http.Error(w, "server is stopping", http.StatusServiceUnavailable)
			return
		}
		// HTTP shutdown does not wait for upgraded connections. Register before the upgrade.
		// Prevent new registrations after shutdown starts.
		s.wg.Add(1)
		s.mu.Unlock()
		defer s.wg.Done()
		upgrade := &upgrader
		if !local(r) {
			upgrade = &remoteUpgrader
		}
		conn, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		wire := protocol.Wrap(conn)
		defer wire.Close()
		if !local(r) {
			if !s.remote.add(wire, r) {
				return
			}
			defer s.remote.remove(wire)
		}
		s.handle(ctx, wire)
	})
	mux.HandleFunc("POST "+protocol.UploadPath, func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if ctx.Err() != nil {
			s.mu.Unlock()
			http.Error(w, "server is stopping", http.StatusServiceUnavailable)
			return
		}
		// The store stays open until each upload ends.
		s.wg.Add(1)
		s.mu.Unlock()
		defer s.wg.Done()
		s.receiveUpload(w, r, local(r))
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Apply the Host restriction to both assets and WebSockets. A request that is not
		// local needs remote access. The upgrader also rejects foreign browser origins.
		connect := fmt.Sprintf("ws://127.0.0.1:%d ws://localhost:%d", s.info.Port, s.info.Port)
		if !local(r) {
			if err := s.remote.check(r); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			// The admitted Host is the remote host of this page.
			connect = "wss://" + r.Host
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self' %s; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'", connect))
		mux.ServeHTTP(w, r)
	})
	httpServer := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	guard.Go("server stop", func() { <-ctx.Done(); httpServer.Close() })
	err := httpServer.Serve(listener)
	s.mu.Lock()
	cancel()
	s.mu.Unlock()
	httpServer.Close()
	s.wg.Wait()
	s.jobs.Wait()
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		return s.info, nil
	}
	return s.info, err
}

func (s *Server) handle(ctx context.Context, conn *protocol.Conn) {
	// Let attached clients receive the final screen and exit status during normal
	// shutdown. A stalled peer must release its handler within five seconds.
	finished := make(chan struct{})
	defer close(finished)
	stopClose := context.AfterFunc(ctx, func() {
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			conn.Close()
		}
	})
	defer stopClose()
	if err := conn.Send(protocol.Message{Type: "server", Server: &s.info}); err != nil {
		return
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	message, err := conn.Receive()
	if err != nil || message.Type != "request" || message.Request == nil {
		return
	}
	conn.SetReadDeadline(time.Time{})
	request := message.Request
	if request.Protocol != protocol.Version {
		s.reply(conn, nil, errors.New("unsupported client protocol; rebuild the client and restart the server"))
		return
	}
	if ctx.Err() != nil {
		s.reply(conn, nil, errors.New("server is stopping"))
		return
	}
	if request.Operation == "calls" {
		s.serveCalls(ctx, conn)
		return
	}
	if open := streams[request.Operation]; open != nil {
		open(s, ctx, conn, request)
		return
	}
	c, finish := oneCall(ctx, conn)
	defer finish()
	s.answer(ctx, c, request)
}

// A stream keeps its connection after its first reply. It sends more than one message,
// or it reads control messages from the client. Thus it needs a connection of its own.
type stream func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request)

var streams = map[string]stream{
	"session-start": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.startPrepared(ctx, conn, request)
	},
	"session-resume": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.resumeSession(conn, request.Session, request.Run, request.Size)
	},
	"session-continue": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.continueSession(ctx, conn, request)
	},
	"side-terminal-open": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.openSide(ctx, conn, request.Session, "", request.Size, true)
	},
	"side-terminal-resume": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.openSide(ctx, conn, request.Session, request.Shell, request.Size, false)
	},
	"status-watch": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.watchStatus(ctx, conn)
	},
	"composer-watch": func(s *Server, ctx context.Context, conn *protocol.Conn, request *protocol.Request) {
		s.watchComposer(ctx, conn, request.Session)
	},
}

// answer runs an operation with one reply. ctx ends at server stop. The reads that the
// client can cancel use the context of the call.
func (s *Server) answer(ctx context.Context, c call, request *protocol.Request) {
	switch request.Operation {
	case "settings-get":
		result, err := s.store.Settings()
		c.reply(result, err)
	case "settings-save":
		if request.Settings == nil {
			c.reply(nil, errors.New("missing settings"))
			return
		}
		err := s.checkPort(request.Settings.Port)
		var result history.Settings
		if err == nil {
			result, err = s.store.SaveSettings(*request.Settings)
		}
		closing := false
		if err == nil {
			s.updates.saved(result)
			// Apply remote access before the reply, so that a change is in effect when
			// the client learns of the save. A change closes the remote connections. The
			// remote connection of this save stays open for its reply, and closes after it.
			closing = s.remote.saved(result, c.conn)
		}
		c.reply(result, err)
		if closing {
			c.conn.Close()
		}
	case "workspace-inspect":
		c.reply(inspectRepository(ctx, request.Workspace), nil)
	case "project-draft":
		result, err := s.prepareProject(ctx, request.Project, request.Parent)
		c.reply(s.sessionDetail(result), err)
	case "session-fork":
		result, err := s.forkSession(ctx, request.Session)
		c.reply(s.sessionDetail(result), err)
	case "session-config":
		if request.Preparation == nil {
			result, err := s.store.Session(request.Session)
			c.reply(s.sessionDetail(result), err)
		} else {
			result, err := s.savePreparation(request)
			c.reply(s.sessionDetail(result), err)
		}
	case "chat-start":
		c.reply(s.startChatDraft(ctx, request))
	case "chat-send":
		c.reply(s.sendChat(request))
	case "worktree-remove":
		err := s.removeWorktree(ctx, request.Session)
		c.reply(map[string]bool{"removed": err == nil}, err)
	case "update-check":
		err := s.checkNow()
		c.reply(map[string]bool{"checking": err == nil}, err)
	case "update-start":
		err := s.startUpdate(request.Version, request.Revision)
		c.reply(map[string]bool{"updating": err == nil}, err)
	case "stop":
		if request.Instance != s.info.Instance {
			c.reply(nil, errors.New("server instance changed; retry stop"))
			return
		}
		c.reply(map[string]bool{"stopping": true}, nil)
		s.cancel()
	case "project-list":
		result, err := s.store.Projects()
		c.reply(result, err)
	case "project-add":
		result, err := s.addProject(request.Name, request.Workspace)
		c.reply(result, err)
	case "project-rename":
		err := s.store.RenameProject(request.Project, request.Name)
		c.reply(map[string]bool{"renamed": err == nil}, err)
	case "project-remove":
		err := s.store.RemoveProject(request.Project)
		c.reply(map[string]bool{"removed": err == nil}, err)
	case "session-rename":
		err := s.store.RenameSession(request.Session, request.Name)
		if err == nil {
			s.titles.Add(1)
		}
		c.reply(map[string]bool{"renamed": err == nil}, err)
	case "plugin-list":
		result, err := s.listPlugins()
		c.reply(result, err)
	case "tool-preview":
		result, err := s.previewTool(request)
		c.reply(result, err)
	case "plugin-check":
		result, err := s.checkPlugin(request)
		c.reply(result, err)
	case "plugin-add":
		result, err := s.addPlugin(request)
		c.reply(result, err)
	case "plugin-remove":
		result, err := s.removePlugin(request.PluginID)
		c.reply(result, err)
	case "tool-check":
		c.read(func(ctx context.Context) (any, error) {
			installed, err := InstalledTools(ctx, s.programs())
			return map[string]any{"installed": installed}, err
		})
	case "tool-models":
		// A disconnect stops the list command.
		c.read(func(ctx context.Context) (any, error) {
			return s.toolModels(ctx, request.ToolType, request.Refresh)
		})
	case "tool-usage":
		// A disconnect stops the usage check.
		c.read(func(ctx context.Context) (any, error) {
			return s.toolUsage(ctx, request.ToolType, request.Refresh)
		})
	case "title-tools":
		c.reply(s.listTitleTools())
	case "title-test", "title-tool-set":
		if request.Settings == nil {
			c.reply(nil, errors.New("missing title tool"))
			return
		}
		// A disconnect cancels the test. Then title-tool-set saves nothing.
		c.read(func(ctx context.Context) (any, error) {
			if request.Operation == "title-test" {
				return s.testTitleTool(ctx, request.Settings.Choice())
			}
			return s.setTitleTool(ctx, request.Settings.Choice())
		})
	case "session-terminals":
		result, err := s.terminals(request.Session)
		c.reply(result, err)
	case "chat-turns":
		c.read(func(ctx context.Context) (any, error) { return s.chatTurnPage(ctx, request.Session, request.Run) })
	case "session-handoff":
		result, err := s.handoffInfo(request.Session)
		c.reply(result, err)
	case "composer-handoff":
		result, err := s.addHandoff(request.Session, request.Revision)
		c.reply(result, err)
	case "side-terminal-stop":
		result, err := s.stopSide(request.Session, request.Shell)
		c.reply(result, err)
	case "session-list":
		// The groups bound the reply. Without them, a reply could list each project.
		var result protocol.SessionPage
		err := errors.New("session-list needs groups")
		if len(request.Groups) > 0 {
			result, err = s.listSessions(history.SessionFilter{
				Limit: request.Limit, Groups: request.Groups, Offset: request.Offset, Include: request.Session, Archived: request.Archived, Query: request.Query,
			})
		}
		c.reply(result, err)
	case "session-archive":
		err := s.archiveSession(request.Session, request.Archived, request.Members)
		c.reply(map[string]bool{"archived": request.Archived}, err)
	case "session-pin":
		err := s.store.SetSessionPinned(request.Session, request.Pinned)
		c.reply(map[string]bool{"pinned": request.Pinned}, err)
	case "session-stop":
		result, err := s.stopSession(request.Session, request.Members)
		c.reply(result, err)
	case "query":
		result, err := s.store.Query(ctx, request.SQL)
		c.reply(result, err)
	case "storage-report":
		c.read(func(ctx context.Context) (any, error) { return s.store.StorageReport(ctx) })
	case "history-search":
		if request.Search == nil {
			c.reply(nil, errors.New("missing history search"))
			return
		}
		c.read(func(ctx context.Context) (any, error) { return s.store.Search(ctx, *request.Search, s.liveRows) })
	case "history-context":
		if request.Context == nil {
			c.reply(nil, errors.New("missing history context"))
			return
		}
		c.read(func(ctx context.Context) (any, error) {
			return s.store.SearchContext(ctx, *request.Context, s.liveRows)
		})
	case "workspace-changes":
		c.read(func(ctx context.Context) (any, error) { return s.workspaceChanges(ctx, request.Session, request.Diff) })
	case "workspace-files":
		c.read(func(ctx context.Context) (any, error) { return s.workspaceFiles(ctx, request.Session) })
	case "workspace-folders":
		c.read(func(ctx context.Context) (any, error) { return s.workspaceFolders(ctx, request.Session, request.Diff) })
	case "workspace-file":
		c.read(func(ctx context.Context) (any, error) { return s.workspaceFile(ctx, request.Session, request.Diff) })
	case "workspace-open":
		err := s.workspaceOpen(ctx, request.Session, request.Diff)
		c.reply(map[string]bool{"opened": err == nil}, err)
	case "workspace-reveal":
		err := s.workspaceReveal(ctx, request.Session, request.Diff)
		c.reply(map[string]bool{"revealed": err == nil}, err)
	case "composer-draft":
		result, err := s.composer(request.Session, request.Draft)
		c.reply(result, err)
	case "composer-sent":
		result, err := s.sentMessages(request.Session, request.Revision)
		c.reply(result, err)
	default:
		c.reply(nil, errors.New("unknown request"))
	}
}

// checkPort rejects a new port for Settings when another program holds it now. A port
// that is free now can still be held at the next start. The check skips the saved port,
// so other settings can save while another program holds that port. SaveSettings checks
// the range.
func (s *Server) checkPort(port int) error {
	if port < history.MinPort || port > 65535 || port == s.info.Port {
		return nil
	}
	saved, err := s.store.Settings()
	if err != nil || port == saved.Port {
		return err
	}
	listener, err := ListenLoopback(port)
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("another program uses port %d; choose another port", port)
	}
	if err != nil {
		return fmt.Errorf("cannot use port %d: %w", port, err)
	}
	return listener.Close()
}

// reply sends the reply of a stream that cannot start.
func (s *Server) reply(conn *protocol.Conn, result any, err error) {
	call{conn: conn}.reply(result, err)
}

// A call is one operation with one reply. id names the call on a shared connection. It
// is "" on a connection of one request. ctx ends when the client cancels the call or
// disconnects, and at server stop.
type call struct {
	conn *protocol.Conn
	id   string
	ctx  context.Context
}

func (c call) reply(result any, err error) {
	message := protocol.Message{Type: "result", ID: c.id}
	if err == nil {
		message.Result, err = json.Marshal(result)
	}
	if err != nil {
		message = protocol.Message{Type: "error", ID: c.id, Error: err.Error()}
	}
	err = c.conn.Send(message)
	// The client must get an answer, also when the result is too large to send. The
	// check of the size comes before the write, so the connection stays usable.
	if errors.Is(err, protocol.ErrMessageTooLarge) {
		err = c.conn.Send(protocol.Message{Type: "error", ID: c.id, Error: "the result exceeds 16 MiB"})
	}
	// After a failed write, the socket cannot send a later reply. The close tells the
	// client, and it ends the reader of a shared connection.
	if err != nil {
		c.conn.Close()
	}
}

// read runs SQLite or Git work that the client can cancel. A canceled read sends no
// reply.
func (c call) read(read func(context.Context) (any, error)) {
	result, err := read(c.ctx)
	if c.ctx.Err() == nil {
		c.reply(result, err)
	}
}

// oneCall returns the call of a connection that carries one request. The client sends
// nothing after its request, so a disconnect or another message cancels the call. finish
// closes the connection and waits for the disconnect reader.
func oneCall(ctx context.Context, conn *protocol.Conn) (call, func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	guard.Go("call reader", func() {
		defer close(done)
		conn.Receive()
		cancel()
	})
	return call{conn: conn, ctx: ctx}, func() {
		conn.Close()
		<-done
	}
}

// serveCalls runs the calls of a shared connection. Each request has an ID, and its reply
// has the same ID. The ID is a decimal number, and each call has a larger ID than the
// call before it. Thus an ID never returns, also after its reply, and the check needs no
// state of the running calls. The calls run at the same time, so a slow call does not
// delay the others. A cancel message cancels the read of one call. A closed connection cancels the
// reads of all its calls. The server answers ping with pong. Another message closes the
// connection. At server stop, the connection closes after the running calls end.
func (s *Server) serveCalls(ctx context.Context, conn *protocol.Conn) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	running := map[string]context.CancelFunc{}
	stopping := false
	var latest uint64
	open, closeAll := context.WithCancel(ctx)
	defer func() { conn.Close(); closeAll(); wg.Wait() }()
	stop := context.AfterFunc(ctx, func() {
		mu.Lock()
		defer mu.Unlock()
		stopping = true
		if len(running) == 0 {
			conn.Close()
		}
	})
	defer stop()
	for {
		message, err := conn.Receive()
		if err != nil {
			return
		}
		switch message.Type {
		case "ping":
			if conn.Send(protocol.Message{Type: "pong"}) != nil {
				return
			}
			continue
		case "cancel":
			mu.Lock()
			if cancel := running[message.ID]; cancel != nil {
				cancel()
			}
			mu.Unlock()
			continue
		case "request":
		default:
			return
		}
		id, request := message.ID, message.Request
		number, err := strconv.ParseUint(id, 10, 64)
		if err != nil || number <= latest || id != strconv.FormatUint(number, 10) || request == nil {
			return
		}
		latest = number
		mu.Lock()
		// The context ends at once at server stop. The stop callback can run later.
		if ctx.Err() != nil {
			mu.Unlock()
			call{conn: conn, id: id}.reply(nil, errors.New("server is stopping"))
			continue
		}
		if streams[request.Operation] != nil || request.Operation == "calls" {
			mu.Unlock()
			call{conn: conn, id: id}.reply(nil, fmt.Errorf("%s needs a connection of its own", request.Operation))
			continue
		}
		callContext, cancel := context.WithCancel(open)
		running[id] = cancel
		wg.Add(1)
		mu.Unlock()
		guard.Go(request.Operation, func() {
			defer wg.Done()
			defer func() {
				// net/http recovers a panic only in its own handler goroutine. A call runs in
				// this goroutine, so it recovers here. The other calls continue.
				if failure := recover(); failure != nil {
					log.Printf("%s: panic in a call: %v\n%s", request.Operation, failure, debug.Stack())
					call{conn: conn, id: id}.reply(nil, fmt.Errorf("%s failed with an internal error; server.log has the details", request.Operation))
				}
				mu.Lock()
				defer mu.Unlock()
				cancel()
				delete(running, id)
				if stopping && len(running) == 0 {
					conn.Close()
				}
			}()
			s.answer(ctx, call{conn: conn, id: id, ctx: callContext}, request)
		})
	}
}
