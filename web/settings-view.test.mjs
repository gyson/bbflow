import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SettingsView } from './dist/settings.js';
import { forgetModelLists } from './dist/model-choice.js';
import { allPlugins, applyPluginsRevision, setPlugins } from './dist/plugins.js';
import { ConnectionError } from './dist/protocol.js';

const fixturePlugins = [
  {
    id: 'codex', name: 'Codex', origin: 'builtin', program: 'codex', hasSession: true,
    models: { source: 'command', effort: { style: 'separate', defaultChoices: ['low', 'medium', 'high', 'xhigh', 'max'] } },
    permissions: [
      { value: 'ask', label: 'Ask for approval' },
      { value: 'approve-for-me', label: 'Approve for me' },
      { value: 'read-only', label: 'Read Only' },
      { value: 'full-access', label: 'Full Access' },
    ],
    firstMessage: true, hasUsage: true, hasTitle: true, titleUsesPath: true,
  },
  {
    id: 'claude', name: 'Claude Code', origin: 'builtin', program: 'claude', hasSession: true,
    models: { source: 'static', effort: { style: 'separate', defaultChoices: ['low', 'medium', 'high', 'xhigh', 'max'] } },
    permissions: [
      { value: 'manual', label: 'Manual' },
      { value: 'accept-edits', label: 'Accept edits' },
      { value: 'plan', label: 'Plan' },
      { value: 'auto', label: 'Auto' },
      { value: 'dont-ask', label: "Don't Ask" },
      { value: 'bypass-permissions', label: 'Bypass Permissions' },
    ],
    firstMessage: true, hasUsage: true, hasTitle: true, titleUsesPath: true,
  },
  {
    id: 'agy', name: 'Antigravity', origin: 'builtin', program: 'agy', hasSession: true,
    models: { source: 'command', effort: { style: 'model-suffix' } },
    permissions: [
      { value: 'accept-edits', label: 'Accept edits' },
      { value: 'auto', label: 'Auto' },
      { value: 'plan', label: 'Plan' },
      { value: 'skip-permissions', label: 'Skip permissions' },
    ],
    firstMessage: true, hasUsage: true,
  },
  {
    id: 'apple', name: 'Apple Foundation Models', origin: 'builtin', program: '/usr/bin/fm',
    hasSession: false, hasTitle: true, titleUsesPath: false,
  },
  {
    id: 'acme/demo', name: 'Acme Demo', origin: 'external', program: 'acme-demo', hasSession: true,
    models: { source: 'command' },
    permissions: [{ value: 'safe', label: 'Safe' }],
    firstMessage: true,
  },
  { id: 'acme/local', name: 'Acme Local', origin: 'external', program: '/opt/acme/local', hasSession: true },
  { id: 'acme/steps', name: 'Acme Steps', origin: 'external', program: 'acme-steps', hasSession: true, firstMessage: true, startupSteps: true, messageStep: true },
];

function previewReply(req) {
  if (req.titleTool === 'codex' && req.model === 'rejected') return { command: 'codex exec', error: 'Codex has no model "rejected"' };
  if (req.titleTool === 'codex') {
    const parts = ['codex exec'];
    if (req.model) parts.push(`--model ${req.model}`);
    if (req.effort) parts.push(`-c model_reasoning_effort=${req.effort}`);
    parts.push('-');
    return { command: parts.join(' ') };
  }
  const plugin = fixturePlugins.find(p => p.id === req.toolType);
  const prog = req.path || plugin?.program || req.toolType;
  const parts = [req.base || (req.toolType === 'codex' ? `${prog} --no-alt-screen` : prog)];
  if (req.model) parts.push(`--model ${req.model}`);
  if (req.effort) parts.push(req.toolType === 'codex' ? `-c model_reasoning_effort=${req.effort}` : `--effort ${req.effort}`);
  if (req.permission === 'approve-for-me') parts.push('--approve-for-me');
  if (req.permission === 'safe') parts.push('--safe');
  return { command: parts.join(' ') };
}

// A small fake DOM. It has only the parts that the Settings view uses.
class Node {
  hidden = false;
  disabled = false;
  classList = { names: new Set(), toggle(name, on) { if (on) this.names.add(name); else this.names.delete(name); }, contains(name) { return this.names.has(name); } };
  value = '';
  checked = false;
  open = false;
  className = '';
  dataset = {};
  children = [];
  parent = null;
  attributes = new Map();
  text = '';
  constructor(tag = 'div') { this.tag = tag; }
  set textContent(text) { this.text = String(text); this.children = []; }
  get textContent() { return this.text + this.children.map(child => child.textContent).join(''); }
  append(...nodes) { for (const node of nodes) { node.parent = this; this.children.push(node); } }
  replaceChildren(...nodes) { this.text = ''; this.children = []; this.append(...nodes); }
  remove() {
    if (this.parent) this.parent.children = this.parent.children.filter(child => child !== this);
    this.parent = null;
  }
  before(...nodes) {
    this.parent.children.splice(this.parent.children.indexOf(this), 0, ...nodes);
    for (const node of nodes) node.parent = this.parent;
  }
  contains(node) {
    for (; node; node = node.parent) if (node === this) return true;
    return false;
  }
  // The view asks only for the tool row or the prompt row of a focused button.
  closest(selector) {
    const key = selector === '[data-prompt-id]' ? 'promptId' : 'toolId';
    for (let node = this; node; node = node.parent) if (node.dataset[key]) return node;
    return null;
  }
  scrollIntoView() {}
  querySelectorAll() { return []; }
  find(id) {
    if (this.id === id) return this;
    for (const child of this.children) {
      const found = child.find(id);
      if (found) return found;
    }
    return null;
  }
  setAttribute(key, value) { this.attributes.set(key, value); }
  getAttribute(key) { return this.attributes.get(key) ?? null; }
  focus() { document.activeElement = this; }
  // A form clears its fields.
  reset() {
    for (const child of this.children) {
      child.value = '';
      child.reset();
    }
  }
  showModal() { this.open = true; }
  close() { this.open = false; }
}

const ids = ['settings-view', 'settings-form', 'settings-appearance', 'settings-tool', 'settings-worktree', 'settings-base',
  'settings-update-check', 'settings-port-form', 'settings-port', 'settings-port-error', 'settings-port-status',
  'settings-remote-switch', 'settings-remote-host', 'settings-remote-host-error', 'settings-remote-login', 'settings-remote-login-error', 'settings-remote-error',
  'settings-remote-status',
  'settings-error', 'settings-status', 'settings-scroll', 'settings-cat-sessions', 'settings-cat-prompts', 'settings-cat-general', 'settings-cat-server',
  'settings-pane-sessions', 'settings-pane-prompts', 'settings-pane-general', 'settings-pane-server', 'session-defaults', 'session-defaults-title',
  'settings-tools', 'tool-error', 'tool-add', 'tool-editor-dialog', 'tool-editor', 'tool-close',
  'tool-plugin-actions', 'tool-manifest', 'tool-plugin-remove', 'plugin-editor', 'plugin-json',
  'plugin-open', 'plugin-file', 'plugin-preview', 'plugin-reset-reason', 'plugin-reset-field', 'plugin-reset', 'plugin-enable-field', 'plugin-enable',
  'plugin-editor-error', 'plugin-cancel', 'plugin-submit', 'tool-remove-titles',
  'title-panel', 'title-notes', 'title-note-codex', 'title-note-pi', 'title-note-apple', 'title-note-external', 'title-note-arguments', 'title-cancel',
  'tool-editor-title', 'tool-path', 'tool-path-help',
  'tool-first-message-field', 'tool-first-message', 'tool-first-message-start',
  'tool-preview', 'tool-submit', 'tool-cancel', 'tool-editor-error', 'tool-remove-dialog', 'tool-remove-form',
  'cancel-tool-remove', 'tool-remove-summary', 'tool-remove-default', 'title-tool', 'title-spinner',
  'title-builtin', 'title-tool-command', 'title-preview-error', 'title-test',
  'title-test-result', 'title-test-sample', 'title-test-outcome', 'title-test-detail', 'title-model-save', 'title-models',
  'title-model', 'title-model-other', 'title-model-help', 'title-model-refresh', 'title-effort', 'title-effort-help',
  'settings-prompts', 'settings-prompts-title', 'settings-prompt-groups', 'prompt-group-add', 'prompt-error', 'prompt-editor-dialog',
  'prompt-editor', 'prompt-editor-title', 'prompt-name', 'prompt-group', 'prompt-new-group-field', 'prompt-new-group', 'prompt-text',
  'prompt-editor-error', 'prompt-submit', 'prompt-cancel', 'prompt-close', 'prompt-remove-dialog', 'prompt-remove-form',
  'prompt-remove-summary', 'cancel-prompt-remove', 'prompt-group-dialog', 'prompt-group-form', 'prompt-group-title', 'prompt-group-name',
  'prompt-group-error', 'prompt-group-submit', 'prompt-group-cancel', 'prompt-group-close', 'prompt-group-remove-dialog',
  'prompt-group-remove-form', 'prompt-group-remove-title', 'prompt-group-remove-choice', 'prompt-group-keep', 'prompt-group-keep-text',
  'prompt-group-destination', 'prompt-group-drop', 'prompt-group-drop-text', 'prompt-group-drop-names', 'prompt-group-remove-submit',
  'cancel-prompt-group-remove',
  'settings-profiles', 'settings-profiles-title', 'settings-profile-groups', 'profile-error', 'profile-editor-dialog', 'profile-editor',
  'profile-editor-title', 'profile-name', 'profile-command', 'profile-editor-error', 'profile-submit', 'profile-cancel', 'profile-close',
  'profile-remove-dialog', 'profile-remove-form', 'profile-remove-summary', 'cancel-profile-remove', 'profile-models', 'profile-model',
  'profile-model-other', 'profile-model-help', 'profile-model-refresh', 'profile-effort', 'profile-effort-help', 'profile-permission'];
