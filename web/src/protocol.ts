import type { MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError, createClient, type CallOptions } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-web';
import { WorkspaceService } from './gen/bbflow/v1/service_pb.js';
import { ControlSchema, type Event as ViewEvent } from './gen/bbflow/v1/view_pb.js';
import { replaces, restartedMessage, serverReplaced } from './restart.js';

export const VERSION = 'bbflow/69';

// After a lost connection, a view tries again with increasing delays up to this limit.
// A short limit lets open tabs find a restarted server soon.
export const retryLimit = 5000;

// These types match internal/protocol/protocol.go.
export interface Size { rows: number; cols: number }

export interface ServerInfo {
  protocol: string;
  instance: string;
  pid: number;
  dataDir: string;
  port: number;
  executable: string;
}

// A newer bbflow release for the server. revision identifies the offer. It changes when
// a check finds another release or another action. version is the version of the
// running server. installed means that the executable already has the release, so the
// update only restarts the server.
export interface Update { revision: number; version: string; available: string; installed?: boolean; state: 'available' | 'updating' }

// Why an update failed. available is the release of that update.
export interface UpdateFailure { available: string; error: string }

// The release check state of the server. version is the version of the running server.
// canUpdate is false for a build that cannot check or update, such as a development
// build. checks counts the checks that ended, so that a view can tell two checks of the
// same second apart. checked is the end time of the last check, and error tells why
// that check failed. offer is the newer release that the last successful check found.
// failed tells why the last update failed. A new update removes it.
export interface Release { version: string; canUpdate?: boolean; checking?: boolean; checks?: number; checked?: string; error?: string; offer?: Update; failed?: UpdateFailure }

export interface Project { id: string; name: string; workspace: string; created: string }

export type PluginOrigin = 'builtin' | 'external';

export interface EffortDescriptor { style: 'separate' | 'model-suffix'; defaultChoices?: string[] }
export interface ModelDescriptor { source: 'static' | 'command'; effort?: EffortDescriptor }
export interface PermissionDescriptor { value: string; label: string }
export interface InputDescriptor { id: string; label: string }
// The values of the launch inputs of a plugin, by input ID.
export type InputValues = Record<string, string>;
export interface PluginDescriptor {
  id: string;
  name: string;
  origin: PluginOrigin;
  program: string;
  hasSession?: boolean;
  hasTitle?: boolean;
  titleUsesPath?: boolean;
  titleInArguments?: boolean;
  models?: ModelDescriptor;
  permissions?: PermissionDescriptor[];
  inputs?: InputDescriptor[];
  firstMessage?: boolean;
  // The plugin has startup steps, which type values in the terminal after the CLI
  // starts. With messageStep, a step types the first message, so the message is not in
  // the startup command.
  startupSteps?: boolean;
  messageStep?: boolean;
  chat?: boolean;
  hasUsage?: boolean;
}
export interface PluginList { revision: number; plugins: PluginDescriptor[] }
export interface ToolPreview { command: string; error?: string }
// An installed manifest of Settings.plugins. The manifest editor shows all of its fields.
// See internal/plugin.Manifest.
export interface PluginManifest { apiVersion: number; id: string; name: string; program: string; models?: object; permissions?: object[]; inputs?: object[]; terminal?: object; chat?: object; title?: object; usage?: object }
// PluginCheck is the reply of plugin-check. See protocol.PluginCheck.
export interface PluginCheck { plugin: PluginDescriptor; update?: boolean; session?: string; title?: string; models?: string; usage?: string; reset?: string }
export interface PluginAddResult { settings: Settings; added: boolean; pluginsRevision: number }
export interface PluginRemoveResult { settings: Settings; name: string; titleReset?: boolean; pluginsRevision: number }

