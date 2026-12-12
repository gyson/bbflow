package client

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/history"
	"bbflow/internal/protocol"
	"connectrpc.com/connect/v2"
)

// Keep the CLI's JSON output independent of protobuf's JSON representation
// of 64-bit numbers, byte strings and repeated fields.
func invoke(saved protocol.ServerInfo, r protocol.Request, timeout time.Duration) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(protocol.ProtocolHeader, protocol.Version)
	info.RequestHeader().Set(protocol.InstanceHeader, saved.Instance)
	c, release, err := service(ctx, saved)
	if err != nil {
		return nil, err
	}
	defer release()
	var result any

	switch r.Operation {
	case "stop":
		result, err = call(ctx, r, c.Stop)
	case "update-check":
		result, err = call(ctx, r, c.UpdateCheck)
	case "update-start":
		result, err = call(ctx, r, c.UpdateStart)
	case "query":
		result, err = call(ctx, r, c.Query)
	case "storage-report":
		result, err = call(ctx, r, c.StorageReport)
	case "project-list":
		result, err = call(ctx, r, c.ProjectList)
	case "project-add":
		result, err = call(ctx, r, c.ProjectAdd)
	case "project-rename":
		result, err = call(ctx, r, c.ProjectRename)
	case "project-remove":
		result, err = call(ctx, r, c.ProjectRemove)
	case "workspace-inspect":
		result, err = call(ctx, r, c.WorkspaceInspect)
	case "project-draft":
		result, err = call(ctx, r, c.ProjectDraft)
	case "session-fork":
		result, err = call(ctx, r, c.SessionFork)
	case "session-config":
		result, err = call(ctx, r, c.SessionConfig)
	case "session-list":
		result, err = call(ctx, r, c.SessionList)
	case "session-rename":
		result, err = call(ctx, r, c.SessionRename)
	case "session-archive":
		result, err = call(ctx, r, c.SessionArchive)
	case "session-pin":
		result, err = call(ctx, r, c.SessionPin)
	case "session-stop":
		req := &pb.SessionStopRequest{Session: string(r.Session)}
		if r.Members != nil {
			req.Members = &pb.Family{}
			for _, id := range r.Members {
				req.Members.Ids = append(req.Members.Ids, string(id))
			}
		}
		result, err = c.SessionStop(ctx, req)
	case "side-terminal-stop":
		result, err = call(ctx, r, c.SideTerminalStop)
	case "session-terminals":
		result, err = call(ctx, r, c.SessionTerminals)
	case "session-handoff":
		result, err = call(ctx, r, c.SessionHandoff)
	case "worktree-remove":
		result, err = call(ctx, r, c.WorktreeRemove)
	case "chat-start":
		result, err = call(ctx, r, c.ChatStart)
	case "chat-send":
		result, err = call(ctx, r, c.ChatSend)
	case "chat-turns":
		result, err = call(ctx, r, c.ChatTurns)
	case "history-search":
		result, err = call(ctx, r, c.HistorySearch)
	case "history-context":
		result, err = call(ctx, r, c.HistoryContext)
	case "workspace-changes":
		result, err = call(ctx, r, c.WorkspaceChanges)
	case "workspace-files":
		result, err = call(ctx, r, c.WorkspaceFiles)
	case "workspace-folders":
		result, err = call(ctx, r, c.WorkspaceFolders)
	case "workspace-file":
		result, err = call(ctx, r, c.WorkspaceFile)
	case "workspace-open":
		result, err = call(ctx, r, c.WorkspaceOpen)
	case "workspace-reveal":
		result, err = call(ctx, r, c.WorkspaceReveal)
	case "composer-draft":
		result, err = call(ctx, r, c.ComposerDraft)
	case "composer-handoff":
		result, err = call(ctx, r, c.ComposerHandoff)
	case "composer-sent":
		result, err = call(ctx, r, c.ComposerSent)
	case "settings-get":
		result, err = call(ctx, r, c.SettingsGet)
	case "settings-save":
		result, err = call(ctx, r, c.SettingsSave)
	case "plugin-list":
		result, err = call(ctx, r, c.PluginList)
	case "plugin-check":
		result, err = c.PluginCheck(ctx, &pb.PluginCheckRequest{Plugin: r.Plugin})
	case "plugin-add":
		result, err = c.PluginAdd(ctx, &pb.PluginAddRequest{Plugin: r.Plugin, Enable: r.Enable, ResetInvalidDefaults: r.ResetInvalidDefaults})
	case "plugin-remove":
		result, err = call(ctx, r, c.PluginRemove)
	case "tool-preview":
		result, err = call(ctx, r, c.ToolPreview)
	case "tool-check":
		result, err = call(ctx, r, c.ToolCheck)
	case "tool-models":
		result, err = call(ctx, r, c.ToolModels)
	case "tool-usage":
		result, err = call(ctx, r, c.ToolUsage)
	case "title-tools":
		result, err = call(ctx, r, c.TitleTools)
	case "title-test":
		result, err = call(ctx, r, c.TitleTest)
	case "title-tool-set":
		result, err = call(ctx, r, c.TitleToolSet)
	default:
		return nil, errors.New("unknown operation")
	}
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) && ce.IsRemote() && ce.Message() != "" {
			return nil, errors.New(ce.Message())
		}
		return nil, err
	}
	switch v := result.(type) {
	case *pb.SessionDetail:
		return domainJSON[protocol.SessionDetail](v)
	case *pb.Composer:
		return domainJSON[protocol.Composer](v)
	case *pb.Settings:
		return domainJSON[history.Settings](v)
	case *pb.SessionPage:
		return domainJSON[protocol.SessionPage](v)
	case *pb.WorkspaceFile:
		f, err := protocol.Convert[protocol.WorkspaceFile](v)
		if err != nil {
			return nil, err
		}
		if v.HasChanges && f.Changes == nil {
			f.Changes = []protocol.LineChange{}
		}
		return json.Marshal(f)
	case *pb.QueryResult:
		rows := make([]json.RawMessage, len(v.Rows))
		for i, row := range v.Rows {
			rows[i] = row
		}
		result = map[string]any{"columns": v.Columns, "rows": rows, "truncated": v.Truncated}
	case *pb.Projects:
		result = v.Projects
	case *pb.Terminals:
		result = v.Terminals
	}
	return json.Marshal(result)
}

func call[In, Out any](ctx context.Context, r protocol.Request, method func(context.Context, *In) (*Out, error)) (*Out, error) {
	req, err := protocol.Convert[In](r)
	if err != nil {
		return nil, err
	}
	return method(ctx, req)
}

func domainJSON[T any](v any) (json.RawMessage, error) {
	data, err := protocol.Convert[T](v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(data)
}