const agent = { id: 'a', name: 'Agent', command: 'agent', type: 'agent', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' };
const other = { id: 'b', name: 'Other', command: 'other', type: 'other', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' };
const saved = { revision: 4, appearance: 'system', defaultTool: '', worktree: false, base: 'HEAD', tools: [agent, other],
  titleTool: 'none', titleModel: '', titleEffort: '', updateCheck: true, port: 0, remoteOn: false, remoteHost: '', remoteLogin: '',
  prompts: [{ id: 'p1', name: 'Review PR', text: 'Review PR #', group: '' }, { id: 'p2', name: 'Run checks', text: 'Run make test.', group: '' }], promptGroups: [] };
const server = { protocol: 'test', instance: 'test', port: 50000, dataDir: '/fixture' };
const event = { preventDefault() {} };
const tick = () => new Promise(resolve => setImmediate(resolve));

// setup opens the Settings view with the saved settings. Each server call waits in
// pending until the fixture sends its reply with reply or fail.
async function setup(titleTools = [{ id: 'codex', name: 'Codex', command: 'codex exec' }]) {
  // Each test starts without the model lists or plugin cache of an earlier test.
  forgetModelLists();
  setPlugins([], -1);
  const nodes = Object.fromEntries(ids.map(id => [id, new Node()]));
  nodes['tool-editor-error'].hidden = true;
  for (const id of ['tool-editor-error', 'settings-port-error', 'settings-remote-error', 'settings-remote-host-error', 'settings-remote-login-error', 'settings-error', 'tool-error', 'title-test-result', 'prompt-error', 'prompt-editor-error', 'prompt-group-error', 'profile-error', 'profile-editor-error',
    'settings-pane-sessions', 'settings-pane-prompts', 'settings-pane-server', 'plugin-editor', 'plugin-editor-error', 'title-panel']) nodes[id].hidden = true;
  nodes['settings-view'].hidden = true;
  for (const [id, node] of Object.entries(nodes)) node.id = id;
  // The notes of the title tools are in one block, as in index.html.
  nodes['title-notes'].append(...['codex', 'pi', 'apple', 'external'].map(note => nodes[`title-note-${note}`]));
  for (const name of ['HTMLElement', 'HTMLFormElement', 'HTMLInputElement', 'HTMLSelectElement', 'HTMLOptionElement', 'HTMLButtonElement', 'HTMLDialogElement', 'HTMLTextAreaElement']) globalThis[name] = Node;
  globalThis.Option = class extends Node {
    constructor(text, value) { super('option'); this.text = text; this.value = value; }
  };
  const body = new Node('body');
  globalThis.window = { addEventListener() {} };
  globalThis.document = {
    body,
    activeElement: body,
    documentElement: new Node('html'),
    getElementById: id => nodes[id] ?? nodes['settings-tools'].find(id) ?? nodes['settings-prompt-groups'].find(id) ?? nodes['settings-profile-groups'].find(id),
    createElement: tag => new Node(tag),
  };
  const pending = [];
  // The reply of plugin-list. A test changes it for a plugin that it installs. preview
  // replaces the reply of tool-preview.
  const plugins = { revision: 1, plugins: fixturePlugins, preview: null };
  const send = (target, request) => {
    if (request.operation === 'plugin-list') return Promise.resolve(structuredClone(plugins));
    if (request.operation === 'tool-preview') return Promise.resolve((plugins.preview ?? previewReply)(request));
    return new Promise((resolve, reject) => pending.push({ request, resolve, reject }));
  };
  const take = operation => {
    const index = pending.findIndex(call => call.request.operation === operation);
    assert.ok(index >= 0, `no ${operation} request waits`);
    return pending.splice(index, 1)[0];
  };
  // reply sends the result of the oldest waiting request of an operation. For a save, the
  // default result is the sent settings with the next revision.
  const reply = async (operation, result) => {
    const call = take(operation);
    call.resolve(result ?? { ...call.request.settings, revision: call.request.settings.revision + 1 });
    await tick();
    return call.request;
  };
  const fail = async (operation, message) => {
    take(operation).reject(new Error(message));
    await tick();
  };
  const toasts = [];
  // The tools of each change of the saved settings, as the sidebar gets them for Usage.
  // savedPlugins keeps the plugin IDs that the views of the saved settings see.
  const savedTools = [], savedPlugins = [];
  const view = new SettingsView(() => server, () => {}, (title, detail) => toasts.push([title, detail]),
    settings => { savedTools.push(settings.tools); savedPlugins.push(allPlugins().map(plugin => plugin.id)); }, send);
  const opening = view.open();
  await tick();
  await reply('title-tools', { tools: titleTools, sample: 'Sample' });
  await reply('settings-get', structuredClone(saved));
  await opening;
  await reply('tool-check', { installed: {} });
  // type enters text in a field, as the keyboard does.
  const type = (id, text) => {
    nodes[id].value = text;
    (nodes[id].oninput ?? nodes[id].parent?.oninput)?.(event);
  };
  // reopen opens Settings again after a close.
  const reopen = async () => {
    const opened = view.open();
    await tick();
    if (pending.some(call => call.request.operation === 'settings-get')) await reply('settings-get', structuredClone(view.saves.saved));
    await opened;
    if (pending.some(call => call.request.operation === 'tool-check')) await reply('tool-check', { installed: {} });
  };
  return { nodes, pending, view, toasts, savedTools, savedPlugins, reply, fail, type, reopen, plugins };
}

// editPath opens the editor of a tool and enters a CLI path.
function editPath(nodes, type, id, path) {
  document.getElementById(`tool-edit-${id}`).onclick();
  type('tool-path', path);
}

test('a tool save that fails after Done shows a toast that names the action', async () => {
  const { nodes, view, toasts, fail, type, reopen } = await setup();
  editPath(nodes, type, 'a', '/opt/agent');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Edit of Agent');
  nodes['tool-editor'].onsubmit(event);
  await tick();
  // The user clicks Done before the reply. The close discards the editor.
  view.close();
  await fail('settings-save', 'database is locked');
  assert.deepEqual(toasts, [['The edit of “Agent” did not save.', 'database is locked']]);
  assert.ok(nodes['tool-editor-error'].hidden, 'the error went to the hidden editor');
  assert.ok(!nodes['tool-editor-dialog'].open);
  assert.ok(!view.unsaved);
  assert.ok(nodes['tool-error'].hidden);

  // A reply after the user opened Settings again also goes to a toast. The row has no
  // entry of that save any more.
  await reopen();
  editPath(nodes, type, 'a', '/opt/agent');
  nodes['tool-editor'].onsubmit(event);
  await tick();
  view.close();
  await reopen();
  await fail('settings-save', 'database is locked');
  assert.equal(toasts.length, 2);
  assert.ok(nodes['tool-editor-error'].hidden);
});

test('a tool save that fails in Settings shows its error in the editor', async () => {
  const { nodes, toasts, fail, type } = await setup();
  editPath(nodes, type, 'a', '/opt/agent');
  nodes['tool-editor'].onsubmit(event);
  await tick();
  await fail('settings-save', 'database is locked');
  assert.deepEqual(toasts, []);
  assert.ok(!nodes['tool-editor-error'].hidden);
  assert.equal(nodes['tool-editor-error'].textContent, 'database is locked');
  // An error keeps the entered values and the editor.
  assert.equal(nodes['tool-path'].value, '/opt/agent');
  assert.ok(nodes['tool-editor-dialog'].open);
});

test('Add tool opens the manifest editor in a dialog, and Edit opens the editor of a tool', async () => {
  const { nodes, type } = await setup();
  nodes['tool-add'].onclick();
  // Add tool opens the manifest editor as a dialog. Add tool waits while the dialog is open.
  assert.ok(nodes['tool-editor-dialog'].open);
  assert.equal(nodes['tool-editor-title'].textContent, 'Add tool');
  assert.ok(nodes['tool-editor'].hidden && !nodes['plugin-editor'].hidden);
  assert.ok(nodes['tool-add'].disabled, 'Add tool waits while the editor is open');
  type('plugin-json', '{');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: New plugin');

  // Escape closes the dialog like Cancel.
  let prevented = false;
  nodes['tool-editor-dialog'].oncancel({ preventDefault() { prevented = true; } });
  assert.ok(prevented && !nodes['tool-editor-dialog'].open);
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(!nodes['tool-add'].disabled);

  // An edit opens the editor of the tool with its saved values.
  document.getElementById('tool-edit-a').onclick();
  assert.equal(nodes['tool-editor-title'].textContent, 'Edit of Agent');
  assert.ok(!nodes['tool-editor'].hidden && nodes['plugin-editor'].hidden);
});

test('a corrected port that saves after Done gives no toast', async () => {
  const { nodes, view, toasts, reply, type } = await setup();
  type('settings-port', '80');
  nodes['settings-port-form'].onsubmit(event);
  assert.ok(!nodes['settings-port-error'].hidden);
  // The new text hides the error of the earlier text.
  type('settings-port', '45050');
  assert.ok(nodes['settings-port-error'].hidden);
  // The click on Done takes focus from the field, and the field saves.
  nodes['settings-port'].onchange();
  await tick();
  view.close();
  const request = await reply('settings-save');
  assert.equal(request.settings.port, 45050);
  assert.deepEqual(toasts, []);
  assert.equal(nodes['settings-port'].value, '45050');
  assert.ok(!view.unsaved);
});

test('a port that the server rejects gives one toast, before or after Done', async () => {
  const { nodes, view, toasts, fail, type, reopen } = await setup();
  const rejection = 'web browsers do not open port 6000; choose another port';
  // The reply comes between the blur and the click on Done.
  type('settings-port', '6000');
  nodes['settings-port'].onchange();
  await tick();
  await fail('settings-save', rejection);
  assert.ok(!nodes['settings-port-error'].hidden);
  view.close();
  assert.deepEqual(toasts, [['The port did not save.', rejection]]);
  assert.equal(nodes['settings-port'].value, '');
  assert.ok(!view.unsaved);

  // The reply comes after the click on Done.
  await reopen();
  type('settings-port', '6000');
  nodes['settings-port'].onchange();
  await tick();
  view.close();
  assert.equal(toasts.length, 1);
  await fail('settings-save', rejection);
  assert.deepEqual(toasts[1], ['The port did not save.', rejection]);
  assert.equal(toasts.length, 2);
  assert.ok(!view.unsaved);

  // Text that is not a port gets the range message.
  await reopen();
  type('settings-port', '80');
  nodes['settings-port'].onchange();
  view.close();
  assert.match(toasts[2][1], /^Enter a port from 1024 to 65535/);
  assert.equal(toasts.length, 3);
});

test('a default that the server rejects does not stay after Escape or Done', async () => {
  const { nodes, view, toasts, reply, fail, type, reopen } = await setup();
  type('settings-base', 'bad');
  nodes['settings-form'].onsubmit(event);
  await tick();
  await fail('settings-save', 'invalid default Git base');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Starting branch or commit');
  nodes['settings-base'].onkeydown({ key: 'Escape' });
  assert.equal(nodes['settings-base'].value, 'HEAD');
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(nodes['settings-error'].hidden);

  // The reply comes after the click on Done.
  type('settings-base', 'bad');
  nodes['settings-base'].onchange();
  await tick();
  view.close();
  await fail('settings-save', 'invalid default Git base');
  assert.deepEqual(toasts, [['A setting did not save.', 'invalid default Git base']]);
  assert.ok(!view.unsaved);

  // The rejected value does not join a later save.
  await reopen();
  assert.equal(nodes['settings-base'].value, 'HEAD');
  nodes['settings-appearance'].value = 'dark';
  nodes['settings-appearance'].onchange();
  await tick();
  const request = await reply('settings-save');
  assert.equal(request.settings.base, 'HEAD');
  assert.equal(request.settings.appearance, 'dark');
});

test('a title tool change that fails after Done leaves no entry', async () => {
  const { nodes, view, toasts, reply, fail } = await setup();
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Automatic titles');
  nodes['title-model-save'].onclick();
  await tick();
  view.close();
  await fail('title-tool-set', 'Codex is not signed in.');
  await reply('settings-get', structuredClone(saved));
  assert.deepEqual(toasts, [['Automatic titles did not save.', 'Codex is not signed in.']]);
  assert.equal(nodes['title-tool'].value, 'none');
  assert.ok(!view.unsaved);
});

// blur takes focus from a field after an edit, so that the field saves. press presses a
// key in a field.
const blur = (nodes, id) => nodes[id].onchange(event);
const press = (nodes, id, key) => nodes[id].onkeydown({ key, preventDefault() {} });
// The switch shows its state only by aria-checked. It has no On or Off text.
const switchState = nodes => [nodes['settings-remote-switch'].getAttribute('aria-checked'), nodes['settings-remote-switch'].textContent];

test('each remote access field saves on Enter or blur, and the switch saves at once', async () => {
  const { nodes, pending, view, toasts, reply, type } = await setup();
  assert.equal(nodes['settings-remote-status'].textContent, '');
  type('settings-remote-host', ' My-Mac.Example.ts.net ');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Tailscale host name');
  assert.equal(pending.length, 0);
  // The host name saves alone when the field loses focus. The fields take input during
  // the save.
  blur(nodes, 'settings-remote-host');
  await tick();
  assert.ok(!nodes['settings-remote-host'].disabled && !nodes['settings-remote-login'].disabled);
  const sent = pending[0].request.settings;
  assert.deepEqual([sent.remoteHost, sent.remoteLogin, sent.remoteOn], ['My-Mac.Example.ts.net', '', false]);
  // The server saves the host name in lower case.
  await reply('settings-save', { ...sent, remoteHost: 'my-mac.example.ts.net', revision: sent.revision + 1 });
  assert.equal(nodes['settings-remote-host'].value, 'my-mac.example.ts.net');
  // Enter saves the login. The blur after it sends no second save.
  type('settings-remote-login', 'user@example.com');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Tailscale login');
  press(nodes, 'settings-remote-login', 'Enter');
  blur(nodes, 'settings-remote-login');
  await tick();
  assert.equal(pending.length, 1);
  const login = await reply('settings-save');
  assert.deepEqual([login.settings.remoteHost, login.settings.remoteLogin], ['my-mac.example.ts.net', 'user@example.com']);
  // The saves do not turn the switch on.
  assert.equal(nodes['settings-remote-status'].textContent, '');
  assert.deepEqual(switchState(nodes), ['false', '']);
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(!view.unsaved);

  // The switch saves at once, with the saved values.
  nodes['settings-remote-switch'].onclick();
  await tick();
  assert.ok(nodes['settings-remote-switch'].disabled);
  const switched = pending[0].request.settings;
  assert.deepEqual([switched.remoteOn, switched.remoteHost, switched.remoteLogin], [true, 'my-mac.example.ts.net', 'user@example.com']);
  await reply('settings-save');
  assert.deepEqual(switchState(nodes), ['true', '']);
  assert.equal(nodes['settings-remote-status'].textContent, '');
  assert.ok(!nodes['settings-remote-switch'].disabled);

  // An empty login stops remote access, and the switch stays on.
  type('settings-remote-login', '');
  blur(nodes, 'settings-remote-login');
  await tick();
  await reply('settings-save');
  assert.equal(nodes['settings-remote-status'].textContent, 'The switch is on, but remote access needs both the host name and the login.');

  // The switch turns off and keeps the host name.
  nodes['settings-remote-switch'].onclick();
  await tick();
  const off = await reply('settings-save');
  assert.deepEqual([off.settings.remoteOn, off.settings.remoteHost], [false, 'my-mac.example.ts.net']);
  assert.equal(nodes['settings-remote-status'].textContent, '');
  assert.equal(nodes['settings-remote-host'].value, 'my-mac.example.ts.net');
  assert.deepEqual(toasts, []);
});

test('the remote switch does not turn on for values that another view saved', async () => {
  const { nodes, pending, view, toasts, reply, fail, type } = await setup();
  const { ConnectionError } = await import('./dist/protocol.js');
  const host = 'my-mac.example.ts.net', login = 'user@example.com';
  for (const [id, text] of [['settings-remote-host', host], ['settings-remote-login', login]]) {
    type(id, text);
    blur(nodes, id);
    await tick();
    await reply('settings-save');
  }
  // Another view saves another login. This view still shows the first login.
  const latest = { ...view.saves.saved, remoteLogin: 'other@example.com', revision: view.saves.saved.revision + 1 };
  nodes['settings-remote-switch'].onclick();
  await tick();
  pending.shift().reject(new ConnectionError('settings changed', false, true));
  await tick();
  await reply('settings-get', structuredClone(latest));
  // No save goes out. The field shows the new login, and the error names it.
  assert.equal(pending.length, 0);
  assert.equal(nodes['settings-remote-error'].textContent, 'Another view changed remote access. The saved host name is my-mac.example.ts.net, and the saved login is other@example.com. Turn the switch on again to use them.');
  assert.ok(!nodes['settings-remote-error'].hidden);
  assert.equal(nodes['settings-remote-login'].value, 'other@example.com');
  assert.equal(nodes['settings-remote-status'].textContent, '');
  assert.ok(!view.unsaved);
  // A second click turns remote access on for the new login.
  nodes['settings-remote-switch'].onclick();
  await tick();
  assert.ok(nodes['settings-remote-error'].hidden);
  const sent = await reply('settings-save');
  assert.deepEqual([sent.settings.remoteOn, sent.settings.remoteLogin], [true, 'other@example.com']);
  assert.equal(nodes['settings-remote-status'].textContent, '');

  // A failed switch after Done gives a toast.
  nodes['settings-remote-switch'].onclick();
  await tick();
  view.close();
  await fail('settings-save', 'database is locked');
  assert.deepEqual(toasts, [['Remote access did not save.', 'database is locked']]);
  assert.ok(nodes['settings-remote-error'].hidden);
});

test('a remote access field saves alone, so it keeps a login that another view removed', async () => {
  const { nodes, pending, view, reply, type } = await setup();
  const { ConnectionError } = await import('./dist/protocol.js');
  const host = 'my-mac.example.ts.net', login = 'user@example.com';
  for (const [id, text] of [['settings-remote-host', host], ['settings-remote-login', login]]) {
    type(id, text);
    blur(nodes, id);
    await tick();
    await reply('settings-save');
  }
  // Another view removes the login. This view then saves an edit of the host only.
  const latest = { ...view.saves.saved, remoteLogin: '', revision: view.saves.saved.revision + 1 };
  type('settings-remote-host', 'other.example.ts.net');
  blur(nodes, 'settings-remote-host');
  await tick();
  pending.shift().reject(new ConnectionError('settings changed', false, true));
  await tick();
  await reply('settings-get', structuredClone(latest));
  await tick();
  // The save goes out again from the latest settings. The removed login stays removed.
  const sent = (await reply('settings-save')).settings;
  assert.deepEqual([sent.revision, sent.remoteHost, sent.remoteLogin], [latest.revision, 'other.example.ts.net', '']);
  assert.deepEqual([nodes['settings-remote-host'].value, nodes['settings-remote-login'].value], ['other.example.ts.net', '']);
  assert.ok(nodes['settings-remote-host-error'].hidden);
  assert.ok(!view.unsaved);
});

test('a rejected remote access value keeps its text, Esc restores the saved value, and Done discards it', async () => {
  const { nodes, view, toasts, fail, type, reopen } = await setup();
  const rejection = 'remote host must be a DNS name such as my-mac.example.ts.net, with an optional port';
  type('settings-remote-host', 'localhost');
  blur(nodes, 'settings-remote-host');
  await tick();
  await fail('settings-save', rejection);
  assert.ok(!nodes['settings-remote-host-error'].hidden);
  assert.equal(nodes['settings-remote-host-error'].textContent, rejection);
  assert.equal(nodes['settings-remote-host'].value, 'localhost');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Tailscale host name');
  assert.ok(view.unsaved);
  // The new text hides the error of the earlier text.
  type('settings-remote-host', 'localhos');
  assert.ok(nodes['settings-remote-host-error'].hidden);
  // Esc restores the saved value.
  press(nodes, 'settings-remote-host', 'Escape');
  assert.equal(nodes['settings-remote-host'].value, '');
  assert.ok(!view.unsaved);

  // The click on Done can save the field and get the rejection before the click ends.
  // The toast repeats the error, and the close discards the text.
  type('settings-remote-host', 'localhost');
  blur(nodes, 'settings-remote-host');
  await tick();
  await fail('settings-save', rejection);
  view.close();
  assert.deepEqual(toasts, [['Remote access did not save.', rejection]]);
  assert.equal(nodes['settings-remote-host'].value, '');
  assert.ok(nodes['settings-remote-host-error'].hidden);
  assert.ok(!view.unsaved);

  // The reply comes after the click on Done.
  await reopen();
  type('settings-remote-host', 'localhost');
  blur(nodes, 'settings-remote-host');
  await tick();
  view.close();
  await fail('settings-save', rejection);
  assert.deepEqual(toasts, [['Remote access did not save.', rejection], ['Remote access did not save.', rejection]]);
  assert.equal(nodes['settings-remote-host'].value, '');
  assert.ok(!view.unsaved);
});

test('an edit during a running save of a remote field makes the next blur save again', async () => {
  const { nodes, pending, view, reply, fail, type } = await setup();
  const rejection = 'remote host must be a DNS name such as my-mac.example.ts.net, with an optional port';
  type('settings-remote-host', 'My-Mac.Example.ts.net');
  press(nodes, 'settings-remote-host', 'Enter');
  await tick();
  // The user adds a space during the save and leaves the field. The trimmed text is the
  // same, but the input came after the save started, so the blur saves again.
  type('settings-remote-host', 'My-Mac.Example.ts.net ');
  blur(nodes, 'settings-remote-host');
  const first = pending[0].request.settings;
  await reply('settings-save', { ...first, remoteHost: 'my-mac.example.ts.net', revision: first.revision + 1 });
  // The second save runs, and the edit stays until it ends.
  assert.equal(nodes['settings-status'].textContent, 'Saving…');
  assert.ok(view.unsaved);
  const second = pending[0].request.settings;
  assert.equal(second.remoteHost, 'My-Mac.Example.ts.net');
  await reply('settings-save', { ...second, remoteHost: 'my-mac.example.ts.net', revision: second.revision + 1 });
  assert.equal(nodes['settings-remote-host'].value, 'my-mac.example.ts.net');
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(!view.unsaved);

  // A rejected value shows its error after the same steps.
  type('settings-remote-host', 'localhost');
  press(nodes, 'settings-remote-host', 'Enter');
  await tick();
  type('settings-remote-host', 'localhost ');
  blur(nodes, 'settings-remote-host');
  await fail('settings-save', rejection);
  // The first reply is not current, so it shows no error.
  assert.ok(nodes['settings-remote-host-error'].hidden);
  await fail('settings-save', rejection);
  assert.equal(nodes['settings-remote-host-error'].textContent, rejection);
  assert.ok(!nodes['settings-remote-host-error'].hidden);
  assert.ok(view.unsaved);
});

test('turning the switch on first saves a field that still has focus', async () => {
  const { nodes, pending, reply, type } = await setup();
  type('settings-remote-host', 'my-mac.example.ts.net');
  blur(nodes, 'settings-remote-host');
  await tick();
  await reply('settings-save');
  // In Safari, a click on a button leaves the focus in the field, so the field gets no
  // blur before the click.
  type('settings-remote-login', 'user@example.com');
  nodes['settings-remote-switch'].onclick();
  await tick();
  assert.equal(pending.length, 1);
  const field = await reply('settings-save');
  assert.deepEqual([field.settings.remoteLogin, field.settings.remoteOn], ['user@example.com', false]);
  await tick();
  const switched = await reply('settings-save');
  assert.deepEqual([switched.settings.remoteOn, switched.settings.remoteHost, switched.settings.remoteLogin], [true, 'my-mac.example.ts.net', 'user@example.com']);
  assert.equal(nodes['settings-remote-status'].textContent, '');
  assert.ok(!nodes['settings-remote-switch'].disabled);
});

test('the switch stays off while a remote field keeps an edit that did not save', async () => {
  const { nodes, pending, view, reply, fail, type } = await setup();
  const rejection = 'Tailscale login must be at most 254 printable ASCII characters, without spaces';
  for (const [id, text] of [['settings-remote-host', 'my-mac.example.ts.net'], ['settings-remote-login', 'old@example.com']]) {
    type(id, text);
    blur(nodes, id);
    await tick();
    await reply('settings-save');
  }
  // The click saves the invalid login first. The server rejects it, so no save of the
  // switch goes out for the old login, and the error of the field stays.
  type('settings-remote-login', 'new @example.com');
  nodes['settings-remote-switch'].onclick();
  await tick();
  await fail('settings-save', rejection);
  await tick();
  assert.equal(pending.length, 0);
  assert.equal(nodes['settings-remote-login-error'].textContent, rejection);
  assert.ok(!nodes['settings-remote-login-error'].hidden);
  // The error of the field tells why the switch stays off, so the switch shows none.
  assert.ok(nodes['settings-remote-error'].hidden);
  assert.deepEqual(switchState(nodes), ['false', '']);
  assert.equal(nodes['settings-remote-login'].value, 'new @example.com');
  assert.ok(!nodes['settings-remote-switch'].disabled);
  // A second click after the rejection tries the field again. It still does not turn
  // remote access on.
  nodes['settings-remote-switch'].onclick();
  await tick();
  await fail('settings-save', rejection);
  await tick();
  assert.equal(pending.length, 0);
  assert.equal(nodes['settings-remote-login-error'].textContent, rejection);
  assert.ok(!nodes['settings-remote-login-error'].hidden);
  assert.ok(view.unsaved);
  // Esc restores the saved login. Then the switch turns remote access on for it.
  press(nodes, 'settings-remote-login', 'Escape');
  nodes['settings-remote-switch'].onclick();
  await tick();
  const switched = await reply('settings-save');
  assert.deepEqual([switched.settings.remoteOn, switched.settings.remoteLogin], [true, 'old@example.com']);
  assert.ok(nodes['settings-remote-error'].hidden && nodes['settings-remote-login-error'].hidden);
  assert.ok(!view.unsaved);
});

test('the switch does not turn on for a login that a field save took from another view', async () => {
  const { nodes, pending, view, reply, type } = await setup();
  const { ConnectionError } = await import('./dist/protocol.js');
  for (const [id, text] of [['settings-remote-host', 'my-mac.example.ts.net'], ['settings-remote-login', 'user@example.com']]) {
    type(id, text);
    blur(nodes, id);
    await tick();
    await reply('settings-save');
  }
  // The user edits the host and clicks On. The press keeps the focus in the field, so
  // the click saves the host first. That save meets a login from another view.
  type('settings-remote-host', 'other.example.ts.net');
  nodes['settings-remote-switch'].onclick();
  await tick();
  const latest = { ...view.saves.saved, remoteLogin: 'second@example.com', revision: view.saves.saved.revision + 1 };
  pending.shift().reject(new ConnectionError('settings changed', false, true));
  await tick();
  await reply('settings-get', structuredClone(latest));
  await tick();
  const field = await reply('settings-save');
  assert.deepEqual([field.settings.remoteHost, field.settings.remoteLogin, field.settings.remoteOn], ['other.example.ts.net', 'second@example.com', false]);
  await tick();
  // The card showed another login at the click, so no save of the switch goes out.
  assert.equal(pending.length, 0);
  assert.equal(nodes['settings-remote-error'].textContent, 'Another view changed remote access. The saved host name is other.example.ts.net, and the saved login is second@example.com. Turn the switch on again to use them.');
  assert.equal(nodes['settings-remote-login'].value, 'second@example.com');
  assert.deepEqual(switchState(nodes), ['false', '']);
  // A second click turns remote access on for the login in view.
  nodes['settings-remote-switch'].onclick();
  await tick();
  const switched = await reply('settings-save');
  assert.deepEqual([switched.settings.remoteOn, switched.settings.remoteLogin], [true, 'second@example.com']);
  assert.ok(nodes['settings-remote-error'].hidden);
});

test('a click that turns the switch off saves before the edit of a field', async () => {
  const { nodes, pending, reply, type } = await setup();
  for (const [id, text] of [['settings-remote-host', 'my-mac.example.ts.net'], ['settings-remote-login', 'user@example.com']]) {
    type(id, text);
    blur(nodes, id);
    await tick();
    await reply('settings-save');
  }
  nodes['settings-remote-switch'].onclick();
  await tick();
  await reply('settings-save');
  assert.deepEqual(switchState(nodes), ['true', '']);
  // The user edits the login and presses the switch. The press keeps the focus in the
  // field, so the field gets no blur before the click, and Off is the first save.
  type('settings-remote-login', 'new@example.com');
  const mousedown = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
  nodes['settings-remote-switch'].onmousedown(mousedown);
  assert.ok(mousedown.defaultPrevented);
  nodes['settings-remote-switch'].onclick();
  await tick();
  assert.equal(pending.length, 1);
  const off = await reply('settings-save');
  assert.deepEqual([off.settings.remoteOn, off.settings.remoteLogin], [false, 'user@example.com']);
  assert.deepEqual(switchState(nodes), ['false', '']);
  // The field saves when it loses focus later.
  blur(nodes, 'settings-remote-login');
  await tick();
  const login = await reply('settings-save');
  assert.deepEqual([login.settings.remoteOn, login.settings.remoteLogin], [false, 'new@example.com']);
});

test('a save of one remote field keeps the error of the other field', async () => {
  const { nodes, view, toasts, reply, fail, type } = await setup();
  const rejection = 'remote host must be a DNS name such as my-mac.example.ts.net, with an optional port';
  type('settings-remote-host', 'localhost');
  blur(nodes, 'settings-remote-host');
  type('settings-remote-login', 'user@example.com');
  blur(nodes, 'settings-remote-login');
  await tick();
  await fail('settings-save', rejection);
  await reply('settings-save');
  // The login saved. The rejected host keeps its text and its error.
  assert.equal(nodes['settings-remote-host-error'].textContent, rejection);
  assert.ok(!nodes['settings-remote-host-error'].hidden);
  assert.ok(nodes['settings-remote-login-error'].hidden);
  assert.equal(nodes['settings-remote-login'].value, 'user@example.com');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Tailscale host name');
  // Done discards the host text, and the toast repeats its error.
  view.close();
  assert.deepEqual(toasts, [['Remote access did not save.', rejection]]);
  assert.equal(nodes['settings-remote-host'].value, '');
  assert.ok(nodes['settings-remote-host-error'].hidden);
});

test('each tool has a switch, a built-in tool has no Remove, and turning off the default tool selects Shell', async () => {
  const builtin = { id: 'builtin-codex', name: 'Codex', command: 'codex', type: 'codex', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '' };
  const { nodes, reply, view, savedTools } = await setup();
  // The read of the open gives the saved tools to the sidebar.
  assert.deepEqual(savedTools, [saved.tools]);
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [builtin, agent], defaultTool: 'builtin-codex' });
  assert.deepEqual(savedTools.at(-1), [builtin, agent]);
  assert.equal(document.getElementById('tool-remove-builtin-codex'), null);
  // One table has the plugin tools and Shell, sorted by name, then the title-only plugins
  // below the name of their group.
  assert.match(nodes['settings-tools'].textContent, /^Agent.*Codex.*Shell.*Title only.*Apple Foundation Models/);
  // The menu has the tools by name, without a line.
  assert.deepEqual(nodes['settings-tool'].children.map(child => child.value), ['a', 'builtin-codex', '']);
  assert.equal(document.getElementById('tool-switch-a').getAttribute('aria-checked'), 'true');
  const toggle = document.getElementById('tool-switch-builtin-codex');
  assert.equal(toggle.getAttribute('aria-checked'), 'true');
  // The check of the open found no CLI, so a built-in tool tells that its CLI is missing.
  assert.match(nodes['settings-tools'].textContent, /CodexDEFAULTNOT FOUND/);
  toggle.onclick();
  await tick();
  const request = await reply('settings-save');
  assert.equal(request.settings.tools[0].enabled, false);
  assert.equal(request.settings.defaultTool, '');
  // The sidebar gets the tools of the reply, so Usage hides without Codex.
  assert.deepEqual(savedTools.at(-1), request.settings.tools);
  assert.equal(savedTools.at(-1)[0].enabled, false);
  // A tool that is off is not a choice for the default tool.
  assert.deepEqual(nodes['settings-tool'].children.map(option => option.value), ['a', '']);
  // Another tool turns off the same way and stays saved.
  document.getElementById('tool-switch-a').onclick();
  await tick();
  const off = await reply('settings-save');
  assert.deepEqual(off.settings.tools.map(tool => tool.enabled), [false, false]);
  assert.deepEqual(nodes['settings-tool'].children.map(option => option.value), ['']);
});

