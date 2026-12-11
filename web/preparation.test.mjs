import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applyPluginsRevision, setPlugins } from './dist/plugins.js';
import { PreparationEditor } from './dist/preparation.js';
import { VERSION } from './dist/protocol.js';

const defaultPlugins = [
  { id: 'codex', name: 'Codex', origin: 'builtin', program: 'codex', hasSession: true, models: { source: 'command', effort: { style: 'separate' } }, permissions: [{ value: 'read-only', label: 'Read Only' }], firstMessage: true, hasUsage: true, hasTitle: true, titleUsesPath: true },
  { id: 'claude', name: 'Claude Code', origin: 'builtin', program: 'claude', hasSession: true, models: { source: 'static', effort: { style: 'separate' } }, permissions: [{ value: 'plan', label: 'Plan' }], firstMessage: true, hasUsage: true, hasTitle: true, titleUsesPath: true },
  { id: 'agy', name: 'Antigravity', origin: 'builtin', program: 'agy', hasSession: true, models: { source: 'command', effort: { style: 'model-suffix' } }, permissions: [{ value: 'plan', label: 'Plan' }], firstMessage: true, hasUsage: true },
  { id: 'apple', name: 'Apple Foundation Models', origin: 'builtin', program: '/usr/bin/fm', hasSession: false, hasTitle: true, titleUsesPath: false },
  { id: 'acme/local', name: 'Acme Local', origin: 'external', program: '/opt/acme/local', hasSession: true },
];

let ports = 1234;
const settle = async () => { for (let turn = 0; turn < 4; turn++) await new Promise(resolve => setTimeout(resolve, 2)); };
const draft = (id, title) => ({
  id, title, workspace: '/w', projectId: 'repo', status: 'draft', archived: false, pinned: false,
  preparation: { revision: 1, toolId: '', toolName: '', toolType: '', model: '', effort: '', permission: '', worktree: false, base: '', branch: '' },
});

