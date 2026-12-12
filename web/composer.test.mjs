import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Composer, extraHeight, handoffRest, withHandoff } from './dist/composer.js';
import { VERSION } from './dist/protocol.js';

const server = { protocol: VERSION, instance: 'fixture', dataDir: '/fixture', port: 1234 };
const settle = async () => { for (let turn = 0; turn < 4; turn++) await new Promise(resolve => setTimeout(resolve, 2)); };

// A small fake DOM and a fake server. The server saves each draft with the next
// revision. writeInput is the input write of the terminal connection.
// host adds callbacks of the app, such as the draft form of a session that did not start.
async function fixture(t, writeInput, host = {}) {
  class Node {
    hidden = false; disabled = false; textContent = ''; value = '';
    classList = { toggle() {} };
    selectionStart = 0; selectionEnd = 0;
    focus() { document.activeElement = this; }
    setSelectionRange(start, end) { this.selectionStart = start; this.selectionEnd = end; }
    // The text goes in place of start to end, and the cursor goes after it.
    setRangeText(text, start, end) {
      this.value = this.value.slice(0, start) + text + this.value.slice(end);
      this.selectionStart = this.selectionEnd = start + text.length;
    }
    children = [];
    append(...nodes) { this.children.push(...nodes); }
    replaceChildren(...nodes) { this.children = nodes; }
    // All elements of the tag below this node.
    querySelectorAll(tag) { return this.children.flatMap(child => [...(child.tag === tag ? [child] : []), ...child.querySelectorAll(tag)]); }
    setAttribute() {}
  }
  const ids = ['composer', 'composer-text', 'composer-help', 'composer-status', 'composer-files', 'composer-picker', 'composer-attach',
    'composer-submit', 'composer-submit-label', 'composer-review', 'composer-menu-box'];
  const nodes = Object.fromEntries(ids.map(id => [id, new Node()]));
  let revision = 0;
  const saved = [], sockets = [];
  let rejection = null; // The reply to the next save, when the server rejects it.
  let failure = ''; // The error of the next save, when it fails.
  let gate = null; // The saves that wait for release, when the test delays them.
  let uploadsHeld = false; // True when the server does not reply to an upload.
  const uploads = []; // The requests of the uploads. resolve gives the reply of one.
  const fetch = (url, init) => new Promise((resolve, reject) => {
    const name = new URL(url, 'http://localhost:1234').searchParams.get('name');
    const upload = { url, init, resolve: result => resolve({ ok: true, text: async () => JSON.stringify(result) }) };
    uploads.push(upload);
    init.signal.addEventListener('abort', () => reject(new DOMException('The upload was aborted.', 'AbortError')));
    if (!uploadsHeld) upload.resolve({ id: `file-${name}`, name, path: `/fixture/${name}` });
  });
  class Socket {
    readyState = 1;
    bufferedAmount = 0;
    constructor() { sockets.push(this); queueMicrotask(() => this.onmessage({ data: JSON.stringify({ type: 'server', server }) })); }
    reply(message) { queueMicrotask(() => { if (this.readyState === 1) this.onmessage({ data: JSON.stringify(message) }); }); }
    send(text) {
      const { id, request } = JSON.parse(text);
      if (!request) return;
      if (request.operation === 'calls') {
        this.shared = true;
        return;
      }
      this.operation = request.operation;
      const empty = { revision, text: '', attachments: [], pending: false };
      if (request.operation === 'composer-watch') this.reply({ type: 'draft', session: request.session, composer: { draft: empty, attachments: [] } });
      if (request.operation !== 'composer-draft') return;
      const save = () => {
        if (failure) {
          this.reply({ type: 'error', id, error: failure });
          failure = '';
          return;
        }
        if (rejection) {
          this.reply({ type: 'result', id, result: { ...rejection, rejected: true } });
          revision = rejection.draft.revision;
          rejection = null;
          return;
        }
        const draft = { ...request.draft, revision: ++revision };
        saved.push(draft);
        this.reply({ type: 'result', id, result: { draft, attachments: [] } });
      };
      if (gate) gate.push(save);
      else save();
    }
    close() { this.readyState = 3; }
    // The connection ends without a close from this page.
    drop() { this.readyState = 3; this.onclose(); }
  }
  const globals = { WebSocket: Socket, fetch, location: { host: 'localhost:1234' }, HTMLElement: Node, HTMLButtonElement: Node,
    HTMLTextAreaElement: Node, HTMLInputElement: Node, ResizeObserver: class { observe() {} }, window: { addEventListener() {} },
    document: { getElementById: id => nodes[id], activeElement: null, createElement: tag => Object.assign(new Node(), { tag }) } };
  for (const [name, value] of Object.entries(globals)) {
    const original = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true });
    t.after(() => {
      if (original) Object.defineProperty(globalThis, name, original);
      else delete globalThis[name];
    });
  }
  let reports = 0;
  const writes = [];
  const peer = { active: true, writeInput: (data, id) => { writes.push(id); return writeInput(); } };
  const composer = new Composer({ server: () => server, peer: () => peer, bracketed: () => true, action: work => work(), sent: () => { reports++; }, ...host });
  await composer.select('one');
  // Close the draft watch, so that the test process can end. The next test gets a new
  // shared connection.
  t.after(() => composer.select(''));
  t.after(() => { for (const socket of sockets) if (socket.shared) socket.onclose(); });
  composer.controls(false, true);
  const send = async text => {
    nodes['composer-text'].value = text;
    nodes['composer-text'].oninput();
    await nodes['composer-submit'].onclick();
    await settle();
  };
  const watch = () => sockets.findLast(socket => socket.operation === 'composer-watch');
  // advance adds draft revisions that another view saved.
  return { composer, nodes, saved, writes, send, watch, reports: () => reports, advance: count => { revision += count; },
    reject: state => { rejection = state; }, fail: text => { failure = text; },
    uploads, holdUploads: () => { uploadsHeld = true; },
    // delay holds each save until release. release sends the replies of the held saves.
    delay: () => { gate = []; },
    release: () => { const held = gate ?? []; gate = null; for (const save of held) save(); } };
}