// type is a plugin ID (built-in or namespace/name). origin marks built-in or external
// plugins.
// enabled is false for a tool that is off. A tool that is off is not a choice for new
// sessions. path is the optional CLI path of a plugin tool. An empty path selects the
// default program of the plugin.
// A saved prompt. The ＋ menu of the message editor puts its text at the cursor. group is
// the ID of its prompt group, or empty for a prompt at the top level of the menu.
export interface Prompt { id: string; name: string; text: string; group: string }
// A named group of saved prompts. The ＋ menu shows its prompts in a submenu.
export interface PromptGroup { id: string; name: string }
// A profile is a named choice of the model, the thinking effort, and the permission mode
// of one plugin tool. An empty value adds no option. The client gives each new profile its
// ID.
export interface Profile { id: string; name: string; model: string; effort: string; permission: string }
// profiles are the profiles of a plugin tool, in the order of the Profile row of a draft.
// defaultProfile is the ID of the profile that new drafts start with, and new terminals
// of another tool than the latest terminal, or empty for the defaults of the CLI. Shell has no profiles.
// firstMessage tells what a session start does with the message of the message editor.
// argument passes it in the startup command of the tool. manual keeps it in the editor,
// and the user sends it.
export interface Tool { id: string; name: string; command: string; type: string; origin: PluginOrigin; profiles: Profile[]; defaultProfile: string; enabled: boolean; path: string; firstMessage: 'argument' | 'manual' }
// One choice of a model list. efforts lists its thinking efforts. default is the effort of
// the CLI when bbflow adds no effort option.
export interface ToolModel { id: string; name: string; efforts: string[]; default?: string }
// The model list of a tool type. source is the command that printed it, or empty for a
// built-in list. efforts lists the efforts for any model. loaded is the time of the list.
export interface ToolModels { type: string; source: string; models: ToolModel[]; efforts: string[]; loaded: string }
// One usage limit of a plan. label names its length, such as '5-hour' or 'Weekly'. model
// names the model of a limit for one model. used is the used part in percent. resets is
// the reset time in RFC 3339 format, or absent when the CLI does not tell it.
export interface UsageWindow { label: string; model?: string; used: number; resets?: string }
// A set of models that share their limits. A group without a name has all models.
export interface UsageGroup { name?: string; windows: UsageWindow[] }
// The last usage check of a tool type. checked is the time of the report, or absent
// without a report. error is the error of the last check. With a report, the report is
// then from an earlier check.
export interface ToolUsage { type: string; plan?: string; groups: UsageGroup[]; checked?: string; error?: string }
// port 0 selects the automatic port. A saved port applies at the next server start.
// remoteOn is the switch of remote access. Remote access works only while it is on and
// remoteHost and remoteLogin are both set.
// shellOff turns off the built-in Shell, the tool with the empty ID.
export interface Settings { revision: number; appearance: string; defaultTool: string; shellOff: boolean; worktree: boolean; base: string; tools: Tool[]; plugins?: PluginManifest[]; titleTool: string; titleModel: string; titleEffort: string; updateCheck: boolean; port: number; remoteOn: boolean; remoteHost: string; remoteLogin: string; prompts: Prompt[]; promptGroups: PromptGroup[] }
// The server owns the command of each built-in or external plugin title tool.
// Settings.titleTool is none or a plugin ID with title support. command is the
// command with the default model and effort. type is set for title tools that accept
// model and effort options.
export interface TitleTool { id: string; name: string; origin?: PluginOrigin; command: string; type?: string; model?: string; effort?: string }
// sample is the message that a title test sends to the title tool.
export interface TitleTools { tools: TitleTool[]; sample: string }
// toolType is empty for Shell. A session that started before SQLite format 34 can have
// the type custom. The launch adds the options of model, effort, and permission to the
// end of command.
export interface Preparation { revision: number; state: string; toolId: string; toolName: string; toolType: string; command: string; model: string; effort: string; permission: string; inputs?: InputValues; chat?: boolean; worktree: boolean; base: string; branch: string }
export interface Worktree { path: string; repository: string; base: string; commit: string; branch: string; state: string }
export interface Run { id: string; status: string }
// One terminal of a session. number counts from 1 in start order. A new terminal has an
// empty run until its process starts.
// toolId is the tool ID of Settings, and empty for Shell. An older run can have no
// recorded ID.
export interface TerminalInfo { number: number; run: string; tool: string; toolId?: string; choices?: { model: string; effort: string; permission: string }; inputs?: InputValues; status: string; started: string; ended: string }
// status is the session status that the server derives. run.status is the stored status
// of the latest run.
// title is the title that the user set, or empty. autoTitle is derived by the server.
// parentId is the top-level session of a sub-session, or empty. forkSource is the source
// session of a fork, or empty. A fork inherits the history of its source up to the fork.
export interface PreparedSession { archived: boolean; pinned: boolean; id: string; projectId: string; parentId?: string; forkSource?: string; title: string; autoTitle?: string; workspace: string; status: string; preparation?: Preparation; worktree?: Worktree; run?: Run }
// bbflow writes the handoff folder before it starts a new terminal in an ended session,
// and before the first terminal of a fork. available means that the prompt can be used
// now: the folder has a README, the latest terminal ended, or the session is the draft of
// a fork. offer means that the view puts the prompt at the top of the message by itself.
export interface Handoff { folder: string; prompt: string; available: boolean; offer: boolean; resume?: string }
export interface RepositoryInfo { available: boolean; root: string; head: string; branch: string; reason: string }

// status is draft, running, idle, or ended.
// more holds the keys of the groups that have more families. A family lists its
// top-level session first, then its sub-sessions in creation order.
export interface SessionPage { sessions: SessionInfo[]; more: string[] }
// parentId is the top-level session of a sub-session, or empty. context marks a
// top-level session that shows only as the parent of listed sub-sessions. pinned marks a
// pinned top-level session.
export interface SessionInfo {
  archived: boolean;
  pinned: boolean;
  parentId: string;
  context?: boolean;
  preparation?: Preparation;
  worktree?: Worktree;
  projectId: string;
  id: string;
  title: string;
  autoTitle: string;
  workspace: string;
  updated: string;
  status: string;
  // The stored status of the latest run: exited, stopped, failed, or interrupted after
  // the end. It is absent for a draft.
  runStatus?: string;
  viewers: number;
}