test('a title tool without a model choice shows its note and waits for Save and test', async () => {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec -', type: 'codex', model: 'gpt-6-luna', effort: 'low' };
  const apple = { id: 'apple', name: 'Apple', origin: 'builtin', command: '/usr/bin/fm respond' };
  const { nodes, pending } = await setup([codex, apple]);
  // A model of another tool stays out of the save.
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  await tick();
  nodes['title-tool'].value = 'apple';
  nodes['title-tool'].onchange();
  await tick();
  assert.ok(!pending.some(call => call.request.operation === 'title-tool-set'));
  assert.ok(!nodes['title-note-apple'].hidden);
  assert.ok(!nodes['title-model-save'].hidden);
  assert.ok(nodes['title-models'].hidden);
  assert.equal(nodes['title-tool-command'].textContent, apple.command);
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Automatic titles');
  nodes['title-model-save'].onclick();
  await tick();
  const set = pending.find(call => call.request.operation === 'title-tool-set');
  assert.deepEqual(set.request.settings, { titleTool: 'apple', titleModel: '', titleEffort: '' });
});

test('the Pi title tool shows its note', async () => {
  const codex = { id: 'codex', name: 'Codex', origin: 'builtin', command: 'codex exec -', type: 'codex' };
  const pi = { id: 'pi', name: 'Pi', origin: 'builtin', command: 'pi -p --no-session --no-tools', type: 'pi' };
  const { nodes } = await setup([codex, pi]);
  nodes['title-tool'].value = 'pi';
  nodes['title-tool'].onchange();
  await tick();
  assert.deepEqual(nodes['title-notes'].children.filter(note => !note.hidden).map(note => note.id), ['title-note-pi']);
  // The page has the note, with the other notes of the title tools.
  const html = readFileSync(new URL('./index.html', import.meta.url), 'utf8');
  const notes = html.slice(html.indexOf('<div id="title-notes"'), html.indexOf('<p id="title-note-external"'));
  assert.match(notes, /<p id="title-note-pi" class="form-help" hidden><strong>Pi<\/strong> .*provider of its model/);
});

