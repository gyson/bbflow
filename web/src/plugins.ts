import { call } from './protocol.js';
import type { PluginDescriptor, PluginList, ServerInfo, ToolPreview } from './protocol.js';

// Client-side plugin descriptor cache keyed by (server.instance, pluginsRevision).
// Descriptors describe what each active built-in and external CLI plugin supports so the
// web UI never hardcodes CLI names or builds shell commands.
let cachedInstance = '';
let cachedRevision = -1;
let knownRevision = 0;
let descriptors = new Map<string, PluginDescriptor>();
let ordered: PluginDescriptor[] = [];
let inflight: { instance: string; revision: number; promise: Promise<PluginDescriptor[]> } | null = null;
const listeners = new Set<() => void>();

export function hasSession(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.hasSession;
}

export function hasModels(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.models;
}

export function hasDynamicModels(plugin: PluginDescriptor | undefined): boolean {
  return plugin?.models?.source === 'command';
}

export function hasEfforts(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.models?.effort;
}

export function hasPermissions(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.permissions?.length;
}

export function hasFirstMessage(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.firstMessage;
}

export function hasUsage(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.hasUsage;
}

export function hasTitle(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.hasTitle;
}

export function titleUsesPath(plugin: PluginDescriptor | undefined): boolean {
  return !!plugin?.titleUsesPath;
}

export function getPlugin(id: string): PluginDescriptor | undefined {
  return descriptors.get(id);
}

export function allPlugins(): PluginDescriptor[] {
  return ordered;
}

export function currentPluginsRevision(): number {
  return knownRevision;
}

// setPlugins installs a known list of plugin descriptors (used after plugin-list replies
// and by unit tests).
export function setPlugins(plugins: readonly PluginDescriptor[], revision = 0, instance = ''): void {
  ordered = [...plugins];
  descriptors = new Map(plugins.map(plugin => [plugin.id, plugin]));
  cachedInstance = instance;
  cachedRevision = revision;
  knownRevision = revision;
  inflight = null;
}

// onPluginsChanged registers a listener that runs when pluginsRevision advances and
// descriptors refresh. Returns an unsubscribe function.
export function onPluginsChanged(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

function notifyPluginsChanged(): void {
  for (const listener of listeners) listener();
}

// loadPlugins fetches plugin-list from the server unless the descriptors for this server
// instance and knownRevision are already cached.
export async function loadPlugins(server: ServerInfo, send: typeof call = call, force = false): Promise<PluginDescriptor[]> {
  if (!force && cachedInstance === server.instance && cachedRevision === knownRevision && descriptors.size > 0) {
    return ordered;
  }
  if (!force && inflight && inflight.instance === server.instance && inflight.revision === knownRevision) {
    return inflight.promise;
  }
  const targetRevision = knownRevision;
  const promise = send(server, { operation: 'plugin-list' }).then((reply: PluginList) => {
    // Discard a reply that finished after a newer server instance or revision took over.
    if (cachedInstance && cachedInstance !== server.instance && cachedRevision > reply.revision) return ordered;
    if (reply.revision < knownRevision && cachedInstance === server.instance) return ordered;
    ordered = [...(reply.plugins ?? [])];
    descriptors = new Map(ordered.map(plugin => [plugin.id, plugin]));
    cachedInstance = server.instance;
    cachedRevision = reply.revision;
    knownRevision = Math.max(knownRevision, reply.revision);
    return ordered;
  }).finally(() => {
    if (inflight?.promise === promise) inflight = null;
  });
  inflight = { instance: server.instance, revision: targetRevision, promise };
  return promise;
}

// applyPluginsRevision updates the client's known plugin revision when status-watch
// publishes a change, refreshes plugin descriptors, and notifies open pickers and views.
export async function applyPluginsRevision(server: ServerInfo, revision: number, send: typeof call = call): Promise<boolean> {
  if (cachedInstance === server.instance && revision <= knownRevision) return false;
  if (cachedInstance !== server.instance) {
    cachedInstance = server.instance;
    cachedRevision = -1;
  }
  knownRevision = revision;
  inflight = null;
  // Notify immediately so model caches drop stale entries and ignore in-flight replies.
  notifyPluginsChanged();
  try {
    await loadPlugins(server, send, true);
  } catch {
    return true;
  }
  notifyPluginsChanged();
  return true;
}

// pathUsesDescription returns the help text for the CLI path field of a plugin tool.
export function pathUsesDescription(plugin: PluginDescriptor): string {
  const uses: string[] = ['sessions'];
  if (hasDynamicModels(plugin)) uses.push('the model list');
  uses.push('the check for the CLI');
  if (titleUsesPath(plugin)) uses.push('automatic titles');
  if (hasUsage(plugin)) uses.push('the usage check');
  const joined = uses.length === 2
    ? `${uses[0]} and ${uses[1]}`
    : `${uses.slice(0, -1).join(', ')}, and ${uses[uses.length - 1]}`;
  const defaultSource = plugin.program.includes('/')
    ? `Leave it empty to run ${plugin.program}.`
    : `Leave it empty to run ${plugin.program} from the PATH of the server.`;
  return `${defaultSource} bbflow runs this program for ${joined}.`;
}

export type PreviewRequest = {
  toolType?: string;
  base?: string;
  path?: string;
  titleTool?: string;
  model?: string;
  effort?: string;
  permission?: string;
};

// PreviewRequester requests exact command previews from the server's tool-preview RPC.
// It debounces text typing while running immediately for dropdown changes, and drops any
// out-of-order reply from an earlier request.
export class PreviewRequester {
  private token = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(private readonly send: typeof call = call) {}

  cancel(): void {
    this.token++;
    clearTimeout(this.timer);
    this.timer = undefined;
  }

  request(
    server: ServerInfo | null,
    params: PreviewRequest,
    onResult: (preview: ToolPreview) => void,
    debounceMs = 0,
  ): void {
    const token = ++this.token;
    clearTimeout(this.timer);
    this.timer = undefined;
    if (!server) return;
    const run = () => {
      void this.send(server, { operation: 'tool-preview', ...params }).then(
        preview => { if (token === this.token) onResult(preview); },
        () => { /* Keep the previous preview if disconnected or canceled. */ },
      );
    };
    if (debounceMs > 0) this.timer = setTimeout(run, debounceMs);
    else run();
  }
}