export interface Draft {
  revision: number;
  text: string;
  attachments: number[];
  pending: boolean;
}
export interface Attachment { id: number; name: string; mediaType: string; size: number; path: string }
// A save reply sets rejected when the server kept a send from another view. The reply
// then holds the latest draft.
export interface ComposerState { draft: Draft; attachments: Attachment[]; rejected?: boolean }
// A sent message is derived from the pending draft revision that the editor saves
// before each send. Confirmed means that the editor got an input receipt. It does not
// mean that the application accepted the message.
export interface SentMessage { revision: number; created: string; text: string; attachments: Attachment[]; confirmed: boolean }
export interface SentPage { messages: SentMessage[]; more: boolean }
// A chat turn is one run of the CLI. Its steps and reply are derived from the recorded
// output. result tells that the CLI printed its result. See protocol.ChatTurn.
export interface ChatStep { kind: 'thinking' | 'text' | 'tool'; text?: string; name?: string; input?: string; output?: string; done?: boolean; error?: boolean; started?: string; ended?: string; durationMs?: number }
export interface ChatTurn { number: number; run: string; status: string; started: string; ended: string; tool: string; toolId: string; toolType?: string; choices?: { model: string; effort: string; permission: string }; message?: SentMessage; native?: string; steps: ChatStep[]; reply: string; result: boolean; replyError?: boolean; denials?: string[]; durationMs?: number; problem?: string; omitted?: number }
export interface ChatTurns { turns: ChatTurn[]; more: boolean }
export type HistoryScope = 'session' | 'project' | 'all';
export interface HistoryFilter { query: string; scope: HistoryScope; session?: string; project?: string; matchCase: boolean; cursor?: HistoryCursor; limit?: number }
// A match in the row log of one terminal. row is the row where the match starts. offset
// and length count characters. text is the matched text. The server checks it in a
// context read, because a row of a live screen can change.
export interface HistoryAnchor { session: string; run: string; row: number; offset: number; length: number; text: string }
// The text around a match. A line break separates two rows of the terminal.
export interface HistoryContext { before: string; match: string; after: string; moreBefore: boolean; moreAfter: boolean }
export interface HistoryHit { anchor: HistoryAnchor; title: string; workspace: string; terminal: number; tool: string; created: string; context: HistoryContext; chat?: boolean }
// The next row to scan. The client sends a cursor back as it got it.
export interface HistoryCursor { run: number; row: number; matched?: boolean }
// preparing tells that the scope has an earlier terminal that the server did not read
// into the row log yet.
export interface HistoryPage { matches: HistoryHit[]; more: boolean; incomplete: boolean; preparing: boolean; cursor?: HistoryCursor }
// Read-only diff and file views. The server resolves the workspace from the session.
// baseline "base" uses the managed worktree commit. "head" uses HEAD. "commit" shows the
// changes from the `from` commit: it uses the first parent of that commit.
export type BaselineKind = 'base' | 'head' | 'commit';
// A "commit" baseline selects the commits from `from` to `to`. Without `to`, the new side
// is the current files.
export interface DiffRequest { baseline?: BaselineKind; from?: string; to?: string; path?: string; oldPath?: string; folders?: string[] }
export interface Baseline { kind: BaselineKind; label: string; commit: string; from?: string; to?: string }
// The start of the "base" baseline. branch names the default branch of a merge base. It
// is empty for the recorded commit of a managed worktree.
export interface Base { commit: string; branch?: string }
// A commit since the base. files counts the files that it changes in the workspace.
export interface Commit { id: string; subject: string; files: number }
// added and removed are -1 when they are unknown. An untracked file has status A.
export interface ChangedFile { path: string; oldPath?: string; status: string; added: number; removed: number; binary?: boolean; untracked?: boolean }
// commits lists the commits since the base, newest first.
export interface WorkspaceChanges { repository: boolean; reason?: string; base?: Base; baseline: Baseline; commits: Commit[]; moreCommits?: boolean; files: ChangedFile[]; truncated: boolean }
export interface WorkspaceFiles { repository: boolean; reason?: string; paths: string[]; truncated: boolean }
// A folder list. An empty path names the workspace folder. `missing` reports that the
// path is not a folder now.
export interface FolderEntry { name: string; kind: 'folder' | 'file' | 'symlink' | 'other'; ignored?: boolean }
export interface WorkspaceFolder { path: string; missing?: boolean; entries: FolderEntry[]; truncated?: boolean }
export interface WorkspaceFolders { folders: WorkspaceFolder[]; ignoreError?: string }
// An image side has its media type and its bytes in base64.
export interface FileSide { state: 'text' | 'missing' | 'binary' | 'image' | 'tooLarge' | 'other'; text?: string; mediaType?: string; data?: string; size: number; symlink?: boolean }
export interface LineChange { oldFrom: number; oldTo: number; newFrom: number; newTo: number }
export interface WorkspaceFile { path: string; baseline: Baseline; old: FileSide; new: FileSide; changes: LineChange[] | null }
type ChangesRequest = { operation: 'workspace-changes'; session: string; diff: DiffRequest };
type FilesRequest = { operation: 'workspace-files'; session: string };
type FoldersRequest = { operation: 'workspace-folders'; session: string; diff: DiffRequest };
type FileRequest = { operation: 'workspace-file'; session: string; diff: DiffRequest };
type OpenRequest = { operation: 'workspace-open'; session: string; diff: DiffRequest };
type RevealRequest = { operation: 'workspace-reveal'; session: string; diff: DiffRequest };
export type DiffRPC = ChangesRequest | FilesRequest | FoldersRequest | FileRequest | OpenRequest | RevealRequest;
type HistorySearchRequest = { operation: 'history-search'; search: HistoryFilter };
type HistoryContextRequest = { operation: 'history-context'; context: { anchor: HistoryAnchor; before: number; after: number } };
type DraftRequest = { operation: 'composer-draft'; session: string; draft?: Draft };
// The server puts the handoff prompt at the top of the draft when it offers the prompt,
// and when revision is still the latest draft revision. The reply is the latest draft.
type HandoffAddRequest = { operation: 'composer-handoff'; session: string; revision: number };
type SentRequest = { operation: 'composer-sent'; session: string; revision?: number };