test('a title model that the preview rejects shows the error and cannot save', async () => {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec --model gpt-6-luna -c model_reasoning_effort=low -', type: 'codex',
    model: 'gpt-6-luna', effort: 'low' };
  const { nodes } = await setup([codex]);
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  await tick();
  nodes['title-model'].value = 'rejected';
  nodes['title-model'].onchange();
  await tick();
  assert.equal(nodes['title-preview-error'].textContent, 'Codex has no model "rejected"');
  assert.ok(!nodes['title-preview-error'].hidden);
  assert.ok(nodes['title-model-save'].disabled);
  // Another model hides the error, and Save and test works again.
  nodes['title-model'].value = 'gpt-6-sol';
  nodes['title-model'].onchange();
  await tick();
  assert.ok(nodes['title-preview-error'].hidden);
  assert.ok(!nodes['title-model-save'].disabled);
});

test('a title tool of an agent CLI waits for Save and test, with its default model', async () => {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec --model gpt-6-luna -c model_reasoning_effort=low -', type: 'codex',
    model: 'gpt-6-luna', effort: 'low' };
  const { nodes, pending, reply, view } = await setup([codex]);
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  await tick();
  // The selection saves nothing. It shows the default model and Save and test.
  assert.ok(!pending.some(call => call.request.operation === 'title-tool-set'));
  assert.ok(!nodes['title-models'].hidden);
  assert.ok(!nodes['title-model-save'].hidden);
  assert.ok(nodes['title-test'].hidden);
  assert.equal(nodes['title-tool-command'].textContent, codex.command);
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Automatic titles');

  // A failed test keeps the selection and the model, so another model can be tried.
  nodes['title-model'].value = 'gpt-6-sol';
  nodes['title-model'].onchange();
  nodes['title-model-save'].onclick();
  await tick();
  pending.find(call => call.request.operation === 'title-tool-set').reject(new Error('model not found'));
  pending.splice(pending.findIndex(call => call.request.operation === 'title-tool-set'), 1);
  await tick();
  await reply('settings-get', structuredClone(view.saves.saved));
  assert.equal(nodes['title-tool'].value, 'codex');
  assert.ok(!nodes['title-models'].hidden);
  assert.equal(nodes['title-model'].value, 'gpt-6-sol');
  assert.match(nodes['title-test-outcome'].textContent, /model not found/);
  assert.ok(!nodes['title-test-result'].hidden);

  // Another model saves after its test passes.
  nodes['title-model'].value = 'gpt-6-luna';
  nodes['title-model'].onchange();
  nodes['title-model-save'].onclick();
  await tick();
  const set = await reply('title-tool-set', { settings: { ...view.saves.saved, revision: 5, titleTool: 'codex', titleModel: 'gpt-6-luna', titleEffort: 'low' }, title: 'Fix login' });
  assert.deepEqual(set.settings, { titleTool: 'codex', titleModel: 'gpt-6-luna', titleEffort: 'low' });
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(nodes['title-model-save'].hidden);

  // A model change of the saved tool waits for Save and test too. Test runs only the
  // saved model.
  nodes['title-model'].value = 'gpt-6-sol';
  nodes['title-model'].onchange();
  await tick();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Title model');
  assert.ok(!nodes['title-model-save'].hidden);
  assert.ok(nodes['title-test'].disabled);
  assert.equal(nodes['title-tool-command'].textContent, 'codex exec --model gpt-6-sol -c model_reasoning_effort=low -');
  nodes['title-model-save'].onclick();
  await tick();
  const saved = await reply('title-tool-set', { settings: { ...view.saves.saved, revision: 6, titleModel: 'gpt-6-sol' }, title: 'Fix login' });
  assert.equal(saved.settings.titleModel, 'gpt-6-sol');
  assert.equal(nodes['settings-status'].textContent, '');
});

test('a built-in tool shows its CLI path, and its save keeps its profiles', async () => {
  const review = { id: 'review', name: 'Review', model: '', effort: '', permission: 'approve-for-me' };
  const builtin = { id: 'builtin-codex', name: 'Codex', command: 'codex --no-alt-screen', type: 'codex', origin: 'builtin', profiles: [review], defaultProfile: 'review', enabled: true, path: '' };
  const { nodes, pending, reply, view, type } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [builtin, agent] });
  document.getElementById('tool-edit-builtin-codex').onclick();
  // bbflow keeps the name, the type, and the command.
  assert.equal(nodes['tool-path'].placeholder, 'codex');
  type('tool-path', ' /opt/homebrew/bin/codex ');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Edit of Codex');
  // Sessions run the path, with the fixed arguments of Codex and the option of the
  // default profile (after debounce).
  await new Promise(resolve => setTimeout(resolve, 180));
  assert.equal(nodes['tool-preview'].textContent, '/opt/homebrew/bin/codex --no-alt-screen --approve-for-me');
  nodes['tool-editor'].onsubmit(event);
  await tick();
  const request = await reply('settings-save');
  assert.equal(request.settings.tools[0].path, '/opt/homebrew/bin/codex');
  assert.equal(request.settings.tools[0].name, 'Codex');
  // The profiles have their own card. A save of the tool keeps them.
  assert.deepEqual(request.settings.tools[0].profiles, [review]);
  assert.equal(request.settings.tools[0].defaultProfile, 'review');
  // The page then asks again for the CLI check and the title commands.
  assert.ok(pending.some(call => call.request.operation === 'tool-check'));
  assert.ok(pending.some(call => call.request.operation === 'title-tools'));
});

test('the editor of a plugin tool tells what an empty CLI path runs, including an absolute program and external plugins', async () => {
  // New sessions of Claude Code start with its default profile, so the preview has its
  // choices.
  const daily = { id: 'daily', name: 'Daily', model: 'opus', effort: 'high', permission: '' };
  const claude = { id: 'builtin-claude', name: 'Claude Code', command: 'claude', type: 'claude', origin: 'builtin', profiles: [daily], defaultProfile: 'daily', enabled: true, path: '', firstMessage: 'argument' };
  const codex = { id: 'builtin-codex', name: 'Codex', command: 'codex --no-alt-screen', type: 'codex', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const agy = { id: 'builtin-agy', name: 'Antigravity', command: 'agy', type: 'agy', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const local = { id: 'plugin-acme/local', name: 'Acme Local', command: '/opt/acme/local', type: 'acme/local', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' };
  const ext = { id: 'plugin-acme/demo', name: 'Acme Demo', command: 'acme-demo', type: 'acme/demo', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const { nodes, view } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [codex, claude, agy, local, ext, agent] });
  assert.match(nodes['settings-tools'].textContent, /Acme DemoPLUGIN.*acme\/demo/);
  document.getElementById('tool-edit-builtin-codex').onclick();
  assert.equal(nodes['tool-path-help'].textContent, 'When empty, bbflow runs codex from the PATH of the server.');
  nodes['tool-cancel'].onclick();
  document.getElementById('tool-edit-builtin-agy').onclick();
  assert.equal(nodes['tool-path-help'].textContent, 'When empty, bbflow runs agy from the PATH of the server.');
  nodes['tool-cancel'].onclick();
  document.getElementById('tool-edit-builtin-claude').onclick();
  await tick();
  assert.equal(nodes['tool-path-help'].textContent, 'When empty, bbflow runs claude from the PATH of the server.');
  assert.equal(nodes['tool-preview'].textContent, 'claude --model opus --effort high');
  nodes['tool-cancel'].onclick();
  document.getElementById('tool-edit-plugin-acme/local').onclick();
  await tick();
  assert.equal(nodes['tool-path-help'].textContent, 'When empty, bbflow runs /opt/acme/local.');
  assert.equal(nodes['tool-preview'].textContent, '/opt/acme/local');
  assert.ok(nodes['tool-first-message-field'].hidden);
  nodes['tool-cancel'].onclick();
  // External plugin with '/' in its ID opens safely and previews through tool-preview.
  document.getElementById('tool-edit-plugin-acme/demo').onclick();
  await tick();
  assert.equal(nodes['tool-preview'].textContent, 'acme-demo');
  assert.ok(!nodes['tool-first-message-field'].hidden);
});

test('the editor of a built-in tool has the choice of the first message', async () => {
  const claude = { id: 'builtin-claude', name: 'Claude Code', command: 'claude', type: 'claude', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const { nodes, reply, view } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [claude, agent] });
  // A tool without a plugin that takes a first message has no choice.
  document.getElementById('tool-edit-a').onclick();
  assert.ok(nodes['tool-first-message-field'].hidden);
  nodes['tool-cancel'].onclick();
  document.getElementById('tool-edit-builtin-claude').onclick();
  const choice = nodes['tool-first-message'];
  assert.ok(!nodes['tool-first-message-field'].hidden);
  assert.equal(choice.value, 'argument');
  assert.equal(nodes['tool-first-message-start'].textContent, 'Pass in the startup command');
  assert.equal(nodes['settings-status'].textContent.includes('Edit of Claude Code'), false);
  choice.value = 'manual';
  choice.onchange();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Edit of Claude Code');
  nodes['tool-editor'].onsubmit(event);
  await tick();
  const request = await reply('settings-save');
  assert.deepEqual(request.settings.tools.map(tool => tool.firstMessage), ['manual', agent.firstMessage]);
});

test('the first message choice of a plugin with a message step names the prompt of the CLI', async () => {
  const steps = { id: 'plugin-acme/steps', name: 'Acme Steps', command: 'acme-steps', type: 'acme/steps', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const { nodes, view } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [steps, agent] });
  document.getElementById('tool-edit-plugin-acme/steps').onclick();
  assert.ok(!nodes['tool-first-message-field'].hidden);
  assert.equal(nodes['tool-first-message-start'].textContent, 'Send at the prompt of the CLI');
  assert.equal(nodes['tool-first-message'].value, 'argument');
});

test('Shell has a switch in the built-in tools, and turning it off removes it from Default tool', async () => {
  const { nodes, reply, view } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, defaultTool: '' });
  const toggle = document.getElementById('tool-switch-shell');
  assert.equal(toggle.getAttribute('aria-checked'), 'true');
  assert.equal(document.getElementById('tool-edit-'), null, 'Shell has nothing to edit');
  assert.deepEqual(nodes['settings-tool'].children.map(option => option.value), ['a', 'b', '']);
  toggle.onclick();
  await tick();
  const request = await reply('settings-save');
  assert.equal(request.settings.shellOff, true);
  assert.equal(request.settings.defaultTool, 'a');
  assert.deepEqual(nodes['settings-tool'].children.map(option => option.value), ['a', 'b']);
  assert.equal(document.getElementById('tool-switch-shell').getAttribute('aria-checked'), 'false');
});