test('the extra height of the editor counts lines of text, attached files, and lines of the action row', () => {
  const lowest = { text: 21, line: 21, files: 0, gap: 6, row: 30.5, controls: 30.5 };
  assert.equal(extraHeight(lowest), 0);
  assert.equal(extraHeight({ ...lowest, text: 63 }), 42);
  assert.equal(extraHeight({ ...lowest, files: 28 }), 34);
  // A status of two lines or the higher button of a pending draft, then an action row
  // that wraps.
  assert.equal(extraHeight({ ...lowest, row: 33 }), 2.5);
  assert.equal(extraHeight({ ...lowest, row: 69 }), 38.5);
  assert.equal(extraHeight({ ...lowest, text: 42, files: 28, row: 33 }), 57.5);
  // A hidden editor has no height.
  assert.equal(extraHeight({ text: 0, line: 21, files: 0, gap: 6, row: 0, controls: 0 }), 0);
});

test('a send with a receipt reports one sent message after the draft is clear', async t => {
  const { nodes, saved, writes, send, reports } = await fixture(t, () => Promise.resolve());
  await send('Run the tests.');
  assert.deepEqual(saved.map(draft => [draft.text, draft.pending]), [['Run the tests.', false], ['Run the tests.', true], ['', false]]);
  assert.deepEqual(writes, ['draft-2'], 'the input ID names the pending revision');
  assert.equal(reports(), 1);
  assert.equal(nodes['composer-text'].value, '');
  assert.equal(nodes['composer-review'].hidden, true);
});

test('a send with a lost receipt keeps the pending draft and still reports the message', async t => {
  const { nodes, saved, send, reports } = await fixture(t, () => Promise.reject(new Error('Input delivery was not confirmed.')));
  await send('Run the tests.');
  // The archive has the pending revision. The list then shows the message as not confirmed.
  assert.deepEqual(saved.map(draft => [draft.text, draft.pending]), [['Run the tests.', false], ['Run the tests.', true]]);
  assert.equal(reports(), 1);
  assert.equal(nodes['composer-text'].value, 'Run the tests.');
  assert.equal(nodes['composer-review'].hidden, false, 'the user must check the terminal and unlock the draft');
  assert.equal(nodes['composer-status'].textContent, 'Input delivery was not confirmed.');
});

test('a message that the editor rejects before the pending save reports nothing', async t => {
  const { saved, writes, send, reports } = await fixture(t, () => Promise.resolve());
  await send('one\x07two');
  assert.deepEqual(saved.map(draft => draft.pending), [false]);
  assert.deepEqual(writes, []);
  assert.equal(reports(), 0);
});

// The draft of a send from another view: a clear draft with a newer revision.
const pushed = (revision, text = '') => ({ type: 'draft', session: 'one', composer: { draft: { revision, text, attachments: [], pending: false }, attachments: [] } });

test('a newer draft from a connected watch reports a possible send from another view', async t => {
  const { nodes, watch, reports } = await fixture(t, () => Promise.resolve());
  // The server keeps only the latest draft for a slow view. After a send from another
  // view, this view can get only the clear draft, without the pending draft before it.
  watch().reply(pushed(7));
  await settle();
  assert.equal(reports(), 1);
  // A draft that this view already has reports nothing.
  watch().reply(pushed(7));
  await settle();
  assert.equal(reports(), 1);
  // This view has an edit that is not saved yet. It keeps the edit and still reports.
  nodes['composer-text'].value = 'my edit';
  nodes['composer-text'].oninput();
  watch().reply(pushed(9, 'their next draft'));
  await settle();
  assert.equal(reports(), 2);
  assert.equal(nodes['composer-text'].value, 'my edit');
  // Wait for the save of the edit, so that the test ends with no open request.
  await new Promise(resolve => setTimeout(resolve, 450));
  await settle();
});

test('a draft watch that connects again reports a newer draft, and no report without one', async t => {
  const { watch, reports, advance } = await fixture(t, () => Promise.resolve());
  const first = watch();
  first.drop();
  await new Promise(resolve => setTimeout(resolve, 650));
  await settle();
  assert.notEqual(watch(), first, 'the watch connected again');
  assert.equal(reports(), 0, 'the draft has the same revision, so no view sent a message');
  // Another view sent a message while this watch was offline.
  const second = watch();
  second.drop();
  advance(2);
  await new Promise(resolve => setTimeout(resolve, 1200));
  await settle();
  assert.notEqual(watch(), second);
  assert.equal(reports(), 1);
});