// limit applies to the families of each listed group. limit times the number of groups
// must be at most 100. offset skips the first families of one group. A group key is a
// project ID, '' for Standalone, or 'pinned' for Pinned. Without offset, the list includes
// session outside its group limit.
type ListRequest = { operation: 'session-list'; limit?: number; groups: string[]; offset?: number; session?: string; archived?: boolean; query?: string };
// Archive of a top-level session also archives its sub-sessions. Restore of a top-level
// session also restores its sub-sessions. Restore of a sub-session also restores its parent.
// members are the sub-sessions that the user confirmed for the archive of a top-level
// session. The server then archives nothing if the family has other sub-sessions.
type ArchiveRequest = { operation: 'session-archive'; session: string; archived: boolean; members?: string[] };
// A pin moves the family of a top-level session to the Pinned group. Archive removes it.
type PinRequest = { operation: 'session-pin'; session: string; pinned: boolean };
// With members, a stop ends these sessions of the family of a top-level session. They can
// include the session itself. Other live sessions of the family continue.
type StopSessionRequest = { operation: 'session-stop'; session: string; members?: string[] };
type ProjectListRequest = { operation: 'project-list' };
type ProjectAddRequest = { operation: 'project-add'; name: string; workspace: string };
type RenameRequest = { operation: 'project-rename'; project: string; name: string } | { operation: 'session-rename'; session: string; name: string };
type ProjectRemoveRequest = { operation: 'project-remove'; project: string };
type SettingsRequest = { operation: 'settings-get' } | { operation: 'settings-save'; settings: Settings };
// The title tool of a test or a change.
type TitleChoice = Pick<Settings, 'titleTool'> & Partial<Pick<Settings, 'titleModel' | 'titleEffort'>>;
// title-test runs a title tool once with the sample message and saves nothing.
type TitleTestRequest = { operation: 'title-test'; settings: TitleChoice };
// title-tool-set saves a title tool after it passes the same test. None has no test.
type TitleToolSetRequest = { operation: 'title-tool-set'; settings: TitleChoice };
type PluginListRequest = { operation: 'plugin-list' };
// plugin is the parsed JSON of a manifest. The server rejects an unknown field.
type PluginCheckRequest = { operation: 'plugin-check'; plugin: unknown };
type PluginAddRequest = { operation: 'plugin-add'; plugin: unknown; enable?: boolean; resetInvalidDefaults?: boolean };
type PluginRemoveRequest = { operation: 'plugin-remove'; pluginId: string };
export type ToolPreviewRequest = { operation: 'tool-preview'; toolType?: string; base?: string; path?: string; titleTool?: string; chat?: boolean; model?: string; effort?: string; permission?: string; inputs?: InputValues };
type TitleToolsRequest = { operation: 'title-tools' };
type ToolModelsRequest = { operation: 'tool-models'; toolType: string; refresh?: boolean };
type ToolCheckRequest = { operation: 'tool-check' };
// tool-usage reuses a check that is less than a minute old, unless refresh is set.
type ToolUsageRequest = { operation: 'tool-usage'; toolType: string; refresh?: boolean };
type InspectRequest = { operation: 'workspace-inspect'; workspace: string };
// The server does what the offer with this version and revision says, then restarts.
// The restart ends all sessions.
type UpdateRequest = { operation: 'update-start'; version: string; revision: number };
// The server checks for a new release at once. The status watch shows the result.
type UpdateCheckRequest = { operation: 'update-check' };
// A parent creates a sub-session draft in the family and project of that session.
type PrepareRequest = { operation: 'project-draft'; project: string } | { operation: 'project-draft'; parent: string };
// The server creates the draft of a fork of the session. The fork is a top-level session
// in the same project.
type ForkRequest = { operation: 'session-fork'; session: string };
type ConfigRequest = { operation: 'session-config'; session: string; preparation?: Pick<Preparation, 'revision' | 'toolId' | 'model' | 'effort' | 'permission' | 'inputs' | 'chat' | 'worktree' | 'base' | 'branch'>; name?: string };
type RemoveWorktreeRequest = { operation: 'worktree-remove'; session: string };
type HandoffRequest = { operation: 'session-handoff'; session: string };
type TerminalsRequest = { operation: 'session-terminals'; session: string };
type ChatTurnsRequest = { operation: 'chat-turns'; session: string; run?: string };
// A chat start and a chat send start a turn and reply after its CLI started. The turn has
// no terminal. message names the draft revision of the message.
type ChatStartRequest = { operation: 'chat-start'; session: string; revision: number; message: number };
type ChatSendRequest = { operation: 'chat-send'; session: string; latestRun: string; tool: string; model: string; effort: string; permission: string; inputs?: InputValues; message: number };
// notice is a warning of the start, such as a base that the server could not fetch.
export interface StartedChat extends PreparedSession { notice?: string }
// shell stops only that shell. Without shell, the request stops the live shell.
type StopSideRequest = { operation: 'side-terminal-stop'; session: string; shell?: string };
type RPCRequest = PluginListRequest | PluginCheckRequest | PluginAddRequest | PluginRemoveRequest | ToolPreviewRequest | ToolCheckRequest | ToolModelsRequest | ToolUsageRequest | UpdateRequest | UpdateCheckRequest | DiffRPC | TitleTestRequest | TitleToolSetRequest | TitleToolsRequest | StopSideRequest | HistorySearchRequest | HistoryContextRequest | HandoffRequest | TerminalsRequest | ChatTurnsRequest | ChatStartRequest | ChatSendRequest | ArchiveRequest | PinRequest | SettingsRequest | InspectRequest | PrepareRequest | ForkRequest | ConfigRequest | RemoveWorktreeRequest | ListRequest | StopSessionRequest | DraftRequest | HandoffAddRequest | SentRequest | ProjectListRequest | ProjectAddRequest | RenameRequest | ProjectRemoveRequest;
export type StreamRequest =
  // message names the draft revision that the startup command passes to the agent.
  | { operation: 'session-start'; session: string; revision: number; message?: number; size: Size }
  // run shows an earlier terminal. Without run, the view shows the latest terminal.
  | { operation: 'session-resume'; session: string; size: Size; run?: string }
  // latestRun is the latest run that this view saw. An empty tool selects Shell. An empty
  // model, effort, or permission selects the default of the CLI.
  // message names the draft revision that the startup command passes to the agent.
  | { operation: 'session-continue'; session: string; latestRun: string; tool: string; model: string; effort: string; permission: string; inputs?: InputValues; size: Size; message?: number }
  // A side terminal is an unrecorded shell in the session workspace. Open starts a shell
  // when none runs. Resume only joins a live shell.
  | { operation: 'side-terminal-open'; session: string; size: Size }
  // shell rejoins only that shell. Without shell, the view joins the live shell.
  | { operation: 'side-terminal-resume'; session: string; size: Size; shell?: string };
// A watch stream stays open. The server pushes its latest state and each later change.
export type WatchRequest = { operation: 'composer-watch'; session: string } | { operation: 'status-watch' };
export type Request = RPCRequest | StreamRequest | WatchRequest;

export type ServerMessage =
  | { type: 'server'; server: ServerInfo }
  // shell identifies a side terminal shell. notice is a warning for the view that
  // started the session, such as a base fetch that failed.
  | { type: 'session'; session: string; active?: boolean; status?: string; shell?: string; notice?: string }
  // A live view gets running or idle after it joins and after each change.
  | { type: 'status'; status: string }
  // The state of the startup steps of the terminal. notice is a sentence for the user.
  | { type: 'startup'; status: 'waiting' | 'done' | 'stopped'; notice?: string }
  | { type: 'frame'; data: Uint8Array; size: Size; revision: number; full?: boolean }
  | { type: 'pong' }
  | { type: 'input-ack'; id: string; error?: string }
  // status is the recorded status of the run: exited, stopped, or failed. run is empty
  // when the terminal failed before its run started.
  | { type: 'exit'; code?: number; status?: string; run?: string; error?: string }
  | { type: 'history-end' }
  | { type: 'draft'; session: string; composer: ComposerState }
  // A status watch gets running or idle for each session that has a live terminal.
  // revision counts session title changes since the server started. pluginsRevision
  // counts plugin changes. release has the release check state of the server.
  | { type: 'statuses'; statuses?: Record<string, string>; revision?: number; pluginsRevision?: number; release?: Release }
  | { type: 'error'; error: string; id?: string };