// A small fake DOM and a fake server. The server keeps each settings read and each
// parent read until the test releases it. Each fixture has its own server, so that it
// gets a new connection for its calls.
function fixture(t) {
  setPlugins([], -1);
  const server = { protocol: VERSION, instance: `fixture-${ports}`, dataDir: '/fixture', port: ports++ };
  class Node {
    hidden = false; disabled = false; textContent = ''; value = ''; checked = false;
    classList = { names: new Set(), toggle(name, on) { if (on) this.names.add(name); else this.names.delete(name); }, contains(name) { return this.names.has(name); } };
    children = [];
    attributes = {};
    replaceChildren(...nodes) { this.children = nodes; }
    add(node) { this.children.push(node); }
    querySelectorAll() { return []; }
    setAttribute(key, value) { this.attributes[key] = value; }
    getAttribute(key) { return this.attributes[key] ?? null; }
    contains(node) { return node === this || this.children.includes(node); }
    focus() { globalThis.document.activeElement = this; }
  }
  const nodes = {};
  const reads = [], parents = [], inspections = [], checks = [], saves = [], previews = [], prepared = [];
  // The replies about the workspace wait when the test sets checks. tools are the tools
  // of Settings. saved holds the fields of the tool that a reply to a save adds, as the
  // server does.
  const hold = { checks: false, tools: [], plugins: defaultPlugins, preview: req => ({ command: req.base || '' }), saved: {} };
  class Socket {
    readyState = 1;
    bufferedAmount = 0;
    constructor() { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'server', server }) })); }
    reply(id, result) { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'result', id, result }) })); }
    fail(id, error) { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'error', id, error }) })); }
    send(text) {
      const { id, request } = JSON.parse(text);
      if (!request || request.operation === 'calls') return;
      if (request.operation === 'plugin-list') this.reply(id, { revision: 1, plugins: hold.plugins });
      if (request.operation === 'tool-preview') { previews.push(request); this.reply(id, hold.preview(request)); }
      if (request.operation === 'tool-models') this.reply(id, { type: request.toolType, source: '', loaded: '', efforts: [], models: [] });
      if (request.operation === 'settings-get') reads.push(() => this.reply(id, { revision: 1, tools: hold.tools, shellOff: false }));
      if (request.operation === 'session-config' && request.preparation) {
        saves.push(request.name);
        prepared.push(request.preparation);
        this.reply(id, { id: request.session, title: request.name, workspace: '/w', projectId: 'repo', preparation: { ...hold.saved, ...request.preparation, revision: request.preparation.revision + 1 } });
      } else if (request.operation === 'session-config') {
        parents.push({ reply: () => this.reply(id, { id: request.session, workspace: '/parent', run: { id: 'run', status: 'running' } }), fail: () => this.fail(id, 'no parent') });
      }
      if (request.operation === 'workspace-inspect') {
        inspections.push(request.workspace);
        const check = () => this.reply(id, { available: false, reason: 'Not a Git folder.' });
        if (hold.checks) checks.push(check); else check();
      }
    }
    close() { this.readyState = 3; }
  }
  const globals = { WebSocket: Socket, location: { host: 'localhost:1234' }, HTMLElement: Node, HTMLButtonElement: Node, HTMLFormElement: Node,
    HTMLInputElement: Node, HTMLSelectElement: Node, Option: function (label, value) { return { label, value }; }, window: { addEventListener() {} },
    document: { getElementById: id => nodes[id] ??= new Node(), createElement: () => new Node(), createTextNode: text => ({ textContent: text }) } };
  for (const [name, value] of Object.entries(globals)) {
    const original = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true });
    t.after(() => {
      if (original) Object.defineProperty(globalThis, name, original);
      else delete globalThis[name];
    });
  }
  const managed = [];
  const editor = new PreparationEditor({ server: () => server, changed() {}, start() {}, controls() {}, manage: id => managed.push(id) });
  nodes.preparation.hidden = true;
  return { editor, reads, parents, inspections, checks, saves, previews, prepared, hold, managed, name: nodes['launch-name'], error: nodes['launch-error'], command: nodes['launch-command'],
    placeTitle: nodes['launch-place-title'], parentPath: nodes['launch-parent-path'], placeLabel: nodes['launch-place-parent-label'],
    placeHelp: nodes['launch-place-help'], worktreeOption: nodes['launch-worktree-option'], form: nodes['launch-form'], nodes };
}

test('an open of a draft shows the draft', async t => {
  const { editor, reads, name } = fixture(t);
  const opened = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await opened;
  assert.equal(editor.visible, true);
  assert.equal(name.value, 'First draft');
});

test('a close during an open keeps the draft editor hidden', async t => {
  const { editor, reads } = fixture(t);
  const opened = editor.open(draft('a', 'First draft'));
  await settle();
  // Another view opens before the settings arrive. It closes the editor.
  await editor.close();
  reads.shift()();
  await opened;
  assert.equal(editor.visible, false);
});

test('a later open shows its draft, also when the earlier settings arrive last', async t => {
  const { editor, reads, name } = fixture(t);
  const first = editor.open(draft('a', 'First draft'));
  await settle();
  const second = editor.open(draft('b', 'Second draft'));
  await settle();
  reads.pop()();
  await second;
  reads.pop()();
  await first;
  assert.equal(editor.visible, true);
  assert.equal(name.value, 'Second draft');
});

test('a stopped open leaves the form of the earlier draft and reads no workspace', async t => {
  const { editor, reads, inspections, name } = fixture(t);
  const first = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await first;
  assert.deepEqual(inspections, ['/w']);
  const second = editor.open(draft('b', 'Second draft'));
  await settle();
  // The view leaves before the settings of the second draft arrive.
  editor.stopOpen();
  reads.shift()();
  await second;
  assert.equal(editor.visible, true);
  assert.equal(name.value, 'First draft');
  assert.deepEqual(inspections, ['/w']);
});

test('a stopped open of a new form shows no form', async t => {
  const { editor, reads, inspections } = fixture(t);
  const opened = editor.open(draft('a', 'First draft'));
  await settle();
  editor.stopOpen();
  reads.shift()();
  await opened;
  assert.equal(editor.visible, false);
  assert.deepEqual(inspections, []);
});