test('a save that the server rejects reports the send from another view', async t => {
  const { nodes, watch, reports, reject } = await fixture(t, () => Promise.resolve());
  // Another view sent a message. The server rejects the save of this view and returns
  // the latest draft, which is clear.
  reject({ draft: { revision: 3, text: '', attachments: [], pending: false }, attachments: [] });
  nodes['composer-text'].value = 'my edit';
  nodes['composer-text'].oninput();
  await new Promise(resolve => setTimeout(resolve, 450));
  await settle();
  assert.equal(nodes['composer-status'].textContent, 'A message was sent from another view. Your last edit here was not saved.');
  assert.equal(nodes['composer-text'].value, '');
  assert.equal(reports(), 1);
  // The watch gives the same draft. This view has it, so it reports nothing more.
  watch().reply(pushed(3));
  await settle();
  assert.equal(reports(), 1);
});

// type enters text, as the keyboard does, and puts the cursor or selection at start to end.
function type(nodes, text, start = text.length, end = start) {
  nodes['composer-text'].value = text;
  nodes['composer-text'].setSelectionRange(start, end);
  nodes['composer-text'].oninput();
}

test('a prompt goes in at the cursor or in place of the selection, and the draft keeps its other text', async t => {
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve());
  type(nodes, 'Review PR  now', 10);
  assert.equal(composer.insert('#108'), undefined);
  assert.equal(nodes['composer-text'].value, 'Review PR #108 now');
  assert.equal(nodes['composer-text'].selectionStart, 14, 'the cursor goes after the text');
  nodes['composer-text'].setSelectionRange(0, 6);
  assert.equal(composer.insert('Check'), undefined);
  assert.equal(nodes['composer-text'].value, 'Check PR #108 now');
  await composer.flush();
  assert.equal(saved.at(-1).text, 'Check PR #108 now');
  assert.equal(saved.at(-1).pending, false);
});

test('the browser command inserts the text when it can, so that the edit keeps its undo', async t => {
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve());
  const commands = [];
  document.execCommand = (command, ui, text) => {
    commands.push(command);
    const editor = nodes['composer-text'];
    editor.setRangeText(text, editor.selectionStart, editor.selectionEnd);
    editor.oninput();
    return true;
  };
  type(nodes, 'Handoff:\n', 9);
  assert.equal(composer.insert('Continue the work.'), undefined);
  assert.deepEqual(commands, ['insertText']);
  await composer.flush();
  assert.equal(saved.at(-1).text, 'Handoff:\nContinue the work.');
});

test('the browser command runs only when the editor has the focus', async t => {
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve());
  const commands = [];
  document.execCommand = command => { commands.push(command); return true; };
  // A modal dialog keeps the focus, so the focus of the editor does not move.
  const dialog = { id: 'dialog' };
  nodes['composer-text'].focus = () => { document.activeElement = dialog; };
  type(nodes, 'before AFTER', 7, 12);
  assert.equal(composer.insert('handoff'), undefined);
  assert.deepEqual(commands, [], 'the command would write to the dialog');
  assert.equal(nodes['composer-text'].value, 'before handoff');
  await composer.flush();
  assert.equal(saved.at(-1).text, 'before handoff');
});

test('no prompt goes in while a send may have reached the terminal', async t => {
  const { composer, nodes, send } = await fixture(t, () => Promise.reject(new Error('Input delivery was not confirmed.')));
  await send('Run the tests.');
  assert.match(composer.insertBlocked(), /unlock the draft/);
  assert.match(composer.insert('more'), /unlock the draft/);
  assert.equal(nodes['composer-text'].value, 'Run the tests.');
  // I checked the terminal unlocks the draft. Then a prompt goes in after the text.
  nodes['composer-review'].onclick();
  assert.equal(composer.insertBlocked(), undefined);
  nodes['composer-text'].setSelectionRange(14, 14);
  assert.equal(composer.insert(' Then push.'), undefined);
  assert.equal(nodes['composer-text'].value, 'Run the tests. Then push.');
  await composer.flush();
});

test('the text stays on while an action of the view runs, and Send and the files wait', async t => {
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve());
  const text = nodes['composer-text'];
  text.value = 'Write during the start.';
  text.oninput();
  assert.equal(nodes['composer-submit'].disabled, false);
  // An action starts, such as a session start. The terminal is not attached yet.
  composer.controls(true, false);
  assert.equal(text.disabled, false);
  assert.equal(nodes['composer-submit'].disabled, true);
  assert.equal(nodes['composer-attach'].disabled, true);
  // A typed edit and a prompt go in, and they save as a draft.
  text.value += ' More.';
  text.oninput();
  assert.equal(composer.insertBlocked(), undefined);
  text.setSelectionRange(text.value.length, text.value.length);
  assert.equal(composer.insert(' Then push.'), undefined);
  await composer.flush();
  assert.equal(saved.at(-1).text, 'Write during the start. More. Then push.');
  // A pasted file does not start a second action. A note tells why.
  let kept = false;
  nodes.composer.onpaste({ clipboardData: { files: [{ name: 'screen.png', size: 1 }] }, preventDefault() { kept = true; } });
  assert.equal(kept, true);
  assert.equal(nodes['composer-status'].textContent, 'Wait for the current action to finish.');
  // The action ends with an attached terminal.
  composer.controls(false, true);
  assert.equal(nodes['composer-submit'].disabled, false);
  assert.equal(nodes['composer-attach'].disabled, false);
});