export type Control =
  | { type: 'input'; data: Uint8Array; id?: string; report?: true }
  | { type: 'resize'; size: Size }
  | { type: 'signal'; signal: number }
  | { type: 'ping' };

interface Handlers {
  message?(message: ServerMessage): void;
  error?(error: Error): void;
  close?(): void;
  // The peer is about to send input of the user: typed keys, a paste, or a message of
  // the message editor. A report is not such input.
  userInput?(): void;
}

// Show the title that the user set. Without it, show the derived title.
export function sessionTitle(session: { title: string; autoTitle?: string }): string {
  return session.title || session.autoTitle || '';
}

export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}


function encodeBytes(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.length; i += 8192) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
  }
  return btoa(binary);
}

// fromServer is true when the server replied with an error, for example a rejected value.
// It is false for a transport failure.
export class ConnectionError extends Error {
  constructor(message: string, readonly retryable = false, readonly fromServer = false) { super(message); }
}

// upload sends a file to the attachments of a session in an HTTP request. The server
// rejects it when it is not the server of the page. An abort stops the transfer. The
// wait allows 1 Mbit/s, 125 bytes in each millisecond.
export async function upload(server: ServerInfo, session: string, file: File, signal: AbortSignal): Promise<Attachment> {
  const stop = new AbortController();
  const abort = () => stop.abort();
  signal.addEventListener('abort', abort, { once: true });
  let late = false;
  const timer = setTimeout(() => { late = true; stop.abort(); }, 12000 + file.size / 125);
  try {
    const response = await fetch(`/upload?${new URLSearchParams({ session, name: file.name })}`, {
      method: 'POST', body: file, signal: stop.signal, headers: { 'Bbflow-Protocol': VERSION, 'Bbflow-Instance': server.instance },
    });
    const text = await response.text();
    if (!response.ok) throw new ConnectionError(text.trim() || response.statusText, false, true);
    return JSON.parse(text) as Attachment;
  } catch (error) {
    if (signal.aborted) throw canceled();
    if (late) throw new ConnectionError('Server response timed out.', true);
    if (error instanceof ConnectionError) throw error;
    throw new ConnectionError('Connection failed. The file was not attached.', true);
  } finally {
    clearTimeout(timer);
    signal.removeEventListener('abort', abort);
  }
}

// A title test runs an agent CLI. The server stops it after 90 seconds, so the browser
// waits a little longer for the reply. See titleTimeout in internal/server/titles.go.
export const titleTestLimit = 100000;
// A model list runs a list command of an agent CLI. The server stops it after 30 seconds,
// so the browser waits a little longer. See ModelListTimeout in internal/plugin/plugin.go.
export const modelListLimit = 35000;
// A usage check stops after 20 seconds. See UsageTimeout in internal/plugin/plugin.go.
export const usageLimit = 25000;
// A chat start can fetch the base and create the worktree before its reply.
export const chatStartLimit = 300000;
// The time that the browser waits for the reply of a request.
export const responseLimit = (request: Request) => {
  if (request.operation === 'title-test' || request.operation === 'title-tool-set') return titleTestLimit;
  if (request.operation === 'tool-models') return modelListLimit;
  if (request.operation === 'tool-usage') return usageLimit;
  if (request.operation === 'chat-start') return chatStartLimit;
  return 12000;
};

// Check the greeting of a connection against the server of the page. Another instance
// of the same directory and port is a restart of the server.
function checkGreeting(server: ServerInfo, message: ServerMessage): void {
  const info = message.type === 'server' ? message.server : undefined;
  if (message.type !== 'server' || !info || info.protocol !== VERSION ||
      info.protocol !== server.protocol || info.instance !== server.instance ||
      info.dataDir !== server.dataDir || info.port !== server.port) {
    if (message.type === 'server' && replaces(server, info)) {
      serverReplaced();
      throw new Error(restartedMessage);
    }
    throw new Error('The server changed or uses a different protocol. Reload this page.');
  }
}

export class Peer {
  readonly socket: View;
  active = false;
  private finished = false;
  private heartbeat: ReturnType<typeof setInterval>;
  private receivedAt = Date.now();
  private greeted = false;
  // True after the first message that follows the greeting.
  private replied = false;
  private timer: ReturnType<typeof setTimeout>;
  private input: { id: string; settle: (error?: string) => void } | undefined;

  constructor(
    server: ServerInfo,
    request: StreamRequest | WatchRequest,
    private readonly handlers: Handlers,
    Socket = transport.View,
    baseUrl = location.origin,
  ) {
    this.socket = new Socket(baseUrl);
    const limit = responseLimit(request);
    this.timer = setTimeout(() => this.fail('Server response timed out.', true), limit);
    this.heartbeat = setInterval(() => {
      if (this.finished) return;
      // The server sends nothing until the first reply. Do not end the wait for it early.
      if (Date.now() - this.receivedAt > (this.replied ? 20000 : Math.max(20000, limit))) this.fail('Connection timed out. Input was not resent.', true);
      else if (this.greeted && this.active) this.send({ type: 'ping' });
    }, 5000);
    this.socket.onmessage = event => {
      if (this.finished) return;
      this.receivedAt = Date.now();
      try {
        const message = event;
        if (!this.greeted) {
          checkGreeting(server, message);
          this.greeted = true;
          this.socket.send({ type: 'request', request, instance: server.instance });
          return;
        }
        clearTimeout(this.timer);
        this.replied = true;
        if (message.type === 'error') {
          this.fail(message.error || 'Request failed.', false, true);
          return;
        }
        // A live session or a watch keeps the connection open with ping.
        if (message.type === 'session') this.active = !!message.active;
        if (message.type === 'draft' || message.type === 'statuses') this.active = true;
        if (message.type === 'input-ack' && message.id === this.input?.id) this.input.settle(message.error);
        if (['exit', 'history-end'].includes(message.type)) {
          this.input?.settle('Input delivery was not confirmed. Check the terminal before submitting again.');
          this.finished = true;
          clearInterval(this.heartbeat);
          this.active = false;
        }
        this.handlers.message?.(message);
      } catch (error) {
        this.fail(errorMessage(error));
      }
    };
    this.socket.onerror = () => this.fail('Connection failed. Input was not resent.', true);
    this.socket.onclose = () => {
      clearTimeout(this.timer);
      this.active = false;
      if (!this.finished) {
        this.fail('Connection lost. Work may still be running. Input was not resent.', true);
      }
      this.handlers.close?.();
    };
  }

