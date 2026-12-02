import { test } from 'node:test';
import assert from 'node:assert/strict';
import { PreparationEditor } from './dist/preparation.js';
import { VERSION } from './dist/protocol.js';

let ports = 1234;
const settle = async () => { for (let turn = 0; turn < 4; turn++) await new Promise(resolve => setTimeout(resolve, 2)); };
const draft = (id, title) => ({
  id, title, workspace: '/w', projectId: 'repo', status: 'draft', archived: false, pinned: false,
  preparation: { revision: 1, toolId: '', toolName: '', toolType: '', model: '', effort: '', permission: '', codeMode: false, worktree: false, base: '', branch: '' },
});

// A small fake DOM and a fake server. The server keeps each settings read until the
// test releases it. Each fixture has its own server, so that it gets a new connection for
// its calls.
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
  const reads = [];
  class Socket {
    readyState = 1;
    bufferedAmount = 0;
    constructor() { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'server', server }) })); }
    reply(id, result) { queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'result', id, result }) })); }
    send(text) {
      const { id, request } = JSON.parse(text);
      if (!request || request.operation === 'calls') return;
      if (request.operation === 'settings-get') reads.push(() => this.reply(id, { revision: 1, tools: [], shellOff: false }));
      if (request.operation === 'workspace-inspect') this.reply(id, { available: false, reason: 'Not a Git folder.' });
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
  const editor = new PreparationEditor({ server: () => server, changed() {}, start: async () => {} });
  nodes.preparation.hidden = true;
  return { editor, reads, name: nodes['launch-name'] };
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
