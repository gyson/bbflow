package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	pb "bbflow/internal/gen/bbflow/v1"
	rpc "bbflow/internal/gen/bbflow/v1/bbflowv1connect"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
)

func testRPC(t *testing.T, s *Server, remote bool) (rpc.WorkspaceServiceClient, func() (context.Context, context.CancelFunc)) {
	t.Helper()
	s.ctx, s.cancel = context.WithCancel(t.Context())
	s.info.Instance = fixtureInstance
	ts := httptest.NewServer(s.rpcHandler(func(*http.Request) bool { return !remote }))
	t.Cleanup(ts.Close)
	t.Cleanup(s.cancel)
	c := rpc.NewWorkspaceServiceClient(connect.NewClient(connecthttp.NewTransport(ts.Client(), ts.URL, connecthttp.WithReadMaxBytes(protocol.MaxMessage))))
	return c, func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithTimeout(t.Context(), requestLimit)
		ctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set(protocol.ProtocolHeader, protocol.Version)
		info.RequestHeader().Set(protocol.InstanceHeader, s.info.Instance)
		if remote {
			info.RequestHeader().Set("Origin", "https://"+strings.TrimPrefix(ts.URL, "http://"))
			info.RequestHeader().Set(loginHeader, "user@example.com")
			s.remote.mu.Lock()
			s.remote.host = strings.TrimPrefix(ts.URL, "http://")
			s.remote.mu.Unlock()
		}
		return ctx, cancel
	}
}

func slowUsage(t *testing.T) (s *Server, pid string) {
	t.Helper()
	pid = filepath.Join(t.TempDir(), "pid")
	agy := usageScript(t, "agy", "echo $$ > '"+pid+"'\nexec sleep 30\n")
	return usageServer(t, map[string]string{string(builtin.AgyID): agy}, string(builtin.AgyID)), pid
}

// waitProcess waits until the process of the file starts, or until it ends.
func waitProcess(t *testing.T, pid string, running bool) {
	t.Helper()
	deadline := time.Now().Add(requestLimit)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(pid)
		if id, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			if (syscall.Kill(id, 0) == nil) == running {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the usage check did not reach running=%v", running)
}

func TestRPCConcurrentCancellation(t *testing.T) {
	for _, stop := range []bool{false, true} {
		s, pid := slowUsage(t)
		client, open := testRPC(t, s, false)
		ctx, cancel := open()
		done := make(chan error, 1)
		go func() {
			_, err := client.ToolUsage(ctx, &pb.ToolUsageRequest{ToolType: string(builtin.AgyID), Refresh: true})
			done <- err
		}()
		waitProcess(t, pid, true)
		read, finish := open()
		if _, err := client.SettingsGet(read, &pb.SettingsGetRequest{}); err != nil {
			t.Fatal(err)
		}
		finish()
		if stop {
			s.cancel()
		} else {
			cancel()
		}
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("canceled call succeeded")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("call did not stop")
		}
		cancel()
		waitProcess(t, pid, false)
	}
}

func revealServer(t *testing.T, reveal func(context.Context, string) error) (*Server, protocol.Request) {
	t.Helper()
	s := diffServer(t)
	s.reveal = reveal
	workspace := t.TempDir()
	writeFiles(t, workspace, map[string]string{"notes.md": "# Notes\n"})
	id := diffSession(t, s, workspace)
	return s, protocol.Request{Operation: "workspace-reveal", Session: id, Diff: &protocol.DiffRequest{Path: "notes.md"}}
}

func TestRPCRecoversPanic(t *testing.T) {
	s, req := revealServer(t, func(context.Context, string) error { panic("fixture panic") })
	client, open := testRPC(t, s, false)
	ctx, cancel := open()
	defer cancel()
	input, err := protocol.Convert[pb.WorkspaceRevealRequest](req)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.WorkspaceReveal(ctx, input)
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeInternal || strings.Contains(err.Error(), "fixture panic") {
		t.Fatal(err)
	}
	ctx, cancel = open()
	defer cancel()
	if _, err = client.SettingsGet(ctx, &pb.SettingsGetRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteSaveReturnsReplyBeforeRevocation(t *testing.T) {
	const host, login = "my-mac.example.ts.net", "user@example.com"
	s, _ := composerServer(t)
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.RemoteOn, settings.RemoteHost, settings.RemoteLogin = true, host, login
	if settings, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	s.remote.saved(settings, nil)

	client, open := testRPC(t, s, true)
	ctx, cancel := open()
	defer cancel()
	settings.RemoteOn = false
	input, err := protocol.Convert[pb.Settings](settings)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.SettingsSave(ctx, &pb.SettingsSaveRequest{Settings: input})
	if err != nil || reply.RemoteOn {
		t.Fatal(reply, err)
	}
	ctx, cancel = open()
	defer cancel()
	if _, err = client.SettingsGet(ctx, &pb.SettingsGetRequest{}); err == nil {
		t.Fatal("remote read after revocation")
	}
}

// Exercise the public JSON endpoint without the generated client. Only a request
// for the expected server from the page's own origin can change the title.
func TestRPCIdentityAndOrigin(t *testing.T) {
	s, id := composerServer(t)
	s.ctx = t.Context()
	handler := s.rpcHandler(func(*http.Request) bool { return true })
	for _, tc := range []struct {
		name, origin, version, instance string
		status                          int
	}{
		{"foreign", "http://other.test", protocol.Version, fixtureInstance, 403},
		{"opaque", "null", protocol.Version, fixtureInstance, 403},
		{"wrong scheme", "https://localhost:1234", protocol.Version, fixtureInstance, 403},
		{"wrong version", "http://localhost:1234", "bbflow/old", fixtureInstance, 409},
		{"replacement", "http://localhost:1234", protocol.Version, "other", 409},
		{"missing instance", "", protocol.Version, "", 409},
		{"browser", "http://localhost:1234", protocol.Version, fixtureInstance, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://localhost:1234"+rpc.WorkspaceServiceSessionRenameProcedure,
				strings.NewReader(`{"session":"`+string(id)+`","name":"Updated"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			req.Header.Set(protocol.ProtocolHeader, tc.version)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.instance != "" {
				req.Header.Set(protocol.InstanceHeader, tc.instance)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body)
			}
			session, err := s.store.Session(id)
			if err != nil || (session.Title == "Updated") != (tc.status == 200) {
				t.Fatalf("title %q: %v", session.Title, err)
			}
		})
	}
}

func TestRejectOversizedRPC(t *testing.T) {
	s, _ := composerServer(t)
	client, open := testRPC(t, s, false)
	ctx, cancel := open()
	defer cancel()
	_, err := client.PluginCheck(ctx, &pb.PluginCheckRequest{Plugin: make([]byte, protocol.MaxMessage)})
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeResourceExhausted {
		t.Fatalf("oversized request: %v", err)
	}
	ctx, cancel = open()
	defer cancel()
	if _, err := client.SettingsGet(ctx, &pb.SettingsGetRequest{}); err != nil {
		t.Fatal(err)
	}
}