test('Refresh list in one picker reaches the other pickers of the same type', async () => {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec -', type: 'codex', model: '', effort: '' };
  const builtin = { id: 'builtin-codex', name: 'Codex', command: 'codex --no-alt-screen', type: 'codex', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '' };
  const { nodes, pending, reply, view } = await setup([codex]);
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [builtin, agent] });
  const list = id => ({ type: 'codex', source: 'codex debug models', loaded: 'now', efforts: [], models: [{ id, name: id, efforts: [] }] });
  const models = id => nodes[id].children.map(option => option.value);
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  await reply('tool-models', list('model-a'));
  assert.ok(models('title-model').includes('model-a'));
  // The user chooses model A in the title picker, which stays in view.
  nodes['title-model'].value = 'model-a';
  nodes['title-model'].onchange();
  // The profile editor refreshes the list of the same type.
  document.getElementById('profile-add-builtin-codex').onclick();
  await tick();
  assert.ok(!pending.some(call => call.request.operation === 'tool-models'), 'the editor reads the shared list');
  nodes['profile-model-refresh'].onclick();
  const refresh = await reply('tool-models', list('model-b'));
  assert.equal(refresh.refresh, true);
  assert.ok(models('profile-model').includes('model-b'));
  nodes['profile-cancel'].onclick();
  // The visible title picker shows the refreshed list at once, and keeps the chosen
  // model, which the new list does not have.
  assert.ok(models('title-model').includes('model-b'));
  assert.equal(nodes['title-model'].value, 'model-a');
  assert.ok(!pending.some(call => call.request.operation === 'tool-models'));
});

test('an unsaved title model goes after a close, and a newer model from another view is no edit', async () => {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec --model gpt-6-luna -', type: 'codex', model: 'gpt-6-luna', effort: '' };
  const { nodes, reply, fail, toasts, view } = await setup([codex]);
  view.saves.update({ ...view.saves.saved, revision: 9, titleTool: 'codex', titleModel: 'gpt-6-luna', titleEffort: '' });
  assert.equal(nodes['title-model'].value, 'gpt-6-luna');
  // Another view saves model B. This view has no edit, so it shows B.
  view.saves.update({ ...view.saves.saved, revision: 10, titleModel: 'gpt-6-sol' });
  assert.equal(nodes['title-model'].value, 'gpt-6-sol');
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(!view.unsaved);
  // A model edit fails its test after the user left Settings. The edit goes, so it does
  // not block a reload, and the controls show the saved model again.
  nodes['title-model'].value = 'gpt-6-luna';
  nodes['title-model'].onchange();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Title model');
  nodes['title-model-save'].onclick();
  await tick();
  view.close();
  await fail('title-tool-set', 'model not found');
  await reply('settings-get', structuredClone(view.saves.saved));
  assert.deepEqual(toasts.at(-1), ['Automatic titles did not save.', 'model not found']);
  assert.ok(!view.unsaved, 'the failed edit stayed after Settings closed');
  assert.equal(nodes['title-model'].value, 'gpt-6-sol');
});

test('of two refreshes that overlap, the later one reaches every picker', async () => {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec -', type: 'codex', model: '', effort: '' };
  const builtin = { id: 'builtin-codex', name: 'Codex', command: 'codex --no-alt-screen', type: 'codex', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '' };
  const { nodes, reply, view } = await setup([codex]);
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [builtin, agent] });
  const list = id => ({ type: 'codex', source: 'codex debug models', loaded: 'now', efforts: [], models: [{ id, name: id, efforts: [] }] });
  const models = id => nodes[id].children.map(option => option.value);
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  await reply('tool-models', list('model-a'));
  // The profile editor starts a refresh, and the title picker starts a later one.
  document.getElementById('profile-add-builtin-codex').onclick();
  await tick();
  nodes['profile-model-refresh'].onclick();
  nodes['profile-cancel'].onclick();
  nodes['title-model-refresh'].onclick();
  await tick();
  // The replies come in the order of the requests.
  await reply('tool-models', list('model-b'));
  await reply('tool-models', list('model-c'));
  assert.ok(models('title-model').includes('model-c'));
  assert.ok(!models('title-model').includes('model-b'));
  // The profile editor reads the current list when it opens again.
  document.getElementById('profile-add-builtin-codex').onclick();
  await tick();
  assert.ok(models('profile-model').includes('model-c'));
});

// modelSetup opens Settings with the built-in Codex tool. The title picker shows Codex
// with list A.
async function modelSetup(titleTool = 'none') {
  const codex = { id: 'codex', name: 'Codex', command: 'codex exec -', type: 'codex', model: '', effort: '' };
  const builtin = { id: 'builtin-codex', name: 'Codex', command: 'codex --no-alt-screen', type: 'codex', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '' };
  const fixture = await setup([codex]);
  const { nodes, view, reply } = fixture;
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [builtin, agent], titleTool });
  if (titleTool === 'none') {
    nodes['title-tool'].value = 'codex';
    nodes['title-tool'].onchange();
  }
  const list = id => ({ type: 'codex', source: 'codex debug models', loaded: 'now', efforts: [], models: [{ id, name: id, efforts: [] }] });
  await reply('tool-models', list('model-a'));
  const models = id => nodes[id].children.map(option => option.value);
  const asked = () => fixture.pending.filter(call => call.request.operation === 'tool-models').length;
  const openEditor = async () => {
    document.getElementById('profile-add-builtin-codex').onclick();
    await tick();
  };
  return { ...fixture, list, models, asked, openEditor };
}

test('a refresh reaches the other pickers when its picker shows again before the reply', async () => {
  const { nodes, reply, list, models, asked, openEditor } = await modelSetup();
  await openEditor();
  nodes['profile-model-refresh'].onclick();
  nodes['profile-cancel'].onclick();
  await openEditor();
  assert.equal(asked(), 1);
  await reply('tool-models', list('model-b'));
  assert.ok(models('profile-model').includes('model-b'));
  assert.ok(models('title-model').includes('model-b'));
});

test('a picker asks again after a minute, keeps the last list after a failure, and clears the error after a list', async t => {
  const { nodes, reply, fail, list, models, asked, openEditor } = await modelSetup();
  await openEditor();
  assert.equal(asked(), 0);
  nodes['profile-cancel'].onclick();
  const now = Date.now();
  t.mock.method(Date, 'now', () => now + 60_000);
  // The old list stays in the menu, with no loading state, while the picker asks again.
  await openEditor();
  assert.equal(asked(), 1);
  assert.ok(models('profile-model').includes('model-a'));
  assert.equal(nodes['profile-model-help'].textContent, '');
  await fail('tool-models', 'offline');
  assert.ok(models('profile-model').includes('model-a'));
  assert.match(nodes['profile-model-help'].textContent, /^offline/);
  // The next show keeps list A without the error, and it asks again.
  nodes['profile-cancel'].onclick();
  await openEditor();
  assert.ok(models('profile-model').includes('model-a'));
  assert.equal(nodes['profile-model-help'].textContent, '');
  await reply('tool-models', list('model-b'));
  assert.ok(models('profile-model').includes('model-b'));
  assert.equal(nodes['profile-model-help'].textContent, '');
  // A list from another picker also clears an error.
  t.mock.method(Date, 'now', () => now + 120_000);
  nodes['profile-cancel'].onclick();
  await openEditor();
  await fail('tool-models', 'offline');
  assert.match(nodes['profile-model-help'].textContent, /^offline/);
  nodes['profile-cancel'].onclick();
  nodes['title-model-refresh'].onclick();
  await reply('tool-models', list('model-c'));
  await openEditor();
  assert.equal(asked(), 0);
  assert.ok(models('profile-model').includes('model-c'));
  assert.equal(nodes['profile-model-help'].textContent, '');
});

test('Settings asks for the list of the saved title tool when it opens after a minute, and not while closed', async t => {
  const { reply, view, reopen, list, models, asked } = await modelSetup('codex');
  view.close();
  view.close();
  await reopen();
  assert.equal(asked(), 0);
  view.close();
  const now = Date.now();
  t.mock.method(Date, 'now', () => now + 11 * 60_000);
  view.close();
  assert.equal(asked(), 0);
  await reopen();
  assert.equal(asked(), 1);
  await reply('tool-models', list('model-b'));
  assert.ok(models('title-model').includes('model-b'));
});

test('Settings reads or joins a request that started while it was closed', async t => {
  const { nodes, view, reopen, reply, list, models, asked, openEditor } = await modelSetup('codex');
  const now = Date.now();
  t.mock.method(Date, 'now', () => now + 11 * 60_000);
  // The reply comes while Settings is closed.
  await openEditor();
  assert.equal(asked(), 1);
  nodes['profile-cancel'].onclick();
  view.close();
  await reply('tool-models', list('model-b'));
  await reopen();
  assert.equal(asked(), 0);
  assert.ok(models('title-model').includes('model-b'));
  // The reply comes after Settings opens again.
  t.mock.method(Date, 'now', () => now + 22 * 60_000);
  await openEditor();
  assert.equal(asked(), 1);
  nodes['profile-cancel'].onclick();
  view.close();
  await reopen();
  assert.equal(asked(), 1);
  await reply('tool-models', list('model-c'));
  assert.ok(models('title-model').includes('model-c'));
});

test('a reply from before a CLI path change does not return to the menus', async t => {
  const { nodes, view, pending, reply, type, reopen, list, models, asked, openEditor } = await modelSetup('codex');
  view.close();
  const now = Date.now();
  t.mock.method(Date, 'now', () => now + 11 * 60_000);
  // The visible title picker asks again. The user saves a new CLI path before the reply.
  await reopen();
  assert.equal(asked(), 1);
  document.getElementById('tool-edit-builtin-codex').onclick();
  type('tool-path', '/opt/new/codex');
  nodes['tool-editor'].onsubmit(event);
  await tick();
  await reply('settings-save');
  for (const operation of ['title-tools', 'tool-check']) {
    const titles = { tools: [{ id: 'codex', name: 'Codex', command: 'codex exec -', type: 'codex', model: '', effort: '' }], sample: 'Sample' };
    if (pending.some(call => call.request.operation === operation)) await reply(operation, operation === 'tool-check' ? { installed: {} } : titles);
  }
  // The reply for the earlier program comes. The picker asks for the list of the new
  // program instead.
  await reply('tool-models', list('model-old'));
  assert.ok(!models('title-model').includes('model-old'));
  assert.equal(asked(), 1);
  await reply('tool-models', list('model-new'));
  assert.ok(models('title-model').includes('model-new'));
  // The profile editor has the new list.
  await openEditor();
  assert.equal(asked(), 0);
  assert.ok(!models('profile-model').includes('model-old'));
  assert.ok(models('profile-model').includes('model-new'));
});

test('closed Settings asks for no list at a new plugin revision, and asks when it opens', async () => {
  const { nodes, view, reopen, asked, openEditor } = await modelSetup('codex');
  await openEditor();
  nodes['profile-cancel'].onclick();
  view.close();
  await applyPluginsRevision(server, 50, async () => ({ revision: 50, plugins: allPlugins() }));
  assert.equal(asked(), 0);
  assert.equal(nodes['title-model-help'].textContent, '');
  assert.equal(nodes['profile-model-help'].textContent, '');
  // The pickers of earlier tests stay in the module, and they share its lists. Drop their
  // requests.
  forgetModelLists();
  await reopen();
  assert.equal(asked(), 1);
});

test('a picker keeps the last list when it joins a request that fails, and after two failed requests', async t => {
  const { nodes, view, reopen, fail, models, asked, openEditor } = await modelSetup('codex');
  view.close();
  const now = Date.now();
  t.mock.method(Date, 'now', () => now + 11 * 60_000);
  // The profile editor joins the request of the title picker, and keeps list A.
  await reopen();
  assert.equal(asked(), 1);
  await openEditor();
  assert.equal(asked(), 1);
  assert.ok(models('profile-model').includes('model-a'));
  assert.equal(nodes['profile-model-help'].textContent, '');
  await fail('tool-models', 'offline');
  assert.ok(models('profile-model').includes('model-a'));
  assert.ok(models('title-model').includes('model-a'));
  assert.match(nodes['profile-model-help'].textContent, /^offline/);
  // A refresh during a request, and two failures.
  nodes['profile-cancel'].onclick();
  view.close();
  await reopen();
  await openEditor();
  nodes['profile-model-refresh'].onclick();
  assert.equal(asked(), 2);
  await fail('tool-models', 'offline');
  await fail('tool-models', 'offline');
  nodes['profile-cancel'].onclick();
  await openEditor();
  assert.ok(models('profile-model').includes('model-a'));
  assert.ok(models('title-model').includes('model-a'));
});

// The rows of the Prompts card, as name and text, in the blocks of the top level and of
// each group.
const promptRows = nodes => nodes['settings-prompt-groups'].children.flatMap(block =>
  block.children.filter(row => row.className.startsWith('prompt-row')).map(row => row.children.slice(0, 2).map(cell => cell.textContent)));
// The blocks of the Prompts card, as the heading and the names of the prompts.
const promptBlocks = nodes => nodes['settings-prompt-groups'].children.map(block => [block.children[0].children[0].textContent,
  ...block.children.filter(row => row.className.startsWith('prompt-row')).map(row => row.children[0].textContent)]);