  fail(message: string, retryable = false, fromServer = false): void {
    if (this.finished) return;
    this.finished = true;
    clearInterval(this.heartbeat);
    this.active = false;
    clearTimeout(this.timer);
    this.input?.settle('Input delivery was not confirmed. Check the terminal before submitting again.');
    this.handlers.error?.(new ConnectionError(message, retryable, fromServer));
    this.socket.close();
  }

  send(message: Control): boolean {
    if (!this.active || this.socket.readyState !== 1) return false;
    if (this.socket.bufferedAmount > 1024 * 1024) {
      this.fail('Connection is too slow. Some input may have been delivered; reconnect before continuing.');
      return false;
    }
    if (message.type === 'input' && !message.report) this.handlers.userInput?.();
    this.socket.send(message);
    return true;
  }

  // Acknowledge the complete frame only after the parser finishes. This also applies to
  // ended views.
  acknowledgeFrame(revision: number): void {
    if (this.greeted && !this.finished && this.socket.readyState === 1) {
      this.socket.send({ type: 'frame-ack', revision });
    }
  }

  // This receipt confirms a PTY write. It does not confirm application acceptance or
  // completion. Never retry input. A successful write can have a lost receipt.
  writeInput(data: Uint8Array, id: string = crypto.randomUUID()): Promise<void> {
    if (this.input) return Promise.reject(new Error('A submission is already in progress.'));
    return new Promise<void>((resolve, reject) => {
      const timeout = setTimeout(() => this.input?.settle('Input delivery was not confirmed. Check the terminal before submitting again.'), 8000);
      this.input = { id, settle: error => {
        clearTimeout(timeout);
        this.input = undefined;
        if (error) reject(new Error(error)); else resolve();
      } };
      try {
        if (!this.send({ type: 'input', id, data })) this.input?.settle('The terminal is not connected. Input was not sent.');
      } catch (error) { this.input?.settle(errorMessage(error)); }
    });
  }

  close(): void {
    this.input?.settle('Input delivery was not confirmed. Check the terminal before submitting again.');
    this.finished = true;
    clearInterval(this.heartbeat);
    this.active = false;
    clearTimeout(this.timer);
    this.socket.close();
  }
}

export function call(server: ServerInfo, request: PluginListRequest): Promise<PluginList>;
export function call(server: ServerInfo, request: PluginCheckRequest): Promise<PluginCheck>;
export function call(server: ServerInfo, request: PluginAddRequest): Promise<PluginAddResult>;
export function call(server: ServerInfo, request: PluginRemoveRequest): Promise<PluginRemoveResult>;
export function call(server: ServerInfo, request: ToolPreviewRequest, signal?: AbortSignal): Promise<ToolPreview>;
export function call(server: ServerInfo, request: SettingsRequest): Promise<Settings>;
export function call(server: ServerInfo, request: TitleTestRequest, signal?: AbortSignal): Promise<{ title: string }>;
export function call(server: ServerInfo, request: TitleToolSetRequest): Promise<{ settings: Settings; title: string }>;
export function call(server: ServerInfo, request: TitleToolsRequest): Promise<TitleTools>;
export function call(server: ServerInfo, request: ToolModelsRequest): Promise<ToolModels>;
// installed holds the agent types whose CLI is on the PATH of the server.
export function call(server: ServerInfo, request: ToolCheckRequest): Promise<{ installed: Record<string, boolean> | null }>;
export function call(server: ServerInfo, request: ToolUsageRequest): Promise<ToolUsage>;
export function call(server: ServerInfo, request: InspectRequest): Promise<RepositoryInfo>;
export function call(server: ServerInfo, request: UpdateRequest): Promise<{ updating: boolean }>;
export function call(server: ServerInfo, request: UpdateCheckRequest): Promise<{ checking: boolean }>;
export function call(server: ServerInfo, request: PrepareRequest | ForkRequest | ConfigRequest): Promise<PreparedSession>;
export function call(server: ServerInfo, request: RemoveWorktreeRequest): Promise<{ removed: boolean }>;
export function call(server: ServerInfo, request: HandoffRequest): Promise<Handoff>;
export function call(server: ServerInfo, request: TerminalsRequest): Promise<TerminalInfo[]>;
export function call(server: ServerInfo, request: ChatTurnsRequest): Promise<ChatTurns>;
export function call(server: ServerInfo, request: ChatStartRequest | ChatSendRequest): Promise<StartedChat>;
export function call(server: ServerInfo, request: ProjectListRequest): Promise<Project[]>;
export function call(server: ServerInfo, request: ProjectAddRequest): Promise<Project>;
export function call(server: ServerInfo, request: RenameRequest): Promise<{ renamed: boolean }>;
export function call(server: ServerInfo, request: ProjectRemoveRequest): Promise<{ removed: boolean }>;
export function call(server: ServerInfo, request: ArchiveRequest): Promise<{ archived: boolean }>;
export function call(server: ServerInfo, request: PinRequest): Promise<{ pinned: boolean }>;
export function call(server: ServerInfo, request: ListRequest): Promise<SessionPage>;
export function call(server: ServerInfo, request: StopSessionRequest | StopSideRequest): Promise<{ stopped: boolean }>;
export function call(server: ServerInfo, request: DraftRequest): Promise<ComposerState>;
export function call(server: ServerInfo, request: HandoffAddRequest): Promise<ComposerState>;
export function call(server: ServerInfo, request: SentRequest): Promise<SentPage>;
export function call(server: ServerInfo, request: HistorySearchRequest, signal?: AbortSignal): Promise<HistoryPage>;
export function call(server: ServerInfo, request: HistoryContextRequest, signal?: AbortSignal): Promise<HistoryContext>;
export function call(server: ServerInfo, request: ChangesRequest, signal?: AbortSignal): Promise<WorkspaceChanges>;
export function call(server: ServerInfo, request: FilesRequest, signal?: AbortSignal): Promise<WorkspaceFiles>;
export function call(server: ServerInfo, request: FoldersRequest, signal?: AbortSignal): Promise<WorkspaceFolders>;
export function call(server: ServerInfo, request: FileRequest, signal?: AbortSignal): Promise<WorkspaceFile>;
export function call(server: ServerInfo, request: OpenRequest): Promise<{ opened: boolean }>;
export function call(server: ServerInfo, request: RevealRequest): Promise<{ revealed: boolean }>;
export function call(server: ServerInfo, request: RPCRequest, signal?: AbortSignal): Promise<unknown> {
  return transport.unary(server, request, signal);
}