test('the editor holds the draft of its session while its draft watch is connected', async t => {
  const { composer, nodes, watch } = await fixture(t, () => Promise.resolve());
  assert.equal(composer.holds('one'), true);
  assert.equal(composer.holds('two'), false);
  assert.equal(composer.holds(''), false);
  // A view that opens another terminal of the session asks first, and then loads nothing.
  // So the text and the focus stay.
  nodes['composer-text'].focus();
  assert.equal(composer.focused, true);
  // After a lost watch, the next open loads the draft again.
  const first = watch();
  first.drop();
  await settle();
  assert.equal(composer.holds('one'), false);
  await new Promise(resolve => setTimeout(resolve, 650));
  await settle();
  assert.notEqual(watch(), first, 'the watch connected again');
  assert.equal(composer.holds('one'), true);
  await composer.select('');
  assert.equal(composer.holds('one'), false);
});

test('the text is off from the start of a send, so a later edit is not part of the message', async t => {
  const { composer, nodes, saved, writes, delay, release } = await fixture(t, () => Promise.resolve());
  const text = nodes['composer-text'];
  text.value = 'First message.';
  text.oninput();
  // The first save of the send waits. The user cannot write the next message into it.
  delay();
  const sent = nodes['composer-submit'].onclick();
  await settle();
  assert.equal(text.disabled, true);
  assert.match(composer.insertBlocked(), /Wait for the current action/);
  assert.match(composer.insert(' Next draft.'), /Wait for the current action/);
  assert.equal(text.value, 'First message.');
  release();
  await sent;
  await settle();
  assert.equal(saved.find(draft => draft.pending).text, 'First message.');
  assert.equal(writes.length, 1);
  assert.equal(text.value, '');
  assert.equal(text.disabled, false);
  assert.equal(composer.insertBlocked(), undefined);
});

test('a send whose first save fails turns the text on again, with its draft', async t => {
  const { composer, nodes, saved, writes, delay, release, fail } = await fixture(t, () => Promise.resolve());
  const text = nodes['composer-text'];
  text.value = 'First message.';
  text.oninput();
  delay();
  fail('The archive is not available.');
  const sent = nodes['composer-submit'].onclick();
  await settle();
  assert.equal(text.disabled, true);
  release();
  await sent;
  await settle();
  assert.equal(writes.length, 0);
  assert.equal(text.disabled, false);
  assert.equal(text.value, 'First message.');
  assert.equal(composer.insertBlocked(), undefined);
  assert.match(nodes['composer-status'].textContent, /The archive is not available/);
  // The next save has the draft.
  await composer.flush();
  assert.equal(saved.at(-1).text, 'First message.');
  assert.equal(saved.at(-1).pending, false);
});

test('the remove button of a new file is off until its upload ends', async t => {
  const { nodes, saved, delay, release } = await fixture(t, () => Promise.resolve());
  // The save of the attachment reference waits, so the upload still runs.
  delay();
  const file = { name: 'screen.png', size: 3, type: 'image/png', arrayBuffer: async () => new Uint8Array([1, 2, 3]).buffer };
  nodes.composer.onpaste({ clipboardData: { files: [file] }, preventDefault() {} });
  for (let turn = 0; turn < 5; turn++) await settle();
  const remove = () => nodes['composer-files'].querySelectorAll('button');
  assert.equal(remove().length, 1, 'the file shows before its reference is saved');
  assert.equal(nodes['composer-attach'].disabled, true);
  assert.equal(remove()[0].disabled, true);
  release();
  for (let turn = 0; turn < 5; turn++) await settle();
  assert.deepEqual(saved.at(-1).attachments, ['file-screen.png']);
  assert.equal(nodes['composer-attach'].disabled, false);
  assert.equal(remove()[0].disabled, false);
});