test('Add prompt saves a new prompt at the end, and an edit saves only the changed field', async () => {
  const { nodes, view, pending, reply, type } = await setup();
  assert.deepEqual(promptRows(nodes), [['Review PR', 'Review PR #'], ['Run checks', 'Run make test.']]);
  document.getElementById('prompt-add-top-level').onclick();
  assert.ok(nodes['prompt-editor-dialog'].open);
  assert.equal(nodes['prompt-editor-title'].textContent, 'New prompt');
  assert.equal(nodes['prompt-group'].value, '');
  assert.equal(document.activeElement, nodes['prompt-name']);
  // An empty entry does not save, and a name that differs only in case is taken.
  nodes['prompt-editor'].onsubmit(event);
  assert.equal(nodes['prompt-editor-error'].textContent, 'Enter a name.');
  type('prompt-name', ' review pr ');
  type('prompt-text', 'Other text');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: New prompt');
  nodes['prompt-editor'].onsubmit(event);
  assert.match(nodes['prompt-editor-error'].textContent, /Another prompt has this name/);
  assert.equal(document.activeElement, nodes['prompt-name']);
  type('prompt-name', ' Summarize ');
  type('prompt-text', 'Summarize the branch.\r\nList the risks.');
  nodes['prompt-editor'].onsubmit(event);
  await tick();
  const added = await reply('settings-save');
  assert.deepEqual(added.settings.prompts.map(prompt => [prompt.name, prompt.text]),
    [['Review PR', 'Review PR #'], ['Run checks', 'Run make test.'], ['Summarize', 'Summarize the branch.\nList the risks.']]);
  assert.ok(added.settings.prompts[2].id);
  assert.ok(!nodes['prompt-editor-dialog'].open);
  assert.equal(nodes['settings-status'].textContent, '');
  assert.equal(document.activeElement.id, `prompt-edit-${added.settings.prompts[2].id}`);

  // Another view renames the first prompt while this view edits its text. The save
  // keeps the new name, because this edit changed only the text.
  document.getElementById('prompt-edit-p1').onclick();
  assert.equal(nodes['prompt-editor-title'].textContent, 'Edit of Review PR');
  assert.equal(nodes['prompt-name'].value, 'Review PR');
  type('prompt-text', 'Review pull request #');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Edit of Review PR');
  nodes['prompt-editor'].onsubmit(event);
  await tick();
  const renamed = structuredClone(view.saves.saved);
  renamed.revision += 1;
  renamed.prompts[0].name = 'Review';
  // The first save fails with a revision conflict. The view reads the latest settings
  // and applies the edit again.
  const index = pending.findIndex(call => call.request.operation === 'settings-save');
  pending.splice(index, 1)[0].reject(new ConnectionError('settings changed', false, true));
  await tick();
  await reply('settings-get', renamed);
  const edited = await reply('settings-save');
  assert.deepEqual(edited.settings.prompts[0], { id: 'p1', name: 'Review', text: 'Review pull request #', group: '' });
});

test('a prompt moves, a removal asks first, and a failure after Done gives a toast', async () => {
  const { nodes, view, toasts, reply, fail, reopen } = await setup();
  assert.ok(document.getElementById('prompt-move-up-p1').disabled);
  assert.ok(document.getElementById('prompt-move-down-p2').disabled);
  document.getElementById('prompt-move-down-p1').onclick();
  await tick();
  assert.deepEqual((await reply('settings-save')).settings.prompts.map(prompt => prompt.id), ['p2', 'p1']);
  assert.deepEqual(promptRows(nodes), [['Run checks', 'Run make test.'], ['Review PR', 'Review PR #']]);

  document.getElementById('prompt-remove-p2').onclick();
  assert.ok(nodes['prompt-remove-dialog'].open);
  assert.match(nodes['prompt-remove-summary'].textContent, /“Run checks” leaves the ＋ menu of every session/);
  nodes['prompt-remove-form'].onsubmit(event);
  await tick();
  assert.ok(!nodes['prompt-remove-dialog'].open);
  assert.deepEqual((await reply('settings-save')).settings.prompts.map(prompt => prompt.id), ['p1']);

  // The user clicks Done before the reply of a removal. The error goes to a toast.
  document.getElementById('prompt-remove-p1').onclick();
  nodes['prompt-remove-form'].onsubmit(event);
  await tick();
  view.close();
  await fail('settings-save', 'database is locked');
  assert.deepEqual(toasts, [['The removal of “Review PR” did not save.', 'database is locked']]);
  assert.ok(nodes['prompt-error'].hidden);

  // Done discards an open editor, and the last prompt goes.
  await reopen();
  document.getElementById('prompt-edit-p1').onclick();
  assert.ok(nodes['prompt-editor-dialog'].open);
  view.close();
  assert.ok(!nodes['prompt-editor-dialog'].open);
  assert.ok(!view.unsaved);
  await reopen();
  document.getElementById('prompt-remove-p1').onclick();
  nodes['prompt-remove-form'].onsubmit(event);
  await tick();
  await reply('settings-save');
  assert.deepEqual(promptRows(nodes), []);
  assert.deepEqual(nodes['settings-prompt-groups'].children[0].children.map(child => child.className), ['prompt-group-head', 'prompt-add-row']);
});

test('a group gets its own block, and its Add prompt adds a prompt to the end of the group', async () => {
  const { nodes, reply, type } = await setup();
  nodes['prompt-group-add'].onclick();
  assert.ok(nodes['prompt-group-dialog'].open);
  assert.equal(nodes['prompt-group-title'].textContent, 'New group');
  nodes['prompt-group-form'].onsubmit(event);
  assert.equal(nodes['prompt-group-error'].textContent, 'Enter a name.');
  type('prompt-group-name', ' Tests ');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: New group');
  nodes['prompt-group-form'].onsubmit(event);
  await tick();
  const added = await reply('settings-save');
  const group = added.settings.promptGroups[0];
  assert.equal(group.name, 'Tests');
  assert.ok(!nodes['prompt-group-dialog'].open);
  assert.deepEqual(promptBlocks(nodes), [['Top level', 'Review PR', 'Run checks'], ['Tests']]);
  // An empty block has only its Add prompt.
  assert.deepEqual(nodes['settings-prompt-groups'].children[1].children.map(child => child.className), ['prompt-group-head', 'prompt-add-row']);
  // The new group has no prompts, so the focus goes to its Add prompt. Its first and
  // only group cannot move.
  assert.equal(document.activeElement.id, `prompt-add-group-${group.id}`);
  assert.ok(document.getElementById(`prompt-group-move-up-${group.id}`).disabled);
  assert.ok(document.getElementById(`prompt-group-move-down-${group.id}`).disabled);

  document.activeElement.onclick();
  assert.equal(nodes['prompt-group'].value, group.id);
  assert.deepEqual(nodes['prompt-group'].children.map(option => option.text), ['None (top level)', 'Tests', 'New group…']);
  type('prompt-name', 'Race');
  type('prompt-text', 'Run go test -race ./...');
  nodes['prompt-editor'].onsubmit(event);
  await tick();
  const prompt = (await reply('settings-save')).settings.prompts[2];
  assert.deepEqual({ ...prompt, id: '' }, { id: '', name: 'Race', text: 'Run go test -race ./...', group: group.id });
  assert.deepEqual(promptBlocks(nodes), [['Top level', 'Review PR', 'Run checks'], ['Tests', 'Race']]);

  // An edit moves Run checks to the group, at its end. Its ↑ then moves it above Race.
  document.getElementById('prompt-edit-p2').onclick();
  nodes['prompt-group'].value = group.id;
  nodes['prompt-group'].onchange();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Edit of Run checks');
  nodes['prompt-editor'].onsubmit(event);
  await tick();
  await reply('settings-save');
  assert.deepEqual(promptBlocks(nodes), [['Top level', 'Review PR'], ['Tests', 'Race', 'Run checks']]);
  assert.ok(document.getElementById('prompt-move-up-p1').disabled && document.getElementById('prompt-move-down-p1').disabled);
  document.getElementById('prompt-move-up-p2').onclick();
  await tick();
  await reply('settings-save');
  assert.deepEqual(promptBlocks(nodes), [['Top level', 'Review PR'], ['Tests', 'Run checks', 'Race']]);
});

test('the prompt editor can add a group, and a rename keeps the prompts of the group', async () => {
  const { nodes, reply, type } = await setup();
  document.getElementById('prompt-edit-p1').onclick();
  nodes['prompt-group'].value = '\u0000new';
  nodes['prompt-group'].onchange();
  assert.ok(!nodes['prompt-new-group-field'].hidden);
  assert.equal(document.activeElement, nodes['prompt-new-group']);
  // The new group needs a name.
  nodes['prompt-editor'].onsubmit(event);
  assert.equal(nodes['prompt-editor-error'].textContent, 'Enter a name.');
  assert.equal(document.activeElement, nodes['prompt-new-group']);
  type('prompt-new-group', 'Reviews');
  nodes['prompt-editor'].onsubmit(event);
  await tick();
  const saved = (await reply('settings-save')).settings;
  const group = saved.promptGroups[0];
  assert.equal(group.name, 'Reviews');
  assert.equal(saved.prompts.find(prompt => prompt.id === 'p1').group, group.id);
  assert.deepEqual(promptBlocks(nodes), [['Top level', 'Run checks'], ['Reviews', 'Review PR']]);

  document.getElementById(`prompt-group-rename-${group.id}`).onclick();
  assert.equal(nodes['prompt-group-title'].textContent, 'Rename of Reviews');
  assert.equal(nodes['prompt-group-name'].value, 'Reviews');
  type('prompt-group-name', 'Code review');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Rename of Reviews');
  nodes['prompt-group-form'].onsubmit(event);
  await tick();
  const renamed = (await reply('settings-save')).settings;
  assert.deepEqual(renamed.promptGroups, [{ id: group.id, name: 'Code review' }]);
  assert.deepEqual(renamed.prompts, saved.prompts);
  assert.equal(document.activeElement.id, `prompt-group-rename-${group.id}`);
});

test('a group removal keeps the prompts first, and the other choice names and removes them', async () => {
  const groups = [{ id: 'g', name: 'Git' }, { id: 't', name: 'Tests' }];
  const prompts = [
    { id: 'p1', name: 'Review PR', text: 'Review PR #', group: '' },
    { id: 'c', name: 'Commit', text: 'Commit.', group: 'g' },
    { id: 'b', name: 'Rebase', text: 'Rebase.', group: 'g' },
    { id: 'r', name: 'Race', text: 'Race.', group: 't' },
  ];
  const { nodes, view, reply } = await setup();
  view.saves.update({ ...view.saves.saved, revision: view.saves.saved.revision + 1, prompts, promptGroups: groups });
  view.render();
  assert.deepEqual(promptBlocks(nodes), [['Top level', 'Review PR'], ['Git', 'Commit', 'Rebase'], ['Tests', 'Race']]);

  document.getElementById('prompt-group-remove-g').onclick();
  assert.ok(nodes['prompt-group-remove-dialog'].open);
  assert.equal(nodes['prompt-group-remove-title'].textContent, 'Remove “Git”?');
  assert.ok(nodes['prompt-group-keep'].checked && !nodes['prompt-group-drop'].checked);
  assert.equal(document.activeElement, nodes['prompt-group-keep']);
  assert.equal(nodes['prompt-group-keep-text'].textContent, 'Move its 2 prompts to');
  assert.deepEqual(nodes['prompt-group-destination'].children.map(option => option.text), ['Top level', 'Tests']);
  assert.equal(nodes['prompt-group-drop-names'].textContent, 'Commit, Rebase');
  assert.equal(nodes['prompt-group-remove-submit'].className, 'primary');
  // A choice of a destination selects Keep. The prompts go to the end of Tests.
  nodes['prompt-group-drop'].checked = true;
  nodes['prompt-group-keep'].checked = false;
  nodes['prompt-group-drop'].onchange();
  assert.match(nodes['prompt-group-remove-submit'].className, /danger-action/);
  // A focus on the list selects the move too, because a choice of the selected place
  // has no change event.
  nodes['prompt-group-destination'].onfocus();
  assert.ok(nodes['prompt-group-keep'].checked && !nodes['prompt-group-drop'].checked);
  assert.equal(nodes['prompt-group-remove-submit'].className, 'primary');
  nodes['prompt-group-drop'].checked = true;
  nodes['prompt-group-keep'].checked = false;
  nodes['prompt-group-drop'].onchange();
  nodes['prompt-group-destination'].value = 't';
  nodes['prompt-group-destination'].onchange();
  assert.ok(nodes['prompt-group-keep'].checked);
  assert.equal(nodes['prompt-group-remove-submit'].className, 'primary');
  nodes['prompt-group-remove-form'].onsubmit(event);
  await tick();
  const kept = (await reply('settings-save')).settings;
  assert.deepEqual(kept.promptGroups, [{ id: 't', name: 'Tests' }]);
  assert.deepEqual(kept.prompts.map(prompt => `${prompt.id}:${prompt.group}`), ['p1:', 'r:t', 'c:t', 'b:t']);

  // The other choice removes the listed prompts with the group.
  document.getElementById('prompt-group-remove-t').onclick();
  nodes['prompt-group-keep'].checked = false;
  nodes['prompt-group-drop'].checked = true;
  nodes['prompt-group-drop'].onchange();
  assert.equal(nodes['prompt-group-drop-names'].textContent, 'Race, Commit, Rebase');
  nodes['prompt-group-remove-form'].onsubmit(event);
  await tick();
  const dropped = (await reply('settings-save')).settings;
  assert.deepEqual(dropped.promptGroups, []);
  assert.deepEqual(dropped.prompts.map(prompt => prompt.id), ['p1']);
});