const canceled = () => new DOMException('Request canceled.', 'AbortError');

function client(baseUrl: string) {
  return createClient(WorkspaceService, createConnectTransport({
    baseUrl, useBinaryFormat: true,
    fetch: (url, init) => fetch(url, { ...init, redirect: 'error' }),
  }));
}

// The UI uses numbers for revisions and offsets. Reject an unsafe conversion
// instead of acknowledging the wrong revision.
function plain(value: unknown): unknown {
  if (typeof value === 'bigint') {
    const n = Number(value);
    if (!Number.isSafeInteger(n)) throw new Error('The server returned an unsafe integer.');
    return n;
  }
  if (value instanceof Uint8Array) return encodeBytes(value);
  if (Array.isArray(value)) return value.map(plain);
  if (!value || typeof value !== 'object') return value;
  return Object.fromEntries(Object.entries(value)
    .filter(([key, item]) => key !== '$typeName' && key !== '$unknown' && item !== undefined)
    .map(([key, item]) => [key, plain(item)]));
}

async function unary(server: ServerInfo, request: RPCRequest, signal?: AbortSignal): Promise<unknown> {
  if (signal?.aborted) throw canceled();
  const rpc = client(location.origin);
  const options = {
    headers: { 'Bbflow-Protocol': VERSION, 'Bbflow-Instance': server.instance },
    timeoutMs: responseLimit(request), ...(signal && { signal }),
  };
  try {
    const result = await dispatch(rpc, request, options);
    return plain(result);
  } catch (error) {
    if (signal?.aborted) throw canceled();
    if (error instanceof ConnectError) {
      if (error.code === Code.InvalidArgument) throw new ConnectionError(error.rawMessage, false, true);
      if (error.code === Code.DeadlineExceeded) throw new ConnectionError('Server response timed out.', true);
      if (error.code === Code.Aborted || error.code === Code.FailedPrecondition) {
        const response = await fetch('/client-config', { redirect: 'error', cache: 'no-store' });
        if (response.ok) checkGreeting(server, { type: 'server', server: await response.json() });
      }
      throw new ConnectionError(error.rawMessage || 'Connection failed.', true);
    }
    throw error;
  }
}

async function dispatch(rpc: ReturnType<typeof client>, request: RPCRequest, options: CallOptions) {
  switch (request.operation) {
    case 'update-check': return rpc.updateCheck({}, options);
    case 'update-start': return rpc.updateStart({ ...request, revision: BigInt(request.revision ?? 0) }, options);
    case 'project-list': return (await rpc.projectList({}, options)).projects;
    case 'project-add': return rpc.projectAdd(request, options);
    case 'project-rename': return rpc.projectRename(request, options);
    case 'project-remove': return rpc.projectRemove(request, options);
    case 'workspace-inspect': return rpc.workspaceInspect(request, options);
    case 'project-draft': return rpc.projectDraft(request, options);
    case 'session-fork': return rpc.sessionFork(request, options);
    case 'session-config': {
      const { preparation, ...fields } = request;
      if (!preparation) return rpc.sessionConfig(fields, options);
      return rpc.sessionConfig({ ...fields, preparation: { ...preparation, revision: BigInt(preparation.revision) } }, options);
    }
    case 'session-list': return rpc.sessionList(request, options);
    case 'session-rename': return rpc.sessionRename(request, options);
    case 'session-archive': return rpc.sessionArchive(request, options);
    case 'session-pin': return rpc.sessionPin(request, options);
    case 'session-stop': return rpc.sessionStop({ session: request.session, ...(request.members && { members: { ids: request.members } }) }, options);
    case 'side-terminal-stop': return rpc.sideTerminalStop(request, options);
    case 'session-terminals': return (await rpc.sessionTerminals(request, options)).terminals;
    case 'session-handoff': return rpc.sessionHandoff(request, options);
    case 'worktree-remove': return rpc.worktreeRemove(request, options);
    case 'chat-start': return rpc.chatStart({ ...request, revision: BigInt(request.revision ?? 0), message: BigInt(request.message ?? 0) }, options);
    case 'chat-send': return rpc.chatSend({ ...request, message: BigInt(request.message ?? 0) }, options);
    case 'chat-turns': return rpc.chatTurns(request, options);
    case 'history-search': {
      const { cursor, ...search } = request.search;
      if (!cursor) return rpc.historySearch({ search }, options);
      return rpc.historySearch({ search: { ...search, cursor: { ...cursor, run: BigInt(cursor.run), row: BigInt(cursor.row) } } }, options);
    }
    case 'history-context': {
      const { anchor, ...context } = request.context;
      return rpc.historyContext({ context: { ...context, anchor: { ...anchor, row: BigInt(anchor.row) } } }, options);
    }
    case 'workspace-changes': return rpc.workspaceChanges(request, options);
    case 'workspace-files': return rpc.workspaceFiles(request, options);
    case 'workspace-folders': return rpc.workspaceFolders(request, options);
    case 'workspace-file': {
      const file = await rpc.workspaceFile(request, options);
      return { ...file, changes: file.hasChanges ? file.changes : null };
    }
    case 'workspace-open': return rpc.workspaceOpen(request, options);
    case 'workspace-reveal': return rpc.workspaceReveal(request, options);
    case 'composer-draft': {
      const { session, draft } = request;
      if (!draft) return rpc.composerDraft({ session }, options);
      return rpc.composerDraft({ session, draft: { ...draft, revision: BigInt(draft.revision), attachments: draft.attachments.map(BigInt) } }, options);
    }
    case 'composer-handoff': return rpc.composerHandoff({ ...request, revision: BigInt(request.revision ?? 0) }, options);
    case 'composer-sent': return rpc.composerSent({ ...request, revision: BigInt(request.revision ?? 0) }, options);
    case 'settings-get': return rpc.settingsGet({}, options);
    case 'settings-save': return rpc.settingsSave({ settings: { ...request.settings, revision: BigInt(request.settings.revision) } }, options);
    case 'plugin-list': return rpc.pluginList({}, options);
    case 'plugin-check': return rpc.pluginCheck({ ...request, plugin: new TextEncoder().encode(JSON.stringify(request.plugin)) }, options);
    case 'plugin-add': return rpc.pluginAdd({ ...request, plugin: new TextEncoder().encode(JSON.stringify(request.plugin)) }, options);
    case 'plugin-remove': return rpc.pluginRemove(request, options);
    case 'tool-preview': return rpc.toolPreview(request, options);
    case 'tool-check': return rpc.toolCheck({}, options);
    case 'tool-models': return rpc.toolModels(request, options);
    case 'tool-usage': return rpc.toolUsage(request, options);
    case 'title-tools': return rpc.titleTools({}, options);
    case 'title-test': return rpc.titleTest(request, options);
    case 'title-tool-set': return rpc.titleToolSet(request, options);
  }
}