test('the open of a sub-session draft reads its parent before it changes the form', async t => {
  const { editor, reads, parents, name, placeTitle, parentPath } = fixture(t);
  const first = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await first;
  const sub = { ...draft('b', 'Sub draft'), parentId: 'p' };
  // The parent read fails. The form of the first draft stays complete.
  const failed = assert.rejects(editor.open(sub), /no parent/);
  await settle();
  reads.shift()();
  await settle();
  assert.deepEqual([name.value, name.hidden, placeTitle.hidden], ['First draft', false, true]);
  parents.shift().fail();
  await failed;
  assert.deepEqual([name.value, name.hidden, placeTitle.hidden], ['First draft', false, true]);
  // With both replies, the form shows the sub-session draft and the workspace of its parent.
  const opened = editor.open(sub);
  await settle();
  reads.shift()();
  parents.shift().reply();
  await opened;
  assert.deepEqual([name.value, placeTitle.hidden, parentPath.textContent], ['Sub draft', false, '/parent']);
});

test('the draft of a fork has the workspace choices, with the workspace of its source', async t => {
  const { editor, reads, parents, name, placeTitle, parentPath, placeLabel, placeHelp, worktreeOption } = fixture(t);
  // The form reads the source of the fork, as it reads the parent of a sub-session.
  const opened = editor.open({ ...draft('f', 'Fork of a session'), forkSource: 's' });
  await settle();
  reads.shift()();
  parents.shift().reply();
  await opened;
  assert.deepEqual([name.value, placeTitle.hidden, worktreeOption.hidden, parentPath.textContent], ['Fork of a session', false, true, '/parent']);
  assert.deepEqual([placeLabel.textContent, placeHelp.textContent], ['Source workspace', 'In the source workspace, both sessions change the same files.']);
  // The source has a terminal, so the draft can start in its workspace after the check.
  await settle();
  assert.equal(editor.canStart, true);
  // A sub-session draft after it shows the parent label again.
  const sub = editor.open({ ...draft('b', 'Sub draft'), parentId: 'p' });
  await settle();
  reads.shift()();
  parents.shift().reply();
  await sub;
  assert.deepEqual([placeLabel.textContent, placeHelp.textContent], ['Parent workspace', 'In the parent workspace, both sessions change the same files.']);
  // A draft that is neither has the worktree checkbox.
  const plain = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await plain;
  assert.deepEqual([placeTitle.hidden, worktreeOption.hidden], [true, false]);
});

test('the open ends when the form shows, and Start session waits for the workspace check', async t => {
  const { editor, reads, checks, hold } = fixture(t);
  hold.checks = true;
  const opened = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await opened;
  assert.equal(editor.visible, true);
  assert.equal(editor.canStart, false);
  // The view leaves a draft without an edit during the check.
  await editor.flush();
  checks.shift()();
  await settle();
  assert.deepEqual([editor.canStart, editor.startLabel], [true, 'Start session']);
});

test('a save of an edit waits for the workspace check', async t => {
  const { editor, reads, checks, saves, hold, name, form } = fixture(t);
  hold.checks = true;
  const opened = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await opened;
  name.value = 'Renamed draft';
  name.oninput();
  const flushed = editor.flush();
  await settle();
  assert.deepEqual(saves, []);
  checks.shift()();
  await flushed;
  assert.deepEqual(saves, ['Renamed draft']);
  assert.equal(editor.unsaved, false);
});

test('the form hides when the view selects another session, and stays for its own session', async t => {
  const { editor, reads } = fixture(t);
  const opened = editor.open(draft('a', 'First draft'));
  await settle();
  reads.shift()();
  await opened;
  editor.showOnly('a');
  assert.equal(editor.visible, true);
  editor.showOnly('b');
  assert.equal(editor.visible, false);
  // The open of the other draft fails. No form shows for the selected session.
  await editor.open({ ...draft('b', 'Second draft'), preparation: undefined });
  assert.equal(editor.visible, false);
});

