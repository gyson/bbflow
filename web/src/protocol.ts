import { replaces, restartedMessage, serverReplaced } from './restart.js';

// The browser and Go CLI use the same protocol. A stream uses a connection of its own.
// The other calls of a page share one connection. See SharedCalls.
export const VERSION = 'bbflow/68';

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
  | { type: 'frame'; data?: string; size: Size; revision: number; full?: boolean }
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
  // id names the call of a reply on the shared connection.
  | { type: 'result'; result: unknown; id?: string }
  | { type: 'error'; error: string; id?: string };

export type Control =
  | { type: 'input'; data: string; id?: string; report?: true }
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

type Socket = Pick<WebSocket, 'readyState' | 'bufferedAmount' | 'onmessage' | 'onerror' | 'onclose' | 'send' | 'close'>;
type SocketConstructor = new (url: string) => Socket;

// Show the title that the user set. Without it, show the derived title.
export function sessionTitle(session: { title: string; autoTitle?: string }): string {
  return session.title || session.autoTitle || '';
}

export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}


export function decodeBytes(data = ''): Uint8Array {
  return Uint8Array.from(atob(data), char => char.charCodeAt(0));
}

export function encodeBytes(bytes: Uint8Array): string {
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

// An HTTPS page cannot open ws://. Remote access through an HTTPS proxy uses wss://.
function socketURL(host: string): string {
  return `${globalThis.location?.protocol === 'https:' ? 'wss' : 'ws'}://${host}/ws`;
}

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
  readonly socket: Socket;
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
    request: Request,
    private readonly handlers: Handlers,
    Socket: SocketConstructor = WebSocket,
    host = location.host,
  ) {
    this.socket = new Socket(socketURL(host));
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
        const message = JSON.parse(event.data) as ServerMessage;
        if (!this.greeted) {
          checkGreeting(server, message);
          this.greeted = true;
          this.socket.send(JSON.stringify({ type: 'request', request: { ...request, protocol: VERSION } }));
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
        if (['exit', 'history-end', 'result'].includes(message.type)) {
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
    this.socket.send(JSON.stringify(message));
    return true;
  }

  // Acknowledge the complete frame only after the parser finishes. This also applies to
  // ended views.
  acknowledgeFrame(revision: number): void {
    if (this.greeted && !this.finished && this.socket.readyState === 1) {
      this.socket.send(JSON.stringify({ type: 'frame-ack', revision }));
    }
  }

  // This receipt confirms a PTY write. It does not confirm application acceptance or
  // completion. Never retry input. A successful write can have a lost receipt.
  writeInput(data: string, id: string = crypto.randomUUID()): Promise<void> {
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
  if (ownConnection.has(request.operation)) return separateCall(server, request, signal);
  if (!shared || !sameServer(shared.server, server)) {
    shared?.close();
    shared = new SharedCalls(server);
  }
  return shared.call(request, signal);
}

// A file view and the turns of a chat carry a large message. On the shared connection,
// such a message would delay the replies of the other calls. Thus each uses a connection
// of its own.
const ownConnection = new Set<string>(['workspace-file', 'chat-turns']);

let shared: SharedCalls | undefined;

const sameServer = (a: ServerInfo, b: ServerInfo) =>
  a.protocol === b.protocol && a.instance === b.instance && a.dataDir === b.dataDir && a.port === b.port;

const canceled = () => new DOMException('Request canceled.', 'AbortError');

function separateCall(server: ServerInfo, request: RPCRequest, signal?: AbortSignal): Promise<unknown> {
  if (signal?.aborted) return Promise.reject(canceled());
  return new Promise<unknown>((resolve, reject) => {
    const cleanup = () => signal?.removeEventListener('abort', abort);
    const peer = new Peer(server, request, {
      message(message) {
        if (message.type === 'result') {
          cleanup();
          resolve(message.result);
          peer.close();
        }
      },
      error(error) { cleanup(); reject(error); },
    });
    const abort = () => {
      cleanup();
      peer.close();
      reject(canceled());
    };
    signal?.addEventListener('abort', abort, { once: true });
  });
}

// The time that a tab waits for a message from the server, after it sends a call or a
// ping. Without a message, the shared connection counts as lost. The server answers each
// ping at once, and the tab sends one every five seconds while calls wait. The limit is
// below the response limit of a call, so a silent connection ends before the calls on it
// time out one by one.
export const quietLimit = 10000;

interface PendingCall { resolve(result: unknown): void; reject(error: Error): void; done(): void }

// SharedCalls sends the calls of a page on one connection. A browser delays each new
// connection while other connections to the same server open. Thus a burst of calls on
// connections of their own can wait for seconds. Each call has an ID, a number larger
// than the ID of the call before it, and its reply has the same ID. The server runs the
// calls at the same time. A lost connection fails each pending call, and the calls are
// not sent again. The next call opens a new connection.
export class SharedCalls {
  private socket: Socket | null = null;
  private greeted = false;
  // The requests that wait for the greeting.
  private waiting: { id: string; text: string }[] = [];
  private readonly pending = new Map<string, PendingCall>();
  private ids = 0;
  private heartbeat: ReturnType<typeof setInterval> | undefined;
  // Runs while the tab waits for a message from the server. Any message stops it.
  private quiet: ReturnType<typeof setTimeout> | undefined;
  // True from a ping to the next message from the server.
  private pinged = false;

  constructor(readonly server: ServerInfo, private readonly Socket?: SocketConstructor, private readonly host?: string) {}

  call(request: RPCRequest, signal?: AbortSignal): Promise<unknown> {
    if (signal?.aborted) return Promise.reject(canceled());
    return new Promise<unknown>((resolve, reject) => {
      const id = String(++this.ids);
      const abort = () => this.cancel(id, canceled());
      const timer = setTimeout(() => this.cancel(id, new ConnectionError('Server response timed out.', true)), responseLimit(request));
      signal?.addEventListener('abort', abort, { once: true });
      if (!this.pending.size) this.heartbeat = setInterval(() => this.beat(), 5000);
      this.pending.set(id, { resolve, reject, done: () => { clearTimeout(timer); signal?.removeEventListener('abort', abort); } });
      const text = JSON.stringify({ type: 'request', id, request });
      if (this.socket && this.greeted) this.socket.send(text);
      else {
        this.waiting.push({ id, text });
        if (!this.socket) this.open();
      }
      this.expect();
    });
  }

  // close ends the connection. Its pending calls fail.
  close(): void {
    this.fail(new ConnectionError('The connection closed. Work may still be running.', true));
  }

  private open(): void {
    const socket = this.socket = new (this.Socket ?? WebSocket)(socketURL(this.host ?? location.host));
    this.greeted = false;
    socket.onmessage = event => {
      if (socket !== this.socket) return;
      clearTimeout(this.quiet);
      this.quiet = undefined;
      this.pinged = false;
      let message: ServerMessage;
      try {
        message = JSON.parse(event.data) as ServerMessage;
        if (!this.greeted) checkGreeting(this.server, message);
      } catch (error) {
        this.fail(new ConnectionError(errorMessage(error)));
        return;
      }
      if (!this.greeted) {
        this.greeted = true;
        socket.send(JSON.stringify({ type: 'request', request: { operation: 'calls', protocol: VERSION } }));
        for (const { text } of this.waiting.splice(0)) socket.send(text);
        if (this.pending.size) this.expect();
        return;
      }
      if (message.type !== 'result' && message.type !== 'error') return;
      // An error without an ID ends the connection, for example a rejected protocol.
      if (!message.id) {
        this.fail(new ConnectionError(message.type === 'error' ? message.error : 'The server sent a reply without a call.', false, true));
        return;
      }
      // A canceled call can still get its reply.
      const call = this.pending.get(message.id);
      if (!call) return;
      this.settled(message.id, call);
      if (message.type === 'result') call.resolve(message.result);
      else call.reject(new ConnectionError(message.error || 'Request failed.', false, true));
    };
    socket.onerror = () => { if (socket === this.socket) this.fail(new ConnectionError('Connection failed.', true)); };
    socket.onclose = () => { if (socket === this.socket) this.fail(new ConnectionError('Connection lost. Work may still be running.', true)); };
  }

  // Stop the wait for one call. The server stops a read when it gets the cancel. A
  // request that waits for the greeting is not sent.
  private cancel(id: string, error: Error): void {
    const call = this.pending.get(id);
    if (!call) return;
    this.settled(id, call);
    call.reject(error);
    if (this.socket && this.greeted) this.socket.send(JSON.stringify({ type: 'cancel', id }));
    else this.waiting = this.waiting.filter(item => item.id !== id);
  }

  // While calls wait, ping the server every five seconds. A slow call thus keeps a
  // responsive connection.
  private beat(): void {
    if (!this.socket || !this.greeted) return;
    this.socket.send(JSON.stringify({ type: 'ping' }));
    this.pinged = true;
    this.expect();
  }

  // Wait for a message from the server. Without one within the quiet limit, the
  // connection counts as lost, and the next call opens a new one.
  private expect(): void {
    this.quiet ??= setTimeout(() => this.fail(new ConnectionError('Connection timed out. Work may still be running.', true)), quietLimit);
  }

  // A canceled read sends no reply, but each ping gets one. Thus the tab expects no
  // message when no call waits and no ping waits for its answer.
  private settled(id: string, call: PendingCall): void {
    this.pending.delete(id);
    call.done();
    if (this.pending.size) return;
    clearInterval(this.heartbeat);
    if (this.pinged) return;
    clearTimeout(this.quiet);
    this.quiet = undefined;
  }

  // End the connection, and fail each pending call.
  private fail(error: Error): void {
    const socket = this.socket;
    this.socket = null;
    this.greeted = false;
    this.waiting = [];
    clearTimeout(this.quiet);
    this.quiet = undefined;
    this.pinged = false;
    socket?.close();
    const calls = [...this.pending];
    for (const [id, call] of calls) {
      this.settled(id, call);
      call.reject(error);
    }
  }
}
