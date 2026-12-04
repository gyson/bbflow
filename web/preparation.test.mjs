import { test } from 'node:test';
import assert from 'node:assert/strict';
import { PreparationEditor } from './dist/preparation.js';
import { VERSION } from './dist/protocol.js';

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
  const server = { protocol: VERSION, instance: 'fixture', dataDir: '/fixture', port: ports++ };
  class Node {
    hidden = false; disabled = false; textContent = ''; value = ''; checked = false;
    children = [];
    replaceChildren(...nodes) { this.children = nodes; }
    add(node) { this.children.push(node); }
    querySelectorAll() { return []; }
  }
  const nodes = {};
  const reads = [], parents = [], inspections = [], checks = [], saves = [];
  // The replies about the workspace wait when the test sets checks. tools are the tools
  // of Settings.
  const hold = { checks: false, tools: [] };
  class Socket {
    readyState = 1;
    bufferedAmount = 0;
    constructor() { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'server', server }) })); }
    reply(id, result) { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'result', id, result }) })); }
    fail(id, error) { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'error', id, error }) })); }
    send(text) {
      const { id, request } = JSON.parse(text);
      if (!request || request.operation === 'calls') return;
      if (request.operation === 'settings-get') reads.push(() => this.reply(id, { revision: 1, tools: hold.tools, shellOff: false }));
      if (request.operation === 'session-config' && request.preparation) {
        saves.push(request.name);
        this.reply(id, { id: request.session, title: request.name, workspace: '/w', projectId: 'repo', preparation: { ...request.preparation, revision: request.preparation.revision + 1 } });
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
    document: { getElementById: id => nodes[id] ??= new Node(), createElement: () => new Node() } };
  for (const [name, value] of Object.entries(globals)) {
    const original = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true });
    t.after(() => {
      if (original) Object.defineProperty(globalThis, name, original);
      else delete globalThis[name];
    });
  }
  const editor = new PreparationEditor({ server: () => server, changed() {}, start() {}, controls() {} });
  nodes.preparation.hidden = true;
  return { editor, reads, parents, inspections, checks, saves, hold, name: nodes['launch-name'], placeTitle: nodes['launch-place-title'],
    parentPath: nodes['launch-parent-path'], placeLabel: nodes['launch-place-parent-label'], placeHelp: nodes['launch-place-help'],
    worktreeOption: nodes['launch-worktree-option'], form: nodes['launch-form'] };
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
  const tool = (id, type, firstMessage, enabled = true) => ({ id, name: id, command: id, type, model: '', effort: '', permission: '', builtin: type !== 'custom', enabled, path: '', firstMessage });
  hold.tools = [tool('builtin-codex', 'codex', 'argument'), tool('builtin-claude', 'claude', 'manual', false), tool('script', 'custom', 'manual')];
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
  assert.equal(await open('script', 'custom'), 'manual');
  // A tool that Settings removed has the default of its type. Shell takes no message.
  assert.equal(await open('removed', 'claude'), 'argument');
  assert.equal(await open('removed', 'custom'), 'manual');
  assert.equal(await open('', ''), 'manual');
});