test('the start follows the first message choice of the tool, also for a tool that is off', async t => {
  const { editor, reads, hold } = fixture(t);
  const tool = (id, type, firstMessage, enabled = true) => ({ id, name: id, command: id, type, origin: type.includes('/') ? 'external' : 'builtin', profiles: [], defaultProfile: '', enabled, path: '', firstMessage });
  hold.tools = [tool('builtin-codex', 'codex', 'argument'), tool('builtin-claude', 'claude', 'manual', false), tool('plugin-acme/local', 'acme/local', 'manual')];
  const open = async (toolId, toolType) => {
    const session = draft('a', 'First draft');
    Object.assign(session.preparation, { toolId, toolType });
    const opened = editor.open(session);
    await settle();
    reads.shift()();
    await opened;
    return editor.delivery;
  };
  assert.equal(await open('builtin-codex', 'codex'), 'argument');
  // The draft keeps a tool that was turned off. Its choice in Settings still applies.
  assert.equal(await open('builtin-claude', 'claude'), 'manual');
  assert.equal(await open('plugin-acme/local', 'acme/local'), 'manual');
  // A tool that Settings removed has the default of its plugin. A plugin without the first
  // message and Shell stay manual.
  assert.equal(await open('removed', 'claude'), 'argument');
  assert.equal(await open('removed', 'acme/local'), 'manual');
  assert.equal(await open('', ''), 'manual');
});

test('a draft with a missing plugin cannot start, and the preview keeps the reason of a failed start', async t => {
  const { editor, reads, hold, error, previews, prepared, name, nodes } = fixture(t);
  hold.plugins = [
    ...defaultPlugins,
    { id: 'acme/guard', name: 'Acme Guard', origin: 'external', program: 'guard', hasSession: true },
    { id: 'acme/titler', name: 'Acme Titler', origin: 'external', program: 'titler', hasSession: false, hasTitle: true },
  ];
  // 1. Missing plugin disables Start and shows an error while keeping the draft open.
  const missing = draft('m', 'Missing plugin draft');
  Object.assign(missing.preparation, { toolId: 'plugin-acme/gone', toolName: 'Gone', toolType: 'acme/gone', command: 'gone', permission: 'plan', inputs: { issue: 'QA-177' } });
  let opened = editor.open(missing);
  await settle();
  reads.shift()();
  await opened;
  await settle();
  assert.equal(editor.visible, true);
  assert.equal(editor.canStart, false);
  assert.match(error.textContent, /not installed/);
  // A save of another field keeps the choices and the input values of the missing
  // plugin, so the server keeps the draft. The reply of the save has the snapshot of the
  // tool, as the server sends it.
  hold.saved = { toolType: 'acme/gone', toolName: 'Gone', command: 'gone' };
  name.value = 'Renamed draft';
  name.oninput();
  await editor.flush();
  assert.equal(prepared.at(-1).permission, 'plan');
  assert.deepEqual(prepared.at(-1).inputs, { issue: 'QA-177' });
  // The plugin comes back while the draft is open. Its Issue field shows the saved value,
  // and the preview sends it.
  const back = [...hold.plugins, { id: 'acme/gone', name: 'Gone', origin: 'external', program: 'gone', hasSession: true, permissions: [{ value: 'plan', label: 'Plan' }], inputs: [{ id: 'issue', label: 'Issue' }] }];
  await applyPluginsRevision({}, 2, async () => ({ revision: 2, plugins: back }));
  await settle();
  assert.equal(nodes['launch-inputs'].children[0].children[1].value, 'QA-177');
  assert.deepEqual(previews.at(-1).inputs, { issue: 'QA-177' });

  // 2. The app shows the reason of a failed start after it opens the draft again. The reply
  // of the preview of the open does not hide it.
  hold.preview = () => ({ command: 'guard' });
  const guarded = draft('g', 'Guard draft');
  Object.assign(guarded.preparation, { toolId: 'plugin-acme/guard', toolName: 'Acme Guard', toolType: 'acme/guard', command: 'guard', permission: 'read-only' });
  opened = editor.open(guarded);
  await settle();
  reads.shift()();
  await opened;
  editor.showError(new Error('the launch options of this draft are no longer valid'));
  await settle();
  assert.equal(error.hidden, false);
  assert.match(error.textContent, /no longer valid/);
  assert.equal(editor.canStart, true);
  // A preview problem replaces the error, and it hides again when the preview passes.
  hold.preview = () => ({ command: 'guard', error: 'guard: invalid model' });
  name.oninput();
  await settle();
  assert.equal(error.textContent, 'guard: invalid model');
  assert.equal(editor.canStart, false);
  hold.preview = () => ({ command: 'guard' });
  name.oninput();
  await settle();
  assert.equal(error.hidden, true);
  assert.equal(editor.canStart, true);
  // The plugin has no permission modes now. The preview and a save of another field keep
  // the saved mode. The Permissions menu shows it, so that the user can see it.
  hold.saved = { toolType: 'acme/guard', toolName: 'Acme Guard', command: 'guard' };
  const permission = nodes['launch-permission'];
  assert.equal(previews.at(-1).permission, 'read-only');
  assert.equal(nodes['launch-models'].hidden, false);
  assert.deepEqual(permission.children.map(choice => choice.value), ['', 'read-only']);
  assert.equal(permission.value, 'read-only');
  name.value = 'Guard draft again';
  name.oninput();
  await editor.flush();
  assert.equal(prepared.at(-1).permission, 'read-only');
  // The server rejects the mode, so Start is off. CLI default clears the mode, and the
  // menu hides.
  hold.preview = request => request.permission ? { command: 'guard', error: 'Acme Guard has no permission modes.' } : { command: 'guard' };
  name.oninput();
  await settle();
  assert.equal(editor.canStart, false);
  assert.equal(error.textContent, 'Acme Guard has no permission modes.');
  permission.value = '';
  permission.onchange();
  await settle();
  assert.equal(editor.canStart, true);
  assert.equal(nodes['launch-models'].hidden, true);
  await editor.flush();
  assert.equal(prepared.at(-1).permission, '');

  // 3. A plugin that an update made title-only cannot start a session.
  const titleOnly = draft('t', 'Title-only draft');
  Object.assign(titleOnly.preparation, { toolId: 'plugin-acme/titler', toolName: 'Acme Titler', toolType: 'acme/titler', command: 'titler' });
  opened = editor.open(titleOnly);
  await settle();
  reads.shift()();
  await opened;
  await settle();
  assert.equal(editor.canStart, false);
  assert.match(error.textContent, /does not support interactive sessions/);
});