test('an upload is not an action of the page, and the open of another session stops it', async t => {
  let actions = 0;
  const { composer, nodes, uploads, holdUploads } = await fixture(t, () => Promise.resolve(), { action: work => { actions++; return work(); } });
  holdUploads();
  const text = nodes['composer-text'];
  text.value = 'Look at this photo.';
  text.oninput();
  assert.equal(nodes['composer-submit'].disabled, false);
  const file = { name: 'photo.jpg', size: 3, type: 'image/jpeg', arrayBuffer: async () => new Uint8Array([1, 2, 3]).buffer };
  nodes.composer.onpaste({ clipboardData: { files: [file] }, preventDefault() {} });
  for (let turn = 0; turn < 5; turn++) await settle();
  // Only the editor waits for the upload. The text stays on.
  assert.equal(actions, 0);
  assert.equal(uploads.length, 1);
  assert.equal(nodes['composer-status'].textContent, 'Copying photo.jpg…');
  assert.equal(nodes['composer-submit'].disabled, true);
  assert.equal(nodes['composer-attach'].disabled, true);
  assert.equal(text.disabled, false);
  // A second file waits for the end of the upload.
  nodes.composer.onpaste({ clipboardData: { files: [file] }, preventDefault() {} });
  assert.equal(nodes['composer-status'].textContent, 'Wait for the current action to finish.');
  assert.equal(uploads.length, 1);
  // A save during the upload keeps the upload status.
  text.value = 'Look at this photo. It is from today.';
  text.oninput();
  await composer.flush();
  assert.equal(nodes['composer-status'].textContent, 'Copying photo.jpg…');
  uploads[0].resolve({ id: 'file-photo.jpg', name: 'photo.jpg', path: '/fixture/photo.jpg' });
  for (let turn = 0; turn < 5; turn++) await settle();
  await composer.flush();
  assert.equal(nodes['composer-status'].textContent, 'Draft saved');
  assert.equal(nodes['composer-attach'].disabled, false);
  nodes.composer.onpaste({ clipboardData: { files: [file] }, preventDefault() {} });
  for (let turn = 0; turn < 5; turn++) await settle();
  assert.equal(uploads.length, 2);
  await composer.select('two');
  await settle();
  assert.equal(uploads[1].init.signal.aborted, true, 'the open of another session stops the upload');
  assert.equal(nodes['composer-attach'].disabled, false);
  assert.doesNotMatch(nodes['composer-status'].textContent, /canceled/i);
});

test('the open of another session during a save between two files stops the upload', async t => {
  const { composer, nodes, uploads, delay, release } = await fixture(t, () => Promise.resolve());
  const file = name => ({ name, size: 3, type: 'image/jpeg', arrayBuffer: async () => new Uint8Array([1, 2, 3]).buffer });
  delay();
  nodes.composer.onpaste({ clipboardData: { files: [file('a.jpg'), file('b.jpg')] }, preventDefault() {} });
  for (let turn = 0; turn < 5; turn++) await settle();
  // The save of the first file waits, so the second file has not started.
  assert.equal(uploads.length, 1);
  const selected = composer.select('two');
  release();
  await selected;
  for (let turn = 0; turn < 5; turn++) await settle();
  assert.equal(uploads.length, 1, 'the second file does not start');
  assert.equal(nodes['composer-status'].textContent, 'Draft saved');
  assert.equal(nodes['composer-attach'].disabled, false);
});

// draftHost is the draft form of a session that did not start. starts gets the draft
// revision of each start, or zero for a start without a message. The form closes at the
// start, as the app does.
function draftHost(delivery) {
  const starts = [];
  const form = { open: true };
  return { starts, form, host: {
    draft: () => form.open ? { ready: true, delivery, label: 'Start session', target: 'the session' } : null,
    start: async message => { starts.push(message); form.open = false; },
  } };
}

test('on a draft, the button and the shortcut start the session, also without a message', async t => {
  const { starts, form, host } = draftHost('argument');
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  assert.equal(nodes['composer-submit-label'].textContent, 'Start session');
  assert.equal(nodes['composer-submit'].disabled, false);
  // A screen reader hears what the shortcut does on a draft.
  assert.equal(nodes['composer-help'].textContent, 'Enter adds a line. Command+Enter or Ctrl+Enter starts the session.');
  await nodes['composer-submit'].onclick();
  assert.deepEqual([starts, saved.length], [[0], 0]);
  form.open = false;
  composer.controls(false, true);
  assert.equal(nodes['composer-submit-label'].textContent, 'Send');
  assert.equal(nodes['composer-help'].textContent, 'Enter adds a line. Command+Enter or Ctrl+Enter sends the message.');
});

test('a start passes the saved revision of the message, and the text is off from the click', async t => {
  const { starts, host } = draftHost('argument');
  const { composer, nodes, saved, watch, advance, delay, release, reports } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  const text = nodes['composer-text'];
  text.value = 'Original text';
  text.oninput();
  // The save of the start waits. Another view saves its draft in that time.
  delay();
  const started = nodes['composer-submit'].onclick();
  await settle();
  assert.equal(text.disabled, true);
  assert.match(composer.insertBlocked(), /Wait for the current action/);
  advance(9);
  watch().reply(pushed(9, 'Second tab text'));
  await settle();
  // The draft of the other view does not replace the message of this start.
  assert.equal(text.value, 'Original text');
  release();
  await started;
  await settle();
  assert.equal(saved.at(-1).text, 'Original text');
  assert.deepEqual(starts, [saved.at(-1).revision]);
  assert.equal(text.disabled, false);
  assert.equal(reports() > 0, true);
});

test('a send from another view during the save of a start stops the start', async t => {
  const { starts, host } = draftHost('argument');
  const { composer, nodes, reject } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  const text = nodes['composer-text'];
  text.value = 'Original text';
  text.oninput();
  // Another view sent a message. The server rejects the save of this start and returns
  // the pending draft of that send.
  reject({ draft: { revision: 5, text: 'Their message', attachments: [], pending: true }, attachments: [] });
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(starts, []);
  assert.equal(text.value, 'Their message');
  assert.equal(nodes['composer-status'].textContent, 'A message was sent from another view. Your last edit here was not saved.');
});