test('refreshPlugins updates the Automatic titles dropdown when external title plugins change', async () => {
  const { nodes, view, reply } = await setup([
    { id: 'codex', name: 'Codex', origin: 'builtin', command: 'codex exec' },
    { id: 'apple', name: 'Apple', origin: 'builtin', command: '/usr/bin/fm respond' },
  ]);
  assert.deepEqual(nodes['title-tool'].children.map(option => option.value), ['none', 'codex', 'apple']);

  const refresh = view.refreshPlugins();
  await tick();
  await reply('settings-get', { ...saved, revision: 5 });
  await reply('title-tools', {
    tools: [
      { id: 'codex', name: 'Codex', origin: 'builtin', command: 'codex exec' },
      { id: 'apple', name: 'Apple', origin: 'builtin', command: '/usr/bin/fm respond' },
      { id: 'acme/titler', name: 'Fast Titler', origin: 'external', command: '/usr/local/bin/titler' },
    ],
    sample: 'Sample',
  });
  await reply('tool-check', { installed: { codex: true, apple: false, 'acme/titler': true } });
  await refresh;
  assert.deepEqual(nodes['title-tool'].children.map(option => option.value), ['none', 'codex', 'apple', 'acme/titler']);
  // An external plugin shows its ID, and a missing CLI says so.
  assert.deepEqual(nodes['title-tool'].children.map(option => option.text), ['None', 'Codex', 'Apple (not found)', 'Fast Titler (acme/titler)']);
});

test('the note of an external title plugin tells when the plugin gets the message in its arguments', async () => {
  const { nodes, view } = await setup([{ id: 'acme/titler', name: 'Fast Titler', origin: 'external', command: 'titler --prompt="$(cat)"' }]);
  const titler = { id: 'acme/titler', name: 'Acme Titler', origin: 'external', program: 'titler', hasTitle: true };
  const shownNotes = () => nodes['title-notes'].children.filter(note => !note.hidden).map(note => note.id);
  setPlugins([...fixturePlugins, { ...titler, titleInArguments: true }], 2);
  view.saves.update({ ...view.saves.saved, revision: 9, titleTool: 'acme/titler' });
  assert.deepEqual(shownNotes(), ['title-note-external']);
  assert.ok(!nodes['title-note-arguments'].hidden);
  setPlugins([...fixturePlugins, titler], 3);
  view.saves.update({ ...view.saves.saved, revision: 10 });
  assert.deepEqual(shownNotes(), ['title-note-external']);
  assert.ok(nodes['title-note-arguments'].hidden);
});

test('the categories show one pane each, and Manage prompts opens Prompts', async () => {
  const { nodes, view } = await setup();
  const panes = () => ['general', 'sessions', 'prompts', 'server'].filter(name => !nodes[`settings-pane-${name}`].hidden);
  // General is the first category, and it shows first.
  assert.deepEqual(panes(), ['general']);
  nodes['settings-scroll'].scrollTop = 300;
  nodes['settings-cat-server'].onclick();
  assert.deepEqual(panes(), ['server']);
  assert.equal(nodes['settings-cat-server'].getAttribute('aria-current'), 'page');
  assert.equal(nodes['settings-cat-general'].getAttribute('aria-current'), 'false');
  assert.equal(nodes['settings-scroll'].scrollTop, 0);
  // The ＋ menu of the message editor opens the Prompts card.
  view.revealPrompts();
  assert.deepEqual(panes(), ['prompts']);
  assert.equal(document.activeElement, nodes['settings-prompts-title']);
  // A close keeps the category for the next open.
  view.close();
  assert.deepEqual(panes(), ['prompts']);
});

test('the rows mark the default tool and the title tool, and their quick actions select them', async () => {
  const codexTitle = { id: 'codex', name: 'Codex', origin: 'builtin', command: 'codex exec --model gpt-6-luna -c model_reasoning_effort=low -', type: 'codex', model: 'gpt-6-luna', effort: 'low' };
  const appleTitle = { id: 'apple', name: 'Apple', origin: 'builtin', command: '/usr/bin/fm respond' };
  const codex = { id: 'builtin-codex', name: 'Codex', command: 'codex --no-alt-screen', type: 'codex', origin: 'builtin', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const { nodes, pending, reply, view } = await setup([codexTitle, appleTitle]);
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [codex, agent], defaultTool: '', titleTool: 'apple' });
  const rows = nodes['settings-tools'].textContent;
  assert.match(rows, /ShellDEFAULT/);
  // Apple makes only titles. Its row has no switch, and its name is the name of the
  // title tool.
  assert.match(rows, /Title only—AppleTITLESNOT FOUND\/usr\/bin\/fm/);
  assert.equal(document.getElementById('tool-switch-title-apple'), null);
  // Set default shows for each tool that is on and is not the default tool.
  assert.equal(document.getElementById('tool-default-shell'), null);
  assert.equal(document.getElementById('tool-default-a').className, 'quick');
  document.getElementById('tool-default-a').onclick();
  await tick();
  const request = await reply('settings-save');
  assert.equal(request.settings.defaultTool, 'a');
  assert.match(nodes['settings-tools'].textContent, /AgentDEFAULT/);
  assert.ok(document.getElementById('tool-default-shell'));

  // The panel of Apple shows its command and its note.
  assert.ok(!nodes['title-panel'].hidden);
  assert.deepEqual(nodes['title-notes'].children.filter(note => !note.hidden).map(note => note.id), ['title-note-apple']);
  // Use for titles selects Codex as the list does. Codex waits for Save and test.
  assert.equal(document.getElementById('tool-titles-title-apple'), null, 'Apple is the title tool');
  document.getElementById('tool-titles-builtin-codex').onclick();
  await tick();
  assert.equal(nodes['title-tool'].value, 'codex');
  assert.ok(!pending.some(call => call.request.operation === 'title-tool-set'));
  assert.ok(!nodes['title-model-save'].hidden);
  assert.equal(document.activeElement, nodes['title-model-save']);
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Automatic titles');
  assert.deepEqual(nodes['title-notes'].children.filter(note => !note.hidden).map(note => note.id), ['title-note-codex']);
  // Cancel shows the saved title tool again.
  assert.ok(!nodes['title-cancel'].hidden);
  nodes['title-cancel'].onclick();
  assert.equal(nodes['title-tool'].value, 'apple');
  assert.ok(nodes['title-model-save'].hidden && nodes['title-cancel'].hidden);
  assert.equal(nodes['settings-status'].textContent, '');

  // A selection of the saved tool after another tool shows it again, with nothing to
  // save.
  nodes['title-tool'].value = 'codex';
  nodes['title-tool'].onchange();
  nodes['title-tool'].value = 'apple';
  nodes['title-tool'].onchange();
  assert.equal(nodes['settings-status'].textContent, '');
  assert.ok(nodes['title-cancel'].hidden && !nodes['title-test'].hidden);
  // None hides the panel.
  nodes['title-tool'].value = 'none';
  nodes['title-tool'].onchange();
  await tick();
  await reply('title-tool-set', { settings: { ...view.saves.saved, revision: view.saves.saved.revision + 1, titleTool: 'none' }, title: '' });
  assert.ok(nodes['title-panel'].hidden);
});

test('Add tool installs a CLI plugin after the server checks its manifest', async t => {
  const { nodes, pending, reply, type, view, plugins, savedPlugins } = await setup();
  nodes['tool-add'].onclick();
  assert.ok(nodes['tool-editor'].hidden && !nodes['plugin-editor'].hidden);
  assert.equal(document.activeElement, nodes['plugin-json']);
  assert.ok(nodes['plugin-submit'].disabled);
  t.mock.timers.enable({ apis: ['setTimeout'] });
  // Text that is not JSON gives an error, and no request.
  type('plugin-json', '{"apiVersion": 2,');
  t.mock.timers.tick(300);
  assert.match(nodes['plugin-editor-error'].textContent, /^The manifest is not valid JSON: /);
  // The check waits for a pause in the typing.
  const manifest = { apiVersion: 2, id: 'acme/agent', name: 'Acme Agent', program: 'acme', models: { source: 'command', command: 'acme models' }, terminal: { args: ['chat'], model: { args: ['--model', '{model}'] } } };
  const manifestText = '  ' + JSON.stringify(manifest, null, 2) + '\n';
  type('plugin-json', manifestText);
  assert.ok(nodes['plugin-editor-error'].hidden);
  t.mock.timers.tick(299);
  assert.ok(!pending.some(call => call.request.operation === 'plugin-check'));
  t.mock.timers.tick(1);
  t.mock.timers.reset();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: New plugin');
  // The list names startup steps, because such a plugin types in the terminal.
  const descriptor = { id: 'acme/agent', name: 'Acme Agent', origin: 'external', program: 'acme', hasSession: true, models: { source: 'command' }, startupSteps: true };
  const check = await reply('plugin-check', { plugin: descriptor, session: 'acme chat', models: 'acme models' });
  assert.equal(check.plugin, manifestText);
  assert.equal(nodes['plugin-preview'].textContent, 'PluginAcme Agent (acme/agent)SupportsSessions, models, startup stepsSession commandacme chatModel list commandacme models');
  assert.ok(!nodes['plugin-preview'].hidden);
  assert.ok(!nodes['plugin-enable-field'].hidden && nodes['plugin-enable'].checked);
  assert.ok(nodes['plugin-reset-field'].hidden);
  assert.equal(nodes['plugin-submit'].textContent, 'Install plugin');
  assert.ok(!nodes['plugin-submit'].disabled);

  // Install sends the checked manifest. The new tool is on.
  nodes['plugin-editor'].onsubmit(event);
  await tick();
  assert.equal(nodes['settings-status'].textContent, 'Saving…');
  assert.ok(nodes['plugin-json'].disabled && nodes['plugin-submit'].disabled);
  const tool = { id: 'plugin-acme/agent', name: 'Acme Agent', command: 'acme chat', type: 'acme/agent', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' };
  plugins.revision = 2;
  plugins.plugins = [...fixturePlugins, descriptor];
  const add = await reply('plugin-add', { settings: { ...view.saves.saved, revision: 5, tools: [...view.saves.saved.tools, tool], plugins: [manifest] }, added: true, pluginsRevision: 2 });
  assert.deepEqual({ ...add, protocol: undefined }, { operation: 'plugin-add', plugin: manifestText, enable: true, resetInvalidDefaults: false, protocol: undefined });
  // The views of the saved settings, such as the Usage button, see the new plugin.
  assert.ok(savedPlugins.at(-1).includes('acme/agent'));
  await reply('title-tools', { tools: [], sample: 'Sample' });
  await tick();
  assert.ok(!nodes['tool-editor-dialog'].open);
  assert.match(nodes['settings-tools'].textContent, /Acme AgentPLUGIN.*acme\/agent/);
  assert.equal(document.activeElement, document.getElementById('tool-edit-plugin-acme/agent'));
  assert.equal(nodes['settings-status'].textContent, '');
  await reply('tool-check', { installed: { 'acme/agent': true } });
  assert.doesNotMatch(nodes['settings-tools'].textContent, /Acme AgentPLUGINNOT FOUND/);
});

test('the manifest of an installed plugin updates, and an update that makes a profile invalid waits for a reset', async t => {
  const manifest = { apiVersion: 2, id: 'acme/demo', name: 'Acme Demo', program: 'acme-demo', permissions: [{ id: 'safe', label: 'Safe' }], terminal: { permissions: { safe: { args: ['--safe'] } } } };
  const careful = { id: 'careful', name: 'Careful', model: '', effort: '', permission: 'safe' };
  const tool = { id: 'plugin-acme/demo', name: 'Acme Demo', command: 'acme-demo', type: 'acme/demo', origin: 'external', profiles: [careful], defaultProfile: 'careful', enabled: true, path: '', firstMessage: 'manual' };
  const { nodes, reply, type, view } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [tool, agent], plugins: [manifest] });
  // Edit of an external plugin tool can open its manifest or remove the plugin.
  document.getElementById('tool-edit-plugin-acme/demo').onclick();
  assert.ok(!nodes['tool-plugin-actions'].hidden);
  nodes['tool-manifest'].onclick();
  assert.equal(nodes['tool-editor-title'].textContent, 'Manifest of Acme Demo');
  assert.ok(nodes['tool-editor'].hidden && !nodes['plugin-editor'].hidden);
  assert.equal(nodes['plugin-json'].value, JSON.stringify(manifest, null, 2));
  assert.equal(nodes['settings-status'].textContent, '');
  await reply('plugin-check', { plugin: fixturePlugins[4], update: true, session: 'acme-demo' });
  assert.equal(nodes['plugin-submit'].textContent, 'Update plugin');
  // An update keeps the switch of the tool.
  assert.ok(nodes['plugin-enable-field'].hidden);

  const update = { apiVersion: 2, id: 'acme/demo', name: 'Acme Demo', program: 'acme-demo', terminal: {} };
  t.mock.timers.enable({ apis: ['setTimeout'] });
  type('plugin-json', JSON.stringify(update));
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Manifest of Acme Demo');
  t.mock.timers.tick(300);
  t.mock.timers.reset();
  await reply('plugin-check', { plugin: { ...fixturePlugins[4], permissions: undefined }, update: true, session: 'acme-demo',
    reset: 'updated manifest invalidates the saved profiles "Careful" of "Acme Demo"; reset invalid defaults to clear their invalid choices' });
  assert.equal(nodes['plugin-reset-reason'].textContent, 'Updated manifest invalidates the saved profiles "Careful" of "Acme Demo"; reset invalid defaults to clear their invalid choices.');
  assert.ok(!nodes['plugin-reset-field'].hidden);
  assert.ok(nodes['plugin-submit'].disabled, 'the update waits for Reset invalid defaults');
  nodes['plugin-reset'].checked = true;
  nodes['plugin-reset'].onchange();
  assert.ok(!nodes['plugin-submit'].disabled);
  // An edit that gives another reason clears the selection, so a reset applies only to
  // the reasons that the user read.
  const reason = 'updated manifest invalidates the saved profiles "Careful" of "Acme Demo"; reset invalid defaults to clear their invalid choices';
  const check = async (text, reset) => {
    t.mock.timers.enable({ apis: ['setTimeout'] });
    type('plugin-json', text);
    t.mock.timers.tick(300);
    t.mock.timers.reset();
    await reply('plugin-check', { plugin: { ...fixturePlugins[4], permissions: undefined }, update: true, session: 'acme-demo', reset });
  };
  await check(JSON.stringify({ ...update, title: {} }), `${reason.split(';')[0]}; updated manifest removes title support; reset invalid defaults to clear their invalid choices and reset automatic titles to none`);
  assert.equal(nodes['plugin-reset'].checked, false);
  assert.ok(nodes['plugin-submit'].disabled);
  await check(JSON.stringify(update), reason);
  assert.equal(nodes['plugin-reset'].checked, false);
  nodes['plugin-reset'].checked = true;
  nodes['plugin-reset'].onchange();
  assert.ok(!nodes['plugin-submit'].disabled);
  nodes['plugin-editor'].onsubmit(event);
  await tick();
  const add = await reply('plugin-add', { settings: { ...view.saves.saved, revision: 10, tools: [{ ...tool, profiles: [{ ...careful, permission: '' }] }, agent], plugins: [update] }, added: false, pluginsRevision: 2 });
  assert.equal(add.plugin, JSON.stringify(update));
  assert.equal(add.enable, false);
  assert.equal(add.resetInvalidDefaults, true);
});