// The chips of the Profile row, with the selected chip marked by *, then Manage….
const profileRow = nodes => nodes['launch-profiles'].hidden ? null
  : nodes['launch-profile-chips'].children.map(chip => (chip.getAttribute('aria-pressed') === 'true' ? '*' : '') + chip.textContent);

test('the Profile row shows the profiles of the tool, applies one, and follows the menus', async t => {
  const { editor, reads, hold, prepared, managed, nodes } = fixture(t);
  const daily = { id: 'daily', name: 'Daily', model: 'opus', effort: 'high', permission: 'plan' };
  const quick = { id: 'quick', name: 'Quick fix', model: 'sonnet', effort: 'low', permission: '' };
  const tool = (id, type, profiles = [], defaultProfile = '') => ({ id, name: id, command: id, type, origin: type.includes('/') ? 'external' : 'builtin', profiles, defaultProfile, enabled: true, path: '', firstMessage: 'manual' });
  hold.tools = [tool('builtin-claude', 'claude', [daily, quick], 'daily'), tool('builtin-codex', 'codex'), tool('plugin-acme/local', 'acme/local')];
  const session = draft('a', 'First draft');
  Object.assign(session.preparation, { toolId: 'builtin-claude', toolType: 'claude', toolName: 'Claude Code', command: 'claude', model: 'opus', effort: 'high', permission: 'plan' });
  const opened = editor.open(session);
  await settle();
  reads.shift()();
  await opened;
  // The draft has the choices of Daily, so Daily is selected.
  assert.deepEqual(profileRow(nodes), ['*Daily', 'Quick fix', 'Manage…']);
  // A profile applies its choices to the menus, and the draft saves them.
  nodes['launch-profile-chips'].children[1].onclick();
  assert.deepEqual(profileRow(nodes), ['Daily', '*Quick fix', 'Manage…']);
  await editor.flush();
  assert.deepEqual([prepared.at(-1).model, prepared.at(-1).effort, prepared.at(-1).permission], ['sonnet', 'low', '']);
  // A refresh with the same content keeps the chips. A new render keeps the focus on the
  // chip of the same profile.
  const chips = nodes['launch-profile-chips'].children;
  editor.controls(false);
  assert.equal(nodes['launch-profile-chips'].children, chips);
  chips[1].focus();
  // A change in a menu that matches no profile selects no chip.
  nodes['launch-effort'].value = 'medium';
  nodes['launch-effort'].onchange();
  assert.deepEqual(profileRow(nodes), ['Daily', 'Quick fix', 'Manage…']);
  assert.notEqual(nodes['launch-profile-chips'].children, chips);
  assert.equal(document.activeElement, nodes['launch-profile-chips'].children[1]);
  // Manage… opens the profiles of the tool in Settings.
  nodes['launch-profile-chips'].children.at(-1).onclick();
  assert.deepEqual(managed, ['builtin-claude']);
  // A tool without profiles still has the row, with Manage… only. A tool change brings
  // the choices of its default profile, or no choices without a default profile.
  nodes['launch-tool'].value = 'builtin-codex';
  nodes['launch-tool'].onchange();
  assert.deepEqual(profileRow(nodes), ['Manage…']);
  await editor.flush();
  assert.deepEqual([prepared.at(-1).toolId, prepared.at(-1).model, prepared.at(-1).effort, prepared.at(-1).permission], ['builtin-codex', '', '', '']);
  nodes['launch-tool'].value = 'builtin-claude';
  nodes['launch-tool'].onchange();
  assert.deepEqual(profileRow(nodes), ['*Daily', 'Quick fix', 'Manage…']);
  await editor.flush();
  assert.deepEqual([prepared.at(-1).model, prepared.at(-1).effort, prepared.at(-1).permission], ['opus', 'high', 'plan']);
  // A plugin without models and permission modes and Shell have no row.
  for (const id of ['plugin-acme/local', '']) {
    nodes['launch-tool'].value = id;
    nodes['launch-tool'].onchange();
    assert.equal(profileRow(nodes), null, id);
  }
  // The chips wait while the draft cannot change, as the other fields do.
  nodes['launch-tool'].value = 'builtin-claude';
  nodes['launch-tool'].onchange();
  editor.controls(true);
  assert.ok(nodes['launch-profile-chips'].children.every(chip => chip.disabled));
});