test('a start keeps the message in the editor for a tool that takes none in its command', async t => {
  const { starts, host } = draftHost('manual');
  const { composer, nodes, saved, writes } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  const text = nodes['composer-text'];
  text.value = 'Later message';
  text.oninput();
  await nodes['composer-submit'].onclick();
  await settle();
  // The start names no message, and nothing goes to the terminal.
  assert.deepEqual([starts, writes], [[0], []]);
  assert.deepEqual([saved.at(-1).text, saved.at(-1).pending], ['Later message', false]);
  assert.equal(text.value, 'Later message');
  assert.equal(text.disabled, false);
  assert.equal(nodes['composer-status'].textContent, 'The message stays in the editor. Send it when the terminal is ready.');
});

test('startup steps that stop leave the message of the start as the saved draft', async t => {
  const { starts, host } = draftHost('argument');
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  const text = nodes['composer-text'];
  text.value = 'Message for a step';
  text.oninput();
  await nodes['composer-submit'].onclick();
  await settle();
  // The draft stays until a step types the message at the prompt of the CLI.
  assert.deepEqual(starts, [saved.at(-1).revision]);
  assert.equal(nodes['composer-status'].textContent, 'Starting the session with this message…');
  composer.startupStopped();
  assert.equal(nodes['composer-status'].textContent, 'Draft saved');
  assert.deepEqual([text.disabled, text.value], [false, 'Message for a step']);
  // A later status of the editor stays.
  text.value = 'Edited';
  text.oninput();
  composer.startupStopped();
  assert.equal(nodes['composer-status'].textContent, 'Saving draft…');
});

test('a start with a message that fails turns the text on again, with its saved draft', async t => {
  const starts = [];
  let failure = null;
  // The draft form stays open, because the start fails. The app shows the error there.
  const host = {
    draft: () => ({ ready: true, delivery: 'argument', label: 'Start session', target: 'the session' }),
    start: async message => { starts.push(message); if (failure) throw failure; },
  };
  const { composer, nodes, saved, reports } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  const text = nodes['composer-text'];
  text.value = 'Message with a problem';
  text.oninput();
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(starts, [saved.at(-1).revision]);
  assert.equal(nodes['composer-status'].textContent, 'Draft saved');
  assert.deepEqual([text.disabled, text.value, reports()], [false, 'Message with a problem', 0]);
  // The start can also fail before its request, for example when the form cannot save.
  failure = new Error('This draft cannot start now.');
  await assert.rejects(nodes['composer-submit'].onclick(), /cannot start now/);
  await settle();
  assert.equal(nodes['composer-status'].textContent, 'Draft saved');
  assert.deepEqual([text.disabled, text.value, reports()], [false, 'Message with a problem', 0]);
});

const handoff = 'Continue the work of bbflow session one.';

test('the handoff prompt is the start of the draft text, and a blank line comes before the rest', () => {
  assert.equal(withHandoff(handoff, ''), handoff);
  assert.equal(withHandoff(handoff, 'Run the tests.'), `${handoff}\n\nRun the tests.`);
  assert.equal(handoffRest(handoff, handoff), '');
  assert.equal(handoffRest(`${handoff}\n\nRun the tests.`, handoff), 'Run the tests.');
  assert.equal(handoffRest(`${handoff} More.`, handoff), undefined, 'a changed prompt is plain text');
  assert.equal(handoffRest(`Before\n\n${handoff}`, handoff), undefined);
  assert.equal(handoffRest(handoff, ''), undefined);
});

test('the handoff block goes at the top of the message, and the editor keeps its text', async t => {
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve());
  type(nodes, 'Run the tests.');
  assert.match(composer.addHandoff(), /not available/);
  composer.handoff('one', handoff);
  assert.equal(composer.addHandoff(), undefined);
  assert.equal(nodes['composer-text'].value, 'Run the tests.');
  assert.equal(nodes['composer-files'].children.length, 1);
  // A second add changes nothing.
  assert.equal(composer.addHandoff(), undefined);
  type(nodes, 'Run the tests first.');
  await composer.flush();
  assert.equal(saved.at(-1).text, `${handoff}\n\nRun the tests first.`);
  // The label shows the text of the prompt below the block, and a second click hides it.
  nodes['composer-files'].children[0].children[0].onclick();
  assert.equal(nodes['composer-files'].children[1].textContent, handoff);
  nodes['composer-files'].children[0].children[0].onclick();
  assert.equal(nodes['composer-files'].children.length, 1);
  // The remove button of the block removes only the prompt.
  nodes['composer-files'].children[0].children[1].onclick();
  assert.equal(nodes['composer-files'].children.length, 0);
  await composer.flush();
  assert.equal(saved.at(-1).text, 'Run the tests first.');
});