test('Remove of a plugin asks first, and it names the default tool and the title tool that change', async () => {
  const titler = { apiVersion: 2, id: 'acme/titler', name: 'Acme Titler', program: 'titler', title: {} };
  const demo = { apiVersion: 2, id: 'acme/demo', name: 'Acme Demo', program: 'acme-demo', terminal: {} };
  const tool = { id: 'plugin-acme/demo', name: 'Acme Demo', command: 'acme-demo', type: 'acme/demo', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' };
  const { nodes, pending, reply, view, plugins } = await setup([{ id: 'acme/titler', name: 'Fast Titler', origin: 'external', command: 'titler' }]);
  const titlerPlugin = { id: 'acme/titler', name: 'Acme Titler', origin: 'external', program: 'titler', hasTitle: true };
  setPlugins([...fixturePlugins, titlerPlugin], 2);
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [tool, agent], plugins: [demo, titler], defaultTool: 'plugin-acme/demo', titleTool: 'acme/titler' });
  // An external plugin that makes only titles has Edit, for its manifest, and Remove.
  assert.match(nodes['settings-tools'].textContent, /Title only—Apple Foundation Models.*—Fast TitlerPLUGINTITLESNOT FOUNDacme\/titlertitlerEditRemove$/);
  document.getElementById('tool-remove-title-acme/titler').onclick();
  assert.ok(nodes['tool-remove-dialog'].open);
  assert.equal(nodes['tool-remove-summary'].textContent, 'bbflow removes the plugin “Acme Titler” (acme/titler) and its settings. A removal has no undo.');
  assert.ok(nodes['tool-remove-default'].hidden);
  assert.equal(nodes['tool-remove-titles'].textContent, '“Fast Titler” makes the automatic titles. After the removal, automatic titles are off.');
  assert.ok(!nodes['tool-remove-titles'].hidden);
  nodes['cancel-tool-remove'].onclick();

  // The removal of the default tool names the next default tool.
  document.getElementById('tool-remove-plugin-acme/demo').onclick();
  assert.match(nodes['tool-remove-summary'].textContent, /A draft that uses it cannot start until you choose another tool or add the plugin again\./);
  assert.equal(nodes['tool-remove-default'].textContent, '“Acme Demo” is the default tool. After the removal, Shell is the default tool.');
  assert.ok(nodes['tool-remove-titles'].hidden);
  nodes['tool-remove-form'].onsubmit(event);
  await tick();
  assert.ok(!nodes['tool-remove-dialog'].open);
  plugins.revision = 3;
  plugins.plugins = [...fixturePlugins.filter(plugin => plugin.id !== 'acme/demo'), titlerPlugin];
  const removal = await reply('plugin-remove', { settings: { ...view.saves.saved, revision: 10, tools: [agent], plugins: [titler], defaultTool: '' }, name: 'Acme Demo', pluginsRevision: 3 });
  assert.equal(removal.pluginId, 'acme/demo');
  await reply('title-tools', { tools: [{ id: 'acme/titler', name: 'Fast Titler', origin: 'external', command: 'titler' }], sample: 'Sample' });
  assert.doesNotMatch(nodes['settings-tools'].textContent, /Acme Demo/);
  assert.ok(pending.some(call => call.request.operation === 'tool-check'));
});

// The groups of the Profiles card, as the name of the tool, the default profile, and the
// name and the choices of each profile.
const profileGroups = nodes => nodes['settings-profile-groups'].children.map(group => {
  const [head, ...rest] = group.children;
  const select = head.children[1].children[0];
  return [head.children[0].textContent, select.value,
    ...rest.filter(row => row.className.startsWith('prompt-row')).map(row => `${row.children[0].textContent}: ${row.children[1].textContent}`)];
});

test('the Profiles card has a group for each tool with options, and it adds, edits, moves, and removes profiles', async () => {
  const daily = { id: 'daily', name: 'Daily', model: 'opus', effort: 'high', permission: 'auto' };
  const tool = (id, name, type, origin, profiles = [], defaultProfile = '') => ({ id, name, command: type, type, origin, profiles, defaultProfile, enabled: true, path: '', firstMessage: 'manual' });
  const codex = tool('builtin-codex', 'Codex', 'codex', 'builtin');
  const claude = tool('builtin-claude', 'Claude Code', 'claude', 'builtin', [daily], 'daily');
  const tools = [codex, claude, tool('builtin-agy', 'Antigravity', 'agy', 'builtin'), tool('plugin-acme/demo', 'Acme Demo', 'acme/demo', 'external'),
    tool('plugin-acme/local', 'Acme Local', 'acme/local', 'external'), agent];
  const { nodes, view, reply, type, reopen } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools });
  // A tool without models and permission modes has no group. The
  // groups have the order of the names.
  assert.deepEqual(profileGroups(nodes), [['Acme Demo', ''], ['Antigravity', ''], ['Claude Code', 'daily', 'Daily: opus · High · Auto'], ['Codex', '']]);

  // Add profile of Codex opens the editor with the CLI defaults and the command.
  document.getElementById('profile-add-builtin-codex').onclick();
  await tick();
  assert.ok(nodes['profile-editor-dialog'].open);
  assert.equal(nodes['profile-editor-title'].textContent, 'New profile for Codex');
  assert.equal(nodes['profile-submit'].textContent, 'Add profile');
  assert.equal(nodes['profile-command'].textContent, 'codex --no-alt-screen');
  nodes['profile-editor'].onsubmit(event);
  assert.equal(nodes['profile-editor-error'].textContent, 'Enter a name.');
  // The names of two tools can be the same.
  type('profile-name', ' daily ');
  nodes['profile-permission'].value = 'approve-for-me';
  nodes['profile-permission'].onchange();
  await tick();
  assert.equal(nodes['profile-command'].textContent, 'codex --no-alt-screen --approve-for-me');
  assert.equal(nodes['settings-status'].textContent, 'Not saved: New profile for Codex');
  nodes['profile-editor'].onsubmit(event);
  await tick();
  let request = await reply('settings-save');
  const added = request.settings.tools[0].profiles[0];
  assert.deepEqual({ ...added, id: '' }, { id: '', name: 'daily', model: '', effort: '', permission: 'approve-for-me' });
  assert.ok(added.id && !nodes['profile-editor-dialog'].open);
  assert.equal(nodes['settings-status'].textContent, '');
  // The other tools keep their profiles.
  assert.deepEqual(request.settings.tools[1].profiles, [daily]);

  // A name that differs only in case is taken in the same tool.
  document.getElementById('profile-add-builtin-claude').onclick();
  type('profile-name', 'DAILY');
  nodes['profile-editor'].onsubmit(event);
  assert.match(nodes['profile-editor-error'].textContent, /another profile with this name/);
  type('profile-name', 'Plan first');
  nodes['profile-permission'].value = 'plan';
  nodes['profile-permission'].onchange();
  nodes['profile-editor'].onsubmit(event);
  await tick();
  request = await reply('settings-save');
  assert.deepEqual(request.settings.tools[1].profiles.map(profile => profile.name), ['Daily', 'Plan first']);
  const plan = request.settings.tools[1].profiles[1];

  // Edit saves a changed choice. The default profile select saves the default.
  document.getElementById(`profile-edit-builtin-claude-daily`).onclick();
  assert.equal(nodes['profile-editor-title'].textContent, 'Edit of Daily');
  assert.equal(nodes['profile-name'].value, 'Daily');
  nodes['profile-effort'].value = 'max';
  nodes['profile-effort'].onchange();
  assert.equal(nodes['settings-status'].textContent, 'Not saved: Edit of Daily');
  nodes['profile-editor'].onsubmit(event);
  await tick();
  request = await reply('settings-save');
  assert.deepEqual(request.settings.tools[1].profiles[0], { ...daily, effort: 'max' });
  const select = document.getElementById('profile-default-builtin-claude');
  select.value = plan.id;
  select.onchange();
  await tick();
  request = await reply('settings-save');
  assert.equal(request.settings.tools[1].defaultProfile, plan.id);

  // ↑ moves a profile. Remove asks first and names the fallback of the default profile.
  document.getElementById(`profile-move-up-builtin-claude-${plan.id}`).onclick();
  await tick();
  request = await reply('settings-save');
  assert.deepEqual(request.settings.tools[1].profiles.map(profile => profile.name), ['Plan first', 'Daily']);
  document.getElementById(`profile-remove-builtin-claude-${plan.id}`).onclick();
  assert.ok(nodes['profile-remove-dialog'].open);
  assert.equal(nodes['profile-remove-summary'].textContent, '“Plan first” leaves the Profile row of Claude Code. Drafts and terminals keep their choices. New Claude Code sessions then start with the CLI defaults. A removal has no undo.');
  nodes['profile-remove-form'].onsubmit(event);
  await tick();
  request = await reply('settings-save');
  assert.deepEqual(request.settings.tools[1].profiles.map(profile => profile.name), ['Daily']);
  assert.equal(request.settings.tools[1].defaultProfile, '');
  assert.deepEqual(profileGroups(nodes)[2], ['Claude Code', '', 'Daily: opus · Max · Auto']);

  // Manage… of a draft opens the Sessions category at the group of the tool.
  view.revealProfiles('builtin-codex');
  assert.equal(nodes['settings-cat-sessions'].getAttribute('aria-current'), 'page');
  assert.match(document.getElementById('profile-group-builtin-codex').className, /focus/);
  // A later visit that does not come from Manage… has no highlight.
  view.close();
  await reopen();
  assert.doesNotMatch(document.getElementById('profile-group-builtin-codex').className, /focus/);
});

test('an open profile editor shows the command again after a plugin update', async () => {
  const safe = { id: 'safe', name: 'Safe mode', model: '', effort: '', permission: 'safe' };
  const demo = { id: 'plugin-acme/demo', name: 'Acme Demo', command: 'acme-demo', type: 'acme/demo', origin: 'external', profiles: [safe], defaultProfile: '', enabled: true, path: '', firstMessage: 'argument' };
  const { nodes, view, plugins } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [demo, agent] });
  document.getElementById('profile-edit-plugin-acme/demo-safe').onclick();
  await tick();
  assert.equal(nodes['profile-command'].textContent, 'acme-demo --safe');
  // The update removes the permission modes of Acme Demo, so the server rejects Safe.
  plugins.preview = () => ({ command: 'acme-demo', error: 'Acme Demo has no permission mode "safe"' });
  const updated = fixturePlugins.map(plugin => plugin.id === 'acme/demo' ? { ...plugin, permissions: undefined } : plugin);
  await applyPluginsRevision({}, 50, async () => ({ revision: 50, plugins: updated }));
  await tick();
  assert.ok(nodes['profile-editor-dialog'].open);
  assert.equal(nodes['profile-command'].textContent, 'acme-demo');
  assert.equal(nodes['profile-editor-error'].textContent, 'Acme Demo has no permission mode "safe"');
  assert.ok(!nodes['profile-editor-error'].hidden);
});

test('a tool keeps its profiles in the card after an update of its plugin removed its options', async () => {
  // A reset of the update cleared the permission mode of Ask first, and its plugin has no
  // models and no permission modes now.
  const ask = { id: 'ask', name: 'Ask first', model: '', effort: '', permission: '' };
  const local = { id: 'plugin-acme/local', name: 'Acme Local', command: '/opt/acme/local', type: 'acme/local', origin: 'external', profiles: [ask], defaultProfile: 'ask', enabled: true, path: '', firstMessage: 'manual' };
  const { nodes, view, reply } = await setup();
  view.saves.update({ ...view.saves.saved, revision: 9, tools: [local, agent] });
  assert.deepEqual(profileGroups(nodes), [['Acme Local', 'ask', 'Ask first: CLI defaults']]);
  // The group has no Add profile, because the plugin has no options.
  assert.ok(!document.getElementById('profile-add-plugin-acme/local'));
  const select = document.getElementById('profile-default-plugin-acme/local');
  select.value = '';
  select.onchange();
  await tick();
  let request = await reply('settings-save');
  assert.equal(request.settings.tools[0].defaultProfile, '');
  document.getElementById('profile-remove-plugin-acme/local-ask').onclick();
  nodes['profile-remove-form'].onsubmit(event);
  await tick();
  request = await reply('settings-save');
  assert.deepEqual(request.settings.tools[0].profiles, []);
  // Without profiles, the group goes.
  assert.deepEqual(profileGroups(nodes), []);
});
