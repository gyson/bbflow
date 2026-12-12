package server

import (
	"context"
	"encoding/json"
	"errors"

	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// The request context cancels reads. Once a command starts, server shutdown
// controls its lifetime, even if the client disconnects before the reply.
type workspaceAPI struct{ *Server }

func response[T any](value any, err error) (*T, error) {
	if err != nil {
		return nil, err
	}
	return protocol.Convert[T](value)
}

func (s *workspaceAPI) Stop(ctx context.Context, request *pb.StopRequest) (*pb.StopResult, error) {
	if request.Instance != s.info.Instance {
		return nil, errors.New("server instance changed; retry stop")
	}
	currentRPC(ctx).stop = true
	return &pb.StopResult{Stopping: true}, nil
}

func (s *workspaceAPI) UpdateCheck(ctx context.Context, request *pb.UpdateCheckRequest) (*pb.Checking, error) {
	err := s.checkNow()
	return &pb.Checking{Checking: err == nil}, err
}

func (s *workspaceAPI) UpdateStart(ctx context.Context, request *pb.UpdateStartRequest) (*pb.Updating, error) {
	err := s.startUpdate(request.Version, request.Revision)
	return &pb.Updating{Updating: err == nil}, err
}

func (s *workspaceAPI) Query(ctx context.Context, request *pb.QueryRequest) (*pb.QueryResult, error) {
	v, err := s.store.Query(ctx, request.Sql)
	if err != nil {
		return nil, err
	}
	result := &pb.QueryResult{Columns: v.Columns, Truncated: v.Truncated}
	for _, row := range v.Rows {
		data, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		result.Rows = append(result.Rows, data)
	}
	return result, nil
}

func (s *workspaceAPI) StorageReport(ctx context.Context, request *pb.StorageReportRequest) (*pb.StorageReport, error) {
	return response[pb.StorageReport](s.store.StorageReport(ctx))
}

func (s *workspaceAPI) ProjectList(ctx context.Context, request *pb.ProjectListRequest) (*pb.Projects, error) {
	result, err := s.store.Projects()
	return response[pb.Projects](map[string]any{"projects": result}, err)
}

func (s *workspaceAPI) ProjectAdd(ctx context.Context, request *pb.ProjectAddRequest) (*pb.Project, error) {
	return response[pb.Project](s.addProject(request.Name, request.Workspace))
}

func (s *workspaceAPI) ProjectRename(ctx context.Context, request *pb.ProjectRenameRequest) (*pb.Renamed, error) {
	err := s.store.RenameProject(history.ProjectID(request.Project), request.Name)
	return &pb.Renamed{Renamed: err == nil}, err
}

func (s *workspaceAPI) ProjectRemove(ctx context.Context, request *pb.ProjectRemoveRequest) (*pb.Removed, error) {
	err := s.store.RemoveProject(history.ProjectID(request.Project))
	return &pb.Removed{Removed: err == nil}, err
}

func (s *workspaceAPI) WorkspaceInspect(ctx context.Context, request *pb.WorkspaceInspectRequest) (*pb.RepositoryInfo, error) {
	return response[pb.RepositoryInfo](inspectRepository(ctx, request.Workspace), nil)
}

func (s *workspaceAPI) ProjectDraft(ctx context.Context, request *pb.ProjectDraftRequest) (*pb.SessionDetail, error) {
	result, err := s.prepareProject(s.ctx, history.ProjectID(request.Project), history.SessionID(request.Parent))
	return response[pb.SessionDetail](s.sessionDetail(result), err)
}

func (s *workspaceAPI) SessionFork(ctx context.Context, request *pb.SessionForkRequest) (*pb.SessionDetail, error) {
	result, err := s.forkSession(s.ctx, history.SessionID(request.Session))
	return response[pb.SessionDetail](s.sessionDetail(result), err)
}

func (s *workspaceAPI) SessionConfig(ctx context.Context, req *pb.SessionConfigRequest) (*pb.SessionDetail, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	if request.Preparation == nil {
		result, err := s.store.Session(request.Session)
		return response[pb.SessionDetail](s.sessionDetail(result), err)
	}
	result, err := s.savePreparation(request)
	return response[pb.SessionDetail](s.sessionDetail(result), err)
}

func (s *workspaceAPI) SessionList(ctx context.Context, req *pb.SessionListRequest) (*pb.SessionPage, error) {
	// Groups bound the reply. An unfiltered read could list every project.
	if len(req.Groups) == 0 {
		return nil, errors.New("session-list needs groups")
	}
	return response[pb.SessionPage](s.listSessions(history.SessionFilter{
		Limit: int(req.Limit), Groups: req.Groups, Offset: int(req.Offset),
		Include: history.SessionID(req.Session), Archived: req.Archived, Query: req.Query,
	}))
}

func (s *workspaceAPI) SessionRename(ctx context.Context, request *pb.SessionRenameRequest) (*pb.Renamed, error) {
	err := s.store.RenameSession(history.SessionID(request.Session), request.Name)
	if err == nil {
		s.titles.Add(1)
	}
	return &pb.Renamed{Renamed: err == nil}, err
}

// Preserve an explicit empty selection. Nil means stop the root session.
func sessionIDs(ids []string) []history.SessionID {
	result := make([]history.SessionID, len(ids))
	for i, id := range ids {
		result[i] = history.SessionID(id)
	}
	return result
}

func (s *workspaceAPI) SessionArchive(ctx context.Context, req *pb.SessionArchiveRequest) (*pb.Archived, error) {
	err := s.archiveSession(history.SessionID(req.Session), req.Archived, sessionIDs(req.Members))
	return &pb.Archived{Archived: req.Archived}, err
}

func (s *workspaceAPI) SessionPin(ctx context.Context, request *pb.SessionPinRequest) (*pb.Pinned, error) {
	err := s.store.SetSessionPinned(history.SessionID(request.Session), request.Pinned)
	return &pb.Pinned{Pinned: request.Pinned}, err
}

func (s *workspaceAPI) SessionStop(ctx context.Context, request *pb.SessionStopRequest) (*pb.Stopped, error) {
	var members []history.SessionID
	if request.Members != nil {
		members = sessionIDs(request.Members.Ids)
	}
	return response[pb.Stopped](s.stopSession(history.SessionID(request.Session), members))
}

func (s *workspaceAPI) SideTerminalStop(ctx context.Context, request *pb.SideTerminalStopRequest) (*pb.Stopped, error) {
	return response[pb.Stopped](s.stopSide(history.SessionID(request.Session), request.Shell))
}

func (s *workspaceAPI) SessionTerminals(ctx context.Context, request *pb.SessionTerminalsRequest) (*pb.Terminals, error) {
	result, err := s.terminals(history.SessionID(request.Session))
	return response[pb.Terminals](map[string]any{"terminals": result}, err)
}

func (s *workspaceAPI) SessionHandoff(ctx context.Context, request *pb.SessionHandoffRequest) (*pb.Handoff, error) {
	return response[pb.Handoff](s.handoffInfo(history.SessionID(request.Session)))
}

func (s *workspaceAPI) WorktreeRemove(ctx context.Context, request *pb.WorktreeRemoveRequest) (*pb.Removed, error) {
	err := s.removeWorktree(s.ctx, history.SessionID(request.Session))
	return &pb.Removed{Removed: err == nil}, err
}

func (s *workspaceAPI) ChatStart(ctx context.Context, req *pb.ChatStartRequest) (*pb.SessionDetail, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	return response[pb.SessionDetail](s.startChatDraft(s.ctx, request))
}

func (s *workspaceAPI) ChatSend(ctx context.Context, req *pb.ChatSendRequest) (*pb.SessionDetail, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	return response[pb.SessionDetail](s.sendChat(request))
}

func (s *workspaceAPI) ChatTurns(ctx context.Context, request *pb.ChatTurnsRequest) (*pb.ChatTurns, error) {
	return response[pb.ChatTurns](s.chatTurnPage(ctx, history.SessionID(request.Session), history.RunID(request.Run)))
}

func (s *workspaceAPI) HistorySearch(ctx context.Context, req *pb.HistorySearchRequest) (*pb.SearchPage, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	if request.Search == nil {
		return nil, errors.New("missing history search")
	}
	return response[pb.SearchPage](s.store.Search(ctx, *request.Search, s.liveRows))
}

func (s *workspaceAPI) HistoryContext(ctx context.Context, req *pb.HistoryContextRequest) (*pb.SearchContext, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	if request.Context == nil {
		return nil, errors.New("missing history context")
	}
	return response[pb.SearchContext](s.store.SearchContext(ctx, *request.Context, s.liveRows))
}

func diffRequest(d *pb.DiffRequest) *protocol.DiffRequest {
	if d == nil {
		return nil
	}
	return &protocol.DiffRequest{Baseline: d.GetBaseline(), From: d.GetFrom(), To: d.GetTo(), Path: d.GetPath(), OldPath: d.GetOldPath(), Folders: d.Folders}
}

func (s *workspaceAPI) WorkspaceChanges(ctx context.Context, req *pb.WorkspaceChangesRequest) (*pb.WorkspaceChanges, error) {
	return response[pb.WorkspaceChanges](s.workspaceChanges(ctx, history.SessionID(req.Session), diffRequest(req.Diff)))
}

func (s *workspaceAPI) WorkspaceFiles(ctx context.Context, request *pb.WorkspaceFilesRequest) (*pb.WorkspaceFiles, error) {
	return response[pb.WorkspaceFiles](s.workspaceFiles(ctx, history.SessionID(request.Session)))
}

func (s *workspaceAPI) WorkspaceFolders(ctx context.Context, req *pb.WorkspaceFoldersRequest) (*pb.WorkspaceFolders, error) {
	return response[pb.WorkspaceFolders](s.workspaceFolders(ctx, history.SessionID(req.Session), diffRequest(req.Diff)))
}

func (s *workspaceAPI) WorkspaceFile(ctx context.Context, req *pb.WorkspaceFileRequest) (*pb.WorkspaceFile, error) {
	file, err := s.workspaceFile(ctx, history.SessionID(req.Session), diffRequest(req.Diff))
	result, err := response[pb.WorkspaceFile](file, err)
	if err != nil {
		return nil, err
	}
	result.HasChanges = file.Changes != nil
	return result, nil
}

func (s *workspaceAPI) WorkspaceOpen(ctx context.Context, req *pb.WorkspaceOpenRequest) (*pb.Opened, error) {
	err := s.workspaceOpen(s.ctx, history.SessionID(req.Session), diffRequest(req.Diff))
	return &pb.Opened{Opened: err == nil}, err
}

func (s *workspaceAPI) WorkspaceReveal(ctx context.Context, req *pb.WorkspaceRevealRequest) (*pb.Revealed, error) {
	err := s.workspaceReveal(s.ctx, history.SessionID(req.Session), diffRequest(req.Diff))
	return &pb.Revealed{Revealed: err == nil}, err
}

func (s *workspaceAPI) ComposerDraft(ctx context.Context, req *pb.ComposerDraftRequest) (*pb.Composer, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	return response[pb.Composer](s.composer(request.Session, request.Draft))
}

func (s *workspaceAPI) ComposerHandoff(ctx context.Context, request *pb.ComposerHandoffRequest) (*pb.Composer, error) {
	return response[pb.Composer](s.addHandoff(history.SessionID(request.Session), request.Revision))
}

func (s *workspaceAPI) ComposerSent(ctx context.Context, request *pb.ComposerSentRequest) (*pb.SentPage, error) {
	return response[pb.SentPage](s.sentMessages(history.SessionID(request.Session), request.Revision))
}

func (s *workspaceAPI) SettingsGet(ctx context.Context, request *pb.SettingsGetRequest) (*pb.Settings, error) {
	return response[pb.Settings](s.store.Settings())
}

func (s *workspaceAPI) SettingsSave(ctx context.Context, req *pb.SettingsSaveRequest) (*pb.Settings, error) {
	if req.Settings == nil {
		return nil, errors.New("missing settings")
	}
	if err := s.checkPort(int(req.Settings.Port)); err != nil {
		return nil, err
	}
	settings, err := protocol.Convert[history.Settings](req.Settings)
	if err != nil {
		return nil, err
	}
	result, err := s.store.SaveSettings(*settings)
	if err != nil {
		return nil, err
	}
	s.updates.saved(result)
	s.remote.saved(result, currentRPC(ctx).conn)
	return response[pb.Settings](result, nil)
}

func (s *workspaceAPI) PluginList(ctx context.Context, request *pb.PluginListRequest) (*pb.PluginList, error) {
	return response[pb.PluginList](s.listPlugins())
}

func (s *workspaceAPI) PluginCheck(ctx context.Context, req *pb.PluginCheckRequest) (*pb.PluginCheck, error) {
	request := &protocol.Request{Plugin: req.Plugin}
	return response[pb.PluginCheck](s.checkPlugin(request))
}

func (s *workspaceAPI) PluginAdd(ctx context.Context, req *pb.PluginAddRequest) (*pb.PluginAddResult, error) {
	request := &protocol.Request{Plugin: req.Plugin, Enable: req.Enable, ResetInvalidDefaults: req.ResetInvalidDefaults}
	return response[pb.PluginAddResult](s.addPlugin(request))
}

func (s *workspaceAPI) PluginRemove(ctx context.Context, request *pb.PluginRemoveRequest) (*pb.PluginRemoveResult, error) {
	return response[pb.PluginRemoveResult](s.removePlugin(plugin.ID(request.PluginId)))
}

func (s *workspaceAPI) ToolPreview(ctx context.Context, req *pb.ToolPreviewRequest) (*pb.ToolPreview, error) {
	request, err := protocol.Convert[protocol.Request](req)
	if err != nil {
		return nil, err
	}
	return response[pb.ToolPreview](s.previewTool(request))
}

func (s *workspaceAPI) ToolCheck(ctx context.Context, request *pb.ToolCheckRequest) (*pb.Installed, error) {
	installed, err := InstalledTools(ctx, s.programs())
	return &pb.Installed{Installed: installed}, err
}

func (s *workspaceAPI) ToolModels(ctx context.Context, request *pb.ToolModelsRequest) (*pb.ToolModels, error) {
	// A disconnect stops the list command.
	return response[pb.ToolModels](s.toolModels(ctx, request.ToolType, request.Refresh))
}

func (s *workspaceAPI) ToolUsage(ctx context.Context, request *pb.ToolUsageRequest) (*pb.ToolUsage, error) {
	// A disconnect stops the usage check.
	return response[pb.ToolUsage](s.toolUsage(ctx, request.ToolType, request.Refresh))
}

func (s *workspaceAPI) TitleTools(ctx context.Context, request *pb.TitleToolsRequest) (*pb.TitleTools, error) {
	return response[pb.TitleTools](s.listTitleTools())
}

func (s *workspaceAPI) TitleTest(ctx context.Context, req *pb.TitleTestRequest) (*pb.TitleTest, error) {
	if req.Settings == nil {
		return nil, errors.New("missing title tool")
	}
	choice := history.TitleChoice{Tool: req.Settings.TitleTool, Model: req.Settings.TitleModel, Effort: req.Settings.TitleEffort}
	return response[pb.TitleTest](s.testTitleTool(ctx, choice))
}

func (s *workspaceAPI) TitleToolSet(ctx context.Context, req *pb.TitleToolSetRequest) (*pb.TitleToolSet, error) {
	if req.Settings == nil {
		return nil, errors.New("missing title tool")
	}
	choice := history.TitleChoice{Tool: req.Settings.TitleTool, Model: req.Settings.TitleModel, Effort: req.Settings.TitleEffort}
	return response[pb.TitleToolSet](s.setTitleTool(ctx, choice))
}