test('a draft that starts with the handoff prompt shows the block, also when the prompt loads later', async t => {
  const { composer, nodes, watch, advance } = await fixture(t, () => Promise.resolve());
  advance(4);
  watch().reply(pushed(4, `${handoff}\n\nFrom another view.`));
  await settle();
  assert.equal(nodes['composer-text'].value, `${handoff}\n\nFrom another view.`);
  composer.handoff('one', handoff);
  assert.equal(nodes['composer-text'].value, 'From another view.');
  assert.equal(nodes['composer-files'].children.length, 1);
  // The prompt of another session changes nothing.
  composer.handoff('two', 'Other prompt.');
  assert.equal(nodes['composer-text'].value, 'From another view.');
});

test('a send with the handoff block sends the prompt first, then the block goes away', async t => {
  const { composer, nodes, saved, send } = await fixture(t, () => Promise.resolve());
  composer.handoff('one', handoff);
  composer.addHandoff();
  // The block alone is a message.
  assert.equal(nodes['composer-submit'].disabled, false);
  await send('Run the tests.');
  assert.deepEqual(saved.filter(draft => draft.pending).map(draft => draft.text), [`${handoff}\n\nRun the tests.`]);
  assert.equal(nodes['composer-files'].children.length, 0);
  assert.equal(nodes['composer-text'].value, '');
  assert.equal(saved.at(-1).text, '');
  // The next message has no prompt.
  await send('Push.');
  assert.deepEqual(saved.filter(draft => draft.pending).map(draft => draft.text), [`${handoff}\n\nRun the tests.`, 'Push.']);
});

test('a start passes the handoff block in the message', async t => {
  const { starts, host } = draftHost('argument');
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  composer.handoff('one', handoff);
  composer.addHandoff();
  await nodes['composer-submit'].onclick();
  await settle();
  assert.equal(saved.at(-1).text, handoff);
  assert.deepEqual(starts, [saved.at(-1).revision]);
});

test('in an ended session, the button, its tooltip, and the help name the new terminal', async t => {
  const starts = [];
  const host = {
    draft: () => ({ ready: true, delivery: 'argument', label: 'Start new terminal', target: 'a new terminal' }),
    start: async message => { starts.push(message); },
  };
  const { composer, nodes } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  assert.equal(nodes['composer-submit-label'].textContent, 'Start new terminal');
  assert.equal(nodes['composer-submit'].title, 'Start a new terminal (⌘Enter or Ctrl+Enter)');
  assert.equal(nodes['composer-help'].textContent, 'Enter adds a line. Command+Enter or Ctrl+Enter starts a new terminal.');
});

test('a chat starts only with a message', async t => {
  const starts = [];
  const host = {
    draft: () => ({ ready: true, delivery: 'argument', label: 'Send', target: 'the next turn', message: true }),
    start: async message => { starts.push(message); },
  };
  const { composer, nodes } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  assert.equal(nodes['composer-submit'].disabled, true);
  composer.startDraft();
  await settle();
  assert.deepEqual(starts, []);
  type(nodes, 'next request');
  composer.controls(false, false);
  assert.equal(nodes['composer-submit'].disabled, false);
  await composer.flush();
});

// A chat whose turn runs until stopTurn. problem is the reason that stopTurn gives when
// the next turn cannot start. gate holds the end of the stop until the test opens it.
function turnHost(problem = '', gate = null) {
  const calls = [];
  const state = { running: true };
  return { calls, state, host: {
    turn: () => state.running,
    stopTurn: async () => { calls.push('stop'); await gate?.promise; state.running = false; return problem; },
    draft: () => (state.running ? { ready: false, delivery: 'argument', label: 'Send', target: 'the next turn', message: true }
      : { ready: true, delivery: 'argument', label: 'Send', target: 'the next turn', message: true }),
    start: async message => { calls.push(`start ${message}`); },
  } };
}

function gated() {
  let open;
  const promise = new Promise(resolve => { open = resolve; });
  return { promise, open };
}

test('during a chat turn, the button stops the turn, and a message makes it stop and send', async t => {
  const { calls, state, host } = turnHost();
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  assert.equal(nodes['composer-submit-label'].textContent, 'Stop');
  assert.equal(nodes['composer-submit'].disabled, false);
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(calls, ['stop']);
  state.running = true;
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  assert.equal(nodes['composer-submit-label'].textContent, 'Stop and send');
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(calls, ['stop', 'stop', `start ${saved.at(-1).revision}`]);
  assert.equal(nodes['composer-submit-label'].textContent, 'Send');
});

test('during a chat turn, the shortcut stops and sends a message, and does nothing without one', async t => {
  const { calls, state, host } = turnHost();
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve(), host);
  const shortcut = () => nodes['composer-text'].onkeydown({ key: 'Enter', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, repeat: false, preventDefault() {} });
  composer.controls(false, false);
  shortcut();
  await settle();
  assert.deepEqual(calls, []);
  assert.equal(state.running, true);
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  assert.equal(nodes['composer-help'].textContent, 'Enter adds a line. Command+Enter or Ctrl+Enter stops the turn and sends the message.');
  shortcut();
  await settle();
  assert.deepEqual(calls, ['stop', `start ${saved.at(-1).revision}`]);
});