type Outgoing = Control | { type: 'frame-ack'; revision: number }
  | { type: 'request'; request: StreamRequest | WatchRequest; instance: string };

function control(message: Outgoing): MessageInitShape<typeof ControlSchema> {
  switch (message.type) {
    case 'frame-ack': return { body: { case: 'frameAck', value: BigInt(message.revision) } };
    case 'ping': return { body: { case: 'ping', value: {} } };
    case 'input': return { body: { case: 'input', value: message } };
    case 'resize': return { body: { case: 'resize', value: message.size } };
    case 'signal': return { body: { case: 'signal', value: message.signal } };
    case 'request': {
      const r = message.request;
      const identity = { protocol: VERSION, instance: message.instance };
      switch (r.operation) {
        case 'session-start': return { ...identity, body: { case: 'sessionStart', value: { ...r, revision: BigInt(r.revision), message: BigInt(r.message ?? 0) } } };
        case 'session-resume': return { ...identity, body: { case: 'sessionResume', value: r } };
        case 'session-continue': return { ...identity, body: { case: 'sessionContinue', value: { ...r, message: BigInt(r.message ?? 0) } } };
        case 'side-terminal-open': return { ...identity, body: { case: 'sideTerminalOpen', value: r } };
        case 'side-terminal-resume': return { ...identity, body: { case: 'sideTerminalResume', value: r } };
        case 'status-watch': return { ...identity, body: { case: 'statusWatch', value: {} } };
        case 'composer-watch': return { ...identity, body: { case: 'composerWatch', value: r } };
      }
    }
  }
}

function eventMessage({ body }: ViewEvent): ServerMessage {
  switch (body.case) {
    case 'server': return { type: 'server', server: plain(body.value) as ServerInfo };
    case 'error': return { type: 'error', error: body.value };
    case 'status': return { type: 'status', status: body.value };
    case 'pong': return { type: 'pong' };
    case 'frame': {
      const { size, revision, data, full } = body.value;
      if (!size) throw new Error('Missing frame size.');
      return { type: 'frame', size, revision: Number(revision), data, full };
    }
    case 'historyEnd': return { type: 'history-end' };
    case undefined: throw new Error('Missing view event.');
    default: return { type: body.case === 'inputAck' ? 'input-ack' : body.case, ...plain(body.value) as object } as ServerMessage;
  }
}

class View {
  private readonly abort = new AbortController();
  private readonly input = new TransformStream<MessageInitShape<typeof ControlSchema>>();
  private readonly writer = this.input.writable.getWriter();
  bufferedAmount = 0;
  readyState = 1;
  onmessage?: (event: ServerMessage) => void;
  onerror?: () => void;
  onclose?: () => void;

  constructor(baseUrl: string) {
    void this.read(baseUrl);
  }

  private async read(baseUrl: string) {
    const signal = this.abort.signal;
    try {
      // Connect also asks for the iterator during cancellation. Reuse the
      // reader so that cleanup never tries to lock the stream a second time.
      const controls = this.input.readable.values();
      for await (const event of client(baseUrl).view(controls, { signal })) {
        this.onmessage?.(eventMessage(event));
      }
    } catch {
      if (!signal.aborted) this.onerror?.();
    } finally {
      this.close();
      this.onclose?.();
    }
  }

  send(message: Outgoing) {
    const bytes = message.type === 'input' ? message.data.length : 1;
    this.bufferedAmount += bytes;
    this.writer.write(control(message)).catch(() => {
      if (!this.abort.signal.aborted) this.onerror?.();
    }).finally(() => { this.bufferedAmount -= bytes; });
  }

  close() {
    if (this.readyState === 3) return;
    this.readyState = 3;
    this.abort.abort();
    void this.writer.abort().catch(() => {});
  }
}

export const transport = { unary, View };