test('the command preview of a chat draft asks for the command of a chat turn', async t => {
  const { editor, reads, hold, previews } = fixture(t);
  hold.plugins = [...defaultPlugins, { id: 'acme/talk', name: 'Talk', origin: 'external', program: 'talk', hasSession: true, chat: true }];
  hold.tools = [{ id: 'plugin-acme/talk', name: 'Talk', command: 'talk --tui', type: 'acme/talk', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' }];
  for (const [id, chat] of [['a', true], ['b', false]]) {
    const session = draft(id, 'Talk');
    Object.assign(session.preparation, { toolId: 'plugin-acme/talk', toolType: 'acme/talk', toolName: 'Talk', command: 'talk --tui', chat });
    const opened = editor.open(session);
    await settle();
    reads.shift()();
    await opened;
    await settle();
    assert.equal(editor.chatOn, chat);
    assert.equal(previews.at(-1).toolType, 'acme/talk');
    assert.equal(previews.at(-1).chat, chat ? true : undefined);
  }
});

test('a draft of a plugin with inputs starts only with a value in each field, and saves the values', async t => {
  const { editor, reads, hold, prepared, previews, nodes } = fixture(t);
  hold.plugins = [...defaultPlugins, { id: 'acme/ticket', name: 'Ticket', origin: 'external', program: 'ticket', hasSession: true, inputs: [{ id: 'issue', label: 'Issue' }] }];
  hold.tools = [{ id: 'plugin-acme/ticket', name: 'Ticket', command: 'ticket', type: 'acme/ticket', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' }];
  const session = draft('a', 'Fix');
  Object.assign(session.preparation, { toolId: 'plugin-acme/ticket', toolType: 'acme/ticket', toolName: 'Ticket', command: 'ticket' });
  const opened = editor.open(session);
  await settle();
  reads.shift()();
  await opened;
  await settle();
  const box = nodes['launch-inputs'];
  const field = () => box.children[0].children[1];
  assert.equal(box.hidden, false);
  assert.equal(box.children[0].children[0].textContent, 'Issue');
  assert.deepEqual([field().value, field().required, field().placeholder], ['', true, 'Required']);
  assert.equal(editor.canStart, false);
  // The save and the preview send the value without the spaces at its ends.
  field().value = ' XYZABCD-123 ';
  field().oninput();
  nodes['launch-form'].oninput();
  assert.equal(editor.canStart, true);
  await editor.flush();
  assert.deepEqual(prepared.at(-1).inputs, { issue: 'XYZABCD-123' });
  assert.deepEqual(previews.at(-1).inputs, { issue: 'XYZABCD-123' });
  // The field waits while the draft cannot change, as the other fields do.
  editor.controls(true);
  assert.equal(field().disabled, true);
  editor.controls(false);
  assert.equal(field().disabled, false);
  // Shell has no input. A return to the plugin brings an empty field.
  nodes['launch-tool'].value = '';
  nodes['launch-tool'].onchange();
  assert.equal(box.hidden, true);
  // The placeholder of Shell is marked, so that the style puts no $ before it.
  assert.equal(nodes['launch-command'].textContent, '(no startup command)');
  assert.equal(nodes['launch-command'].classList.contains('no-command'), true);
  assert.equal(editor.canStart, true);
  await editor.flush();
  assert.deepEqual(prepared.at(-1).inputs, {});
  nodes['launch-tool'].value = 'plugin-acme/ticket';
  nodes['launch-tool'].onchange();
  assert.equal(field().value, '');
  assert.equal(editor.canStart, false);
  assert.equal(nodes['launch-command'].classList.contains('no-command'), false);
});

test('with the plugin installed, a save drops the value of an input that an update removed', async t => {
  const { editor, reads, hold, prepared, previews, name, nodes } = fixture(t);
  // The update removed the input env. The draft still has its value.
  hold.plugins = [...defaultPlugins, { id: 'acme/ticket', name: 'Ticket', origin: 'external', program: 'ticket', hasSession: true, inputs: [{ id: 'issue', label: 'Issue' }] }];
  hold.tools = [{ id: 'plugin-acme/ticket', name: 'Ticket', command: 'ticket', type: 'acme/ticket', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' }];
  hold.saved = { toolType: 'acme/ticket', toolName: 'Ticket', command: 'ticket' };
  const session = draft('a', 'Fix');
  Object.assign(session.preparation, { toolId: 'plugin-acme/ticket', toolType: 'acme/ticket', toolName: 'Ticket', command: 'ticket', inputs: { issue: 'QA-177', env: 'prod' } });
  const opened = editor.open(session);
  await settle();
  reads.shift()();
  await opened;
  await settle();
  assert.equal(nodes['launch-inputs'].children.length, 1);
  assert.deepEqual(previews.at(-1).inputs, { issue: 'QA-177' });
  // A save of another field sends the same values as the preview, so the server drops env.
  name.value = 'Renamed';
  name.oninput();
  await editor.flush();
  assert.deepEqual(prepared.at(-1).inputs, { issue: 'QA-177' });
});

test('after a save dropped a removed input, a save while the plugin is missing sends the saved values', async t => {
  const { editor, reads, hold, prepared, name, nodes } = fixture(t);
  const ticket = { id: 'acme/ticket', name: 'Ticket', origin: 'external', program: 'ticket', hasSession: true, inputs: [{ id: 'issue', label: 'Issue' }] };
  hold.plugins = [...defaultPlugins, ticket];
  hold.tools = [{ id: 'plugin-acme/ticket', name: 'Ticket', command: 'ticket', type: 'acme/ticket', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' }];
  hold.saved = { toolType: 'acme/ticket', toolName: 'Ticket', command: 'ticket' };
  const session = draft('a', 'Fix');
  Object.assign(session.preparation, { toolId: 'plugin-acme/ticket', toolType: 'acme/ticket', toolName: 'Ticket', command: 'ticket', inputs: { issue: 'QA-177', env: 'prod' } });
  const opened = editor.open(session);
  await settle();
  reads.shift()();
  await opened;
  await settle();
  // 1. An update removed env. A rename drops it, as the server does.
  name.value = 'Renamed';
  name.oninput();
  await editor.flush();
  assert.deepEqual(prepared.at(-1).inputs, { issue: 'QA-177' });
  // 2. The plugin goes away. A rename sends the values that the server saved, so that the
  // server takes its path for an unchanged save.
  await applyPluginsRevision({}, 2, async () => ({ revision: 2, plugins: defaultPlugins }));
  await settle();
  assert.equal(nodes['launch-inputs'].hidden, true);
  name.value = 'Renamed again';
  name.oninput();
  await editor.flush();
  assert.deepEqual(prepared.at(-1).inputs, { issue: 'QA-177' });
  // 3. The plugin comes back. The field shows the saved value.
  await applyPluginsRevision({}, 3, async () => ({ revision: 3, plugins: [...defaultPlugins, ticket] }));
  await settle();
  assert.equal(nodes['launch-inputs'].children[0].children[1].value, 'QA-177');
});

test('a draft shows its saved input values when it opens', async t => {
  const { editor, reads, hold, nodes } = fixture(t);
  hold.plugins = [...defaultPlugins, { id: 'acme/ticket', name: 'Ticket', origin: 'external', program: 'ticket', hasSession: true, inputs: [{ id: 'issue', label: 'Issue' }] }];
  hold.tools = [{ id: 'plugin-acme/ticket', name: 'Ticket', command: 'ticket', type: 'acme/ticket', origin: 'external', profiles: [], defaultProfile: '', enabled: true, path: '', firstMessage: 'manual' }];
  const session = draft('a', 'Fix');
  Object.assign(session.preparation, { toolId: 'plugin-acme/ticket', toolType: 'acme/ticket', toolName: 'Ticket', command: 'ticket', inputs: { issue: 'XYZABCD-7' } });
  const opened = editor.open(session);
  await settle();
  reads.shift()();
  await opened;
  await settle();
  assert.equal(nodes['launch-inputs'].children[0].children[1].value, 'XYZABCD-7');
  assert.equal(editor.canStart, true);
});

test('a draft keeps the Profile row of its tool after the tool turned off', async t => {
  const { editor, reads, hold, prepared, nodes } = fixture(t);
  const daily = { id: 'daily', name: 'Daily', model: 'opus', effort: 'high', permission: 'plan' };
  const quick = { id: 'quick', name: 'Quick fix', model: 'sonnet', effort: 'low', permission: '' };
  hold.tools = [{ id: 'builtin-claude', name: 'Claude Code', command: 'claude', type: 'claude', origin: 'builtin', profiles: [daily, quick], defaultProfile: 'daily', enabled: false, path: '', firstMessage: 'manual' }];
  const session = draft('a', 'First draft');
  Object.assign(session.preparation, { toolId: 'builtin-claude', toolType: 'claude', toolName: 'Claude Code', command: 'claude', model: 'opus', effort: 'high', permission: 'plan' });
  const opened = editor.open(session);
  await settle();
  reads.shift()();
  await opened;
  assert.deepEqual(profileRow(nodes), ['*Daily', 'Quick fix', 'Manage…']);
  nodes['launch-profile-chips'].children[1].onclick();
  await editor.flush();
  assert.deepEqual([prepared.at(-1).toolId, prepared.at(-1).model, prepared.at(-1).effort, prepared.at(-1).permission], ['builtin-claude', 'sonnet', 'low', '']);
});