test('a stop and send keeps the message and the reason when the next turn cannot start', async t => {
  const reason = 'The turn stopped. The next turn starts a new session. Check the message, then send it.';
  const { calls, host } = turnHost(reason);
  const { composer, nodes } = await fixture(t, () => Promise.resolve(), host);
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  // The click comes before the save of the edit.
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(calls, ['stop']);
  assert.equal(nodes['composer-text'].value, 'Skip the slow test');
  assert.equal(nodes['composer-status'].textContent, reason);
  // No later save replaces the reason.
  await new Promise(resolve => setTimeout(resolve, 500));
  await settle();
  assert.equal(nodes['composer-status'].textContent, reason);
});

test('a stop and send fixes the message at the click, and sends the revision of the click', async t => {
  const gate = gated();
  const { calls, host } = turnHost('', gate);
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve(), host);
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  const click = nodes['composer-submit'].onclick();
  await settle();
  const revision = saved.at(-1).revision;
  assert.equal(saved.at(-1).text, 'Skip the slow test');
  // The stop takes time. The text, the inserts, and the files are off until the start.
  assert.equal(nodes['composer-text'].disabled, true);
  assert.equal(nodes['composer-attach'].disabled, true);
  assert.equal(composer.insertBlocked(), 'Wait for the current action to finish.');
  assert.equal(nodes['composer-submit-label'].textContent, 'Stopping…');
  gate.open();
  await click;
  await settle();
  assert.deepEqual(calls, ['stop', `start ${revision}`]);
});

test('a stop and send sends nothing when another view changed the message during the stop', async t => {
  const gate = gated();
  const { calls, host } = turnHost('', gate);
  const { composer, nodes, saved, watch } = await fixture(t, () => Promise.resolve(), host);
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  const click = nodes['composer-submit'].onclick();
  await settle();
  watch().reply(pushed(saved.at(-1).revision + 1, 'their draft'));
  await settle();
  // The draft of the other view waits until the stop ends.
  assert.equal(nodes['composer-text'].value, 'Skip the slow test');
  gate.open();
  await click;
  await settle();
  assert.deepEqual(calls, ['stop']);
  assert.equal(nodes['composer-text'].value, 'their draft');
  assert.equal(nodes['composer-status'].textContent, 'The turn stopped. Another view changed the message, so it was not sent.');
});

test('a stop and send stops nothing when the save finds a send from another view', async t => {
  const { calls, host } = turnHost();
  const { composer, nodes, reject } = await fixture(t, () => Promise.resolve(), host);
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  // Another view sent a message, so the server rejects the save of this edit.
  reject({ draft: { revision: 4, text: '', attachments: [], pending: false }, attachments: [] });
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(calls, []);
  assert.equal(nodes['composer-status'].textContent, 'A message was sent from another view. Your last edit here was not saved.');
});

test('a stop and send keeps the message while the view holds the start for the handoff offer', async t => {
  const { calls, state, host } = turnHost();
  let composer;
  // The view reads the handoff offer, and it holds the start, when the stop ends.
  const { composer: shown, nodes } = await fixture(t, () => Promise.resolve(),
    { ...host, stopTurn: async () => { calls.push('stop'); state.running = false; composer.holdStart(true); return ''; } });
  composer = shown;
  type(nodes, 'Skip the slow test');
  composer.controls(false, false);
  await nodes['composer-submit'].onclick();
  await settle();
  assert.deepEqual(calls, ['stop']);
  assert.equal(nodes['composer-status'].textContent, 'The turn stopped. The message stays in the editor.');
  composer.holdStart(false);
});

test('a start waits until the view applied the handoff offer, also for two reads', async t => {
  const starts = [];
  const host = {
    draft: () => ({ ready: true, delivery: 'argument', label: 'Start new terminal', target: 'a new terminal' }),
    start: async message => { starts.push(message); },
  };
  const { composer, nodes, watch, advance } = await fixture(t, () => Promise.resolve(), host);
  composer.controls(false, false);
  composer.holdStart(true);
  composer.holdStart(true);
  assert.equal(nodes['composer-submit'].disabled, true);
  await nodes['composer-submit'].onclick();
  assert.deepEqual(starts, [], 'a held start sends nothing');
  composer.holdStart(false);
  assert.equal(nodes['composer-submit'].disabled, true, 'the second read still holds');
  // The reply of the server brings the draft with the prompt.
  composer.handoff('one', handoff);
  advance(3);
  composer.pushed(pushed(3, handoff).composer);
  composer.holdStart(false);
  assert.equal(nodes['composer-submit'].disabled, false);
  assert.equal(nodes['composer-files'].children.length, 1);
  await nodes['composer-submit'].onclick();
  await settle();
  assert.equal(starts.length, 1);
  void watch;
});

test('the handoff prompt does not go into a message that it would make too long', async t => {
  const { composer, nodes, saved } = await fixture(t, () => Promise.resolve());
  composer.handoff('one', handoff);
  type(nodes, 'x'.repeat(64 * 1024 - handoff.length - 1));
  assert.match(composer.addHandoff(), /does not fit/);
  assert.equal(nodes['composer-files'].children.length, 0);
  await composer.flush();
  assert.equal(saved.at(-1).text.startsWith(handoff), false);
  type(nodes, 'short');
  assert.equal(composer.addHandoff(), undefined);
  await composer.flush();
  assert.equal(saved.at(-1).text, `${handoff}\n\nshort`);
});
