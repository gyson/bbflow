import { test } from 'node:test';
import assert from 'node:assert/strict';
import { call, Peer, SharedCalls, VERSION, encodeBytes, decodeBytes, responseLimit, modelListLimit, quietLimit, titleTestLimit, upload } from './dist/protocol.js';
import { composeInput, sendShortcut } from './dist/composer.js';

class Socket {
  readyState = 1;
  bufferedAmount = 0;
  sent = [];
  send(text) { this.sent.push(JSON.parse(text)); }
  close() { this.readyState = 3; }
  receive(message) { this.onmessage({ data: JSON.stringify(message) }); }
}
const server = { protocol: VERSION, instance: 'instance', dataDir: '/test', port: 1234 };
const request = { operation: 'session-resume', session: 'one', size: { rows: 24, cols: 80 } };

test('UTF-8, binary control bytes, and large paste round-trip without loss', () => {
  const bytes = new Uint8Array([...new TextEncoder().encode('你好\r\u001b[200~paste\u001b[201~'), 0, 255, 3]);
  assert.deepEqual(decodeBytes(encodeBytes(bytes)), bytes);
  const large = new Uint8Array(100000).fill(255);
  assert.deepEqual(decodeBytes(encodeBytes(large)), large);
});

test('verify identity before sending any request', () => {
  for (const field of ['protocol', 'instance', 'dataDir', 'port']) {
    let error;
    const peer = new Peer(server, request, { error: e => { error = e; } }, Socket, 'localhost:1234');
    peer.socket.receive({ type: 'server', server: { ...server, [field]: 'wrong' } });
    assert.equal(peer.socket.sent.length, 0);
    assert.match(error.message, field === 'instance' ? /bbflow restarted/ : /server changed/);
    assert.equal(peer.socket.readyState, 3);
  }
});

test('every active view can send input and leaves by closing its connection', () => {
  const peer = new Peer(server, request, {}, Socket, 'localhost:1234');
  peer.socket.receive({ type: 'server', server });
  assert.equal(peer.send({ type: 'input', data: 'eA==' }), false);
  peer.socket.receive({ type: 'session', session: 'one', active: true });
  assert.equal(peer.send({ type: 'input', data: 'eA==' }), true);
  assert.equal(peer.send({ type: 'signal', signal: 2 }), true);
  assert.equal(peer.send({ type: 'resize', size: { rows: 24, cols: 80 } }), true);
  const sent = peer.socket.sent.length;
  peer.close();
  assert.equal(peer.send({ type: 'input', data: 'eQ==' }), false);
  assert.equal(peer.socket.sent.length, sent);
  assert.equal(peer.socket.readyState, 3);
});

test('lost connection reports uncertain delivery without sending again', () => {
  const errors = [];
  const peer = new Peer(server, request, { error: e => errors.push(e) }, Socket, 'localhost:1234');
  peer.socket.receive({ type: 'server', server });
  peer.socket.receive({ type: 'session', active: true });
  peer.send({ type: 'input', data: 'eA==' });
  peer.socket.onclose();
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /Input was not resent/);
  assert.equal(peer.socket.sent.length, 2);
  assert.equal(peer.active, false);
  assert.equal(errors[0].fromServer, false);
});

test('an error reply from the server is marked apart from a transport failure', () => {
  const errors = [];
  const peer = new Peer(server, request, { error: e => errors.push(e) }, Socket, 'localhost:1234');
  peer.socket.receive({ type: 'server', server });
  peer.socket.receive({ type: 'error', error: 'invalid value' });
  assert.equal(errors[0].message, 'invalid value');
  assert.equal(errors[0].fromServer, true);
  assert.equal(errors[0].retryable, false);
});

test('ended-session replay remains read-only and closes without a loss warning', () => {
  const errors = [];
  const peer = new Peer(server, request, { error: e => errors.push(e) }, Socket, 'localhost:1234');
  peer.socket.receive({ type: 'server', server });
  peer.socket.receive({ type: 'session', session: 'one', status: 'exited' });
  assert.equal(peer.send({ type: 'input', data: 'eA==' }), false);
  peer.socket.receive({ type: 'history-end' });
  peer.socket.onclose();
  assert.deepEqual(errors, []);
});

test('slow network detaches without queueing more input', () => {
  let error;
  const messages = [];
  const peer = new Peer(server, request, { error: e => { error = e; }, message: m => messages.push(m) }, Socket, 'localhost:1234');
  peer.socket.receive({ type: 'server', server });
  peer.socket.receive({ type: 'session', active: true });
  peer.socket.bufferedAmount = 2 * 1024 * 1024;
  assert.equal(peer.send({ type: 'input', data: 'eA==' }), false);
  assert.match(error.message, /Some input may have been delivered/);
  assert.equal(peer.socket.sent.length, 1);
  assert.equal(peer.socket.readyState, 3);
  peer.socket.receive({ type: 'frame', revision: 1, full: true, size: { cols: 80, rows: 24 }, data: 'eA==' });
  assert.equal(messages.length, 1); // Drop events queued after failure or closure.
});

test('composer preserves multiline Unicode as one paste followed by Enter', () => {
  assert.equal(composeInput('fix café\r\nsecond\tline', [], true), '\x1b[200~fix café\rsecond\tline\x1b[201~\r');
  assert.equal(composeInput('single line', [], false), 'single line\r');
  assert.throws(() => composeInput('first\nsecond', [], false), /bracketed paste/);
  assert.throws(() => composeInput('tab\there', [], false), /bracketed paste/);
  assert.throws(() => composeInput('escape\x1b[201~bad', [], true), /control characters/);
  assert.throws(() => composeInput('', [], true), /Write a message/);
  assert.throws(() => composeInput('é'.repeat(33000), [], true), /64 KiB/);
});

test('composer references files with quoted paths, preserving shell metacharacters', () => {
  const files = [{ path: "/cache/a'b $(echo hello).txt" }];
  assert.equal(composeInput('Read this', files, true), "\x1b[200~Read this\r\r'/cache/a'\\''b $(echo hello).txt'\x1b[201~\r");
  assert.throws(() => composeInput('Read this', files, false), /bracketed paste/);
  assert.throws(() => composeInput('', [{ path: '/cache/unsafe\x1bpath' }], true), /control characters/);
});

test('Command-Enter or Ctrl+Enter sends, and plain Enter adds a line', () => {
  const key = (options) => ({ key: 'Enter', metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, isComposing: false, ...options });
  assert.equal(sendShortcut(key({ metaKey: true })), true);
  assert.equal(sendShortcut(key({ ctrlKey: true })), true);
  assert.equal(sendShortcut(key({})), false, 'plain Enter');
  assert.equal(sendShortcut(key({ metaKey: true, shiftKey: true })), false, 'Shift');
  assert.equal(sendShortcut(key({ ctrlKey: true, altKey: true })), false, 'Alt');
  assert.equal(sendShortcut(key({ metaKey: true, isComposing: true })), false, 'input method composition');
  assert.equal(sendShortcut(key({ key: 'a', metaKey: true })), false, 'another key');
});

test('input receipt is correlated and disconnect or exit never retries a submission', async () => {
  for (const outcome of ['receipt', 'error-receipt', 'disconnect', 'exit', 'close']) {
    const peer = new Peer(server, request, {}, Socket, 'localhost:1234');
    peer.socket.receive({ type: 'server', server });
    peer.socket.receive({ type: 'session', active: true });
    let settled = false;
    const sent = peer.writeInput('eA==', 'receipt-1').then(() => { settled = true; });
    const failed = outcome === 'receipt' ? null : assert.rejects(sent, /delivery|write failed/);
    peer.socket.receive({ type: 'input-ack', id: 'other-receipt' });
    await Promise.resolve();
    assert.equal(settled, false);
    await assert.rejects(peer.writeInput('eQ==', 'receipt-2'), /already in progress/);
    if (outcome === 'receipt') {
      peer.socket.receive({ type: 'input-ack', id: 'receipt-1' });
      await sent;
    } else if (outcome === 'error-receipt') {
      peer.socket.receive({ type: 'input-ack', id: 'receipt-1', error: 'write failed' });
    } else if (outcome === 'disconnect') peer.socket.onclose();
    else if (outcome === 'exit') peer.socket.receive({ type: 'exit' });
    else peer.close();
    if (failed) await failed;
    assert.equal(peer.socket.sent.length, 2);
    assert.deepEqual(peer.socket.sent[1], { type: 'input', id: 'receipt-1', data: 'eA==' });
    peer.close();
  }
});

test('read-only history acknowledges rendered frames without allowing input', () => {
  const peer = new Peer(server, request, {}, Socket, 'localhost:1234');
  peer.acknowledgeFrame(1);
  assert.equal(peer.socket.sent.length, 0);
  peer.socket.receive({ type: 'server', server });
  peer.socket.receive({ type: 'session', session: 'one', status: 'stopped' });
  peer.socket.receive({ type: 'frame', revision: 1, full: true, size: { cols: 80, rows: 24 } });
  assert.equal(peer.send({ type: 'input', data: 'eA==' }), false);
  peer.acknowledgeFrame(1);
  assert.deepEqual(peer.socket.sent.at(-1), { type: 'frame-ack', revision: 1 });
  peer.socket.receive({ type: 'history-end' });
  peer.acknowledgeFrame(1);
  assert.equal(peer.socket.sent.length, 2);
  peer.close();
});

// Open a shared connection and answer its greeting. Return the socket.
function greet(calls, sockets) {
  const socket = sockets.at(-1);
  socket.receive({ type: 'server', server });
  return socket;
}

function sharedCalls() {
  const sockets = [];
  class Recording extends Socket { constructor() { super(); sockets.push(this); } }
  return { calls: new SharedCalls(server, Recording, 'localhost:1234'), sockets };
}

test('calls share one connection, and each reply settles the call with its ID', async () => {
  const { calls, sockets } = sharedCalls();
  const first = calls.call({ operation: 'session-list', groups: [''] });
  const second = calls.call({ operation: 'settings-get' });
  assert.equal(sockets.length, 1);
  // The requests wait for the greeting. Then the connection becomes a shared connection.
  assert.equal(sockets[0].sent.length, 0);
  const socket = greet(calls, sockets);
  assert.deepEqual(socket.sent, [
    { type: 'request', request: { operation: 'calls', protocol: VERSION } },
    { type: 'request', id: '1', request: { operation: 'session-list', groups: [''] } },
    { type: 'request', id: '2', request: { operation: 'settings-get' } },
  ]);
  const third = calls.call({ operation: 'project-list' });
  assert.deepEqual(socket.sent.at(-1), { type: 'request', id: '3', request: { operation: 'project-list' } });
  // The server runs the calls at the same time, so the replies come in any order.
  socket.receive({ type: 'result', id: '3', result: ['project'] });
  socket.receive({ type: 'error', id: '2', error: 'invalid value' });
  socket.receive({ type: 'result', id: '1', result: { sessions: [] } });
  assert.deepEqual(await third, ['project']);
  assert.deepEqual(await first, { sessions: [] });
  await assert.rejects(second, error => error.message === 'invalid value' && error.fromServer && !error.retryable);
  assert.equal(sockets.length, 1);
  assert.equal(socket.readyState, 1);
});

test('a canceled call sends cancel, and the connection stays open for the other calls', async () => {
  const { calls, sockets } = sharedCalls();
  const controller = new AbortController();
  const search = calls.call({ operation: 'history-search', search: { query: 'needle', scope: 'all', matchCase: false } }, controller.signal);
  const other = calls.call({ operation: 'settings-get' });
  const socket = greet(calls, sockets);
  const rejected = assert.rejects(search, { name: 'AbortError' });
  controller.abort();
  await rejected;
  assert.deepEqual(socket.sent.at(-1), { type: 'cancel', id: '1' });
  // A late reply of the canceled call changes nothing.
  socket.receive({ type: 'result', id: '1', result: { hits: [] } });
  socket.receive({ type: 'result', id: '2', result: { revision: 1 } });
  assert.deepEqual(await other, { revision: 1 });
  assert.equal(socket.readyState, 1);
  // A call with a signal that was aborted sends nothing.
  const sent = socket.sent.length;
  await assert.rejects(calls.call({ operation: 'history-context', context: {} }, controller.signal), { name: 'AbortError' });
  assert.equal(socket.sent.length, sent);
});

test('a call canceled before the greeting is never sent', async () => {
  const { calls, sockets } = sharedCalls();
  const controller = new AbortController();
  const search = calls.call({ operation: 'history-search', search: { query: 'needle', scope: 'all', matchCase: false } }, controller.signal);
  const list = calls.call({ operation: 'project-list' });
  controller.abort();
  await assert.rejects(search, { name: 'AbortError' });
  const socket = greet(calls, sockets);
  assert.deepEqual(socket.sent.map(message => message.id ?? message.request.operation), ['calls', '2']);
  socket.receive({ type: 'result', id: '2', result: [] });
  assert.deepEqual(await list, []);
});

test('a lost connection fails the pending calls without sending them again', async () => {
  const { calls, sockets } = sharedCalls();
  const pending = [calls.call({ operation: 'settings-get' }), calls.call({ operation: 'session-archive', session: 'one', archived: true })];
  const socket = greet(calls, sockets);
  socket.onclose();
  for (const result of pending) await assert.rejects(result, error => /Connection lost/.test(error.message) && error.retryable && !error.fromServer);
  // The next call opens a new connection and sends only itself.
  const next = calls.call({ operation: 'project-list' });
  assert.equal(sockets.length, 2);
  const again = greet(calls, sockets);
  assert.deepEqual(again.sent.slice(1), [{ type: 'request', id: '3', request: { operation: 'project-list' } }]);
  again.receive({ type: 'result', id: '3', result: [] });
  assert.deepEqual(await next, []);
});

test('a restarted server fails each waiting call with the restart message', async () => {
  const { calls, sockets } = sharedCalls();
  const pending = [calls.call({ operation: 'settings-get' }), calls.call({ operation: 'project-list' })];
  sockets[0].receive({ type: 'server', server: { ...server, instance: 'next' } });
  for (const result of pending) await assert.rejects(result, /bbflow restarted/);
  assert.equal(sockets[0].sent.length, 0);
  assert.equal(sockets[0].readyState, 3);
});

test('an error without an ID ends the shared connection', async () => {
  const { calls, sockets } = sharedCalls();
  const pending = calls.call({ operation: 'settings-get' });
  const socket = greet(calls, sockets);
  socket.receive({ type: 'error', error: 'unsupported client protocol; rebuild the client and restart the server' });
  await assert.rejects(pending, error => /unsupported client protocol/.test(error.message) && error.fromServer);
  assert.equal(socket.readyState, 3);
});

test('a call times out alone while the server answers pings, and a ping without an answer ends the connection', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
  const { calls, sockets } = sharedCalls();
  const title = calls.call({ operation: 'title-test', settings: { titleTool: 'claude' } });
  const list = calls.call({ operation: 'session-list', groups: [''] });
  const socket = greet(calls, sockets);
  const listFailed = assert.rejects(list, /timed out/);
  // The view sends a ping every five seconds while calls wait, and the server answers.
  for (let elapsed = 0; elapsed < 15000; elapsed += 5000) {
    t.mock.timers.tick(5000);
    assert.deepEqual(socket.sent.at(-1).type === 'cancel' ? socket.sent.at(-2) : socket.sent.at(-1), { type: 'ping' });
    socket.receive({ type: 'pong' });
  }
  await listFailed;
  assert.ok(socket.sent.some(message => message.type === 'cancel' && message.id === '2'));
  assert.equal(socket.readyState, 1);
  // Without an answer, the connection counts as lost at the quiet limit after a ping. The
  // mock clock runs a timer only in a later tick than the tick that made it.
  const titleFailed = assert.rejects(title, /Connection timed out/);
  for (let elapsed = 0; elapsed < quietLimit + 5000; elapsed += 5000) t.mock.timers.tick(5000);
  await titleFailed;
  assert.equal(socket.readyState, 3);
});

test('a silent connection ends within the quiet limit, and the next call opens a new one', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
  const { calls, sockets } = sharedCalls();
  // The server greets and then sends nothing. The quiet limit is below the response limit.
  assert.ok(quietLimit < responseLimit({ operation: 'settings-get' }));
  const first = calls.call({ operation: 'settings-get' });
  const socket = greet(calls, sockets);
  const failed = assert.rejects(first, error => /Connection timed out/.test(error.message) && error.retryable);
  t.mock.timers.tick(quietLimit);
  await failed;
  assert.equal(socket.readyState, 3);
  // The next call opens a new connection, and the call that failed is not sent again.
  const second = calls.call({ operation: 'settings-get' });
  assert.equal(sockets.length, 2);
  const again = greet(calls, sockets);
  assert.deepEqual(again.sent.slice(1), [{ type: 'request', id: '2', request: { operation: 'settings-get' } }]);
  again.receive({ type: 'result', id: '2', result: { revision: 1 } });
  assert.deepEqual(await second, { revision: 1 });
});

test('a ping without an answer ends the connection, also after the last call times out', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
  const { calls, sockets } = sharedCalls();
  const list = calls.call({ operation: 'session-list', groups: [''] });
  const socket = greet(calls, sockets);
  const listFailed = assert.rejects(list, /Server response timed out/);
  // The server answers the ping of 5 seconds, and not the ping of 10 seconds.
  t.mock.timers.tick(5000);
  socket.receive({ type: 'pong' });
  t.mock.timers.tick(7000);
  await listFailed;
  assert.equal(socket.readyState, 1);
  t.mock.timers.tick(quietLimit);
  assert.equal(socket.readyState, 3);
  calls.call({ operation: 'project-list' }).catch(() => {});
  assert.equal(sockets.length, 2);
  sockets[1].onclose();
});

test('a canceled call expects no reply, so the connection stays open', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
  const { calls, sockets } = sharedCalls();
  const controller = new AbortController();
  const search = calls.call({ operation: 'history-search', search: { query: 'needle', scope: 'all', matchCase: false } }, controller.signal);
  const socket = greet(calls, sockets);
  const rejected = assert.rejects(search, { name: 'AbortError' });
  controller.abort();
  await rejected;
  t.mock.timers.tick(quietLimit * 3);
  assert.equal(socket.readyState, 1);
  assert.equal(socket.sent.filter(message => message.type === 'ping').length, 0);
});

test('call() shares one connection, and a file view uses its own', async () => {
  const sockets = [];
  const originalSocket = globalThis.WebSocket, originalLocation = globalThis.location;
  globalThis.WebSocket = class extends Socket { constructor() { super(); sockets.push(this); } };
  globalThis.location = { host: 'localhost:1234' };
  try {
    const list = call(server, { operation: 'session-list', groups: [''] });
    const config = call(server, { operation: 'session-config', session: 'one' });
    const file = call(server, { operation: 'workspace-file', session: 'one', diff: { baseline: 'head', path: 'a' } });
    assert.equal(sockets.length, 2);
    const [shared, own] = sockets;
    shared.receive({ type: 'server', server });
    own.receive({ type: 'server', server });
    assert.deepEqual(shared.sent.map(message => message.request.operation), ['calls', 'session-list', 'session-config']);
    assert.deepEqual(own.sent, [{ type: 'request', request: { operation: 'workspace-file', session: 'one', diff: { baseline: 'head', path: 'a' }, protocol: VERSION } }]);
    shared.receive({ type: 'result', id: '2', result: { id: 'one' } });
    shared.receive({ type: 'result', id: '1', result: { sessions: [] } });
    own.receive({ type: 'result', result: { path: 'a' } });
    assert.deepEqual(await Promise.all([list, config, file]), [{ sessions: [] }, { id: 'one' }, { path: 'a' }]);
    assert.equal(own.readyState, 3);
    assert.equal(shared.readyState, 1);
    shared.onclose();
  } finally {
    globalThis.WebSocket = originalSocket;
    globalThis.location = originalLocation;
  }
});

test('a title test waits longer than the server limit, and other requests keep their limit', t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
  const errors = { title: [], list: [] };
  const title = new Peer(server, { operation: 'title-test', settings: { titleTool: 'claude' } }, { error: e => errors.title.push(e) }, Socket, 'localhost:1234');
  const list = new Peer(server, { operation: 'session-list', groups: [''] }, { error: e => errors.list.push(e) }, Socket, 'localhost:1234');
  title.socket.receive({ type: 'server', server });
  list.socket.receive({ type: 'server', server });
  t.mock.timers.tick(13000);
  assert.equal(errors.list.length, 1);
  assert.match(errors.list[0].message, /timed out/);
  // The server stops a title tool after 90 seconds and then replies.
  t.mock.timers.tick(80000);
  assert.equal(errors.title.length, 0);
  let result;
  title.handlers.message = message => { result = message.result; };
  title.socket.receive({ type: 'result', result: { title: 'Fix it' } });
  assert.deepEqual(result, { title: 'Fix it' });
  assert.equal(errors.title.length, 0);
});

for (const operation of ['title-test', 'title-tool-set']) {
  test(`a ${operation} request without a reply times out after the title test limit`, t => {
    t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
    const errors = [];
    const peer = new Peer(server, { operation, settings: { titleTool: 'codex' } }, { error: e => errors.push(e) }, Socket, 'localhost:1234');
    peer.socket.receive({ type: 'server', server });
    t.mock.timers.tick(99000);
    assert.equal(errors.length, 0);
    t.mock.timers.tick(2000);
    assert.equal(errors.length, 1);
    assert.match(errors[0].message, /timed out/);
  });
}

test('running statuses keep a slow session start open until its session message', t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'] });
  const errors = [];
  const messages = [];
  const start = { operation: 'session-start', session: 'one', revision: 1, size: { rows: 24, cols: 80 } };
  const peer = new Peer(server, start, { error: e => errors.push(e), message: m => messages.push(m.type) }, Socket, 'localhost:1234');
  peer.socket.receive({ type: 'server', server });
  // The server fetches the base and creates the worktree for 30 seconds.
  for (let elapsed = 0; elapsed < 30000; elapsed += 5000) {
    t.mock.timers.tick(5000);
    peer.socket.receive({ type: 'status', status: 'running' });
  }
  assert.equal(errors.length, 0);
  peer.socket.receive({ type: 'session', session: 'one', active: true, notice: 'Could not fetch origin/main.' });
  assert.equal(peer.active, true);
  assert.deepEqual(messages.at(-1), 'session');
  // Without statuses, the same start times out.
  const silent = new Peer(server, start, { error: e => errors.push(e) }, Socket, 'localhost:1234');
  silent.socket.receive({ type: 'server', server });
  t.mock.timers.tick(13000);
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /timed out/);
});

test('an HTTPS page connects with wss, and an HTTP page with ws', () => {
  const original = globalThis.location;
  const urls = [];
  class Recording extends Socket { constructor(url) { super(); urls.push(url); } }
  try {
    // Remote access through an HTTPS proxy. A browser blocks ws:// on such a page.
    globalThis.location = { host: 'my-mac.example.ts.net', protocol: 'https:' };
    new Peer(server, request, {}, Recording).close();
    globalThis.location = { host: 'localhost:1234', protocol: 'http:' };
    new Peer(server, request, {}, Recording).close();
  } finally {
    globalThis.location = original;
  }
  assert.deepEqual(urls, ['wss://my-mac.example.ts.net/ws', 'ws://localhost:1234/ws']);
});

test('the browser waits for a model list and a title test longer than for other requests', () => {
  // The server stops a list command after 30 seconds and a title test after 90 seconds.
  assert.equal(responseLimit({ operation: 'tool-models', toolType: 'codex' }), modelListLimit);
  assert.ok(modelListLimit > 30000);
  assert.equal(responseLimit({ operation: 'title-test', settings: { titleTool: 'codex' } }), titleTestLimit);
  assert.equal(responseLimit({ operation: 'settings-get' }), 12000);
});

// withFetch runs work with reply as the fetch of the page. requests gets each request.
async function withFetch(reply, work) {
  const original = globalThis.fetch;
  const requests = [];
  globalThis.fetch = (url, init) => { requests.push({ url, init }); return reply(init); };
  try { await work(requests); } finally { globalThis.fetch = original; }
}

const photo = { name: 'my photo #1.jpg', size: 125000, type: 'image/jpeg' };

test('an upload sends the file in an HTTP request with the protocol version', async () => {
  const attachment = { id: 7, name: photo.name, mediaType: 'image/jpeg', size: 125000, path: '/fixture/7/my photo #1.jpg' };
  await withFetch(async () => ({ ok: true, text: async () => JSON.stringify(attachment) }), async requests => {
    assert.deepEqual(await upload(server, 'one', photo, new AbortController().signal), attachment);
    const [{ url, init }] = requests;
    assert.equal(url, '/upload?session=one&name=my+photo+%231.jpg');
    assert.equal(init.method, 'POST');
    assert.equal(init.body, photo);
    assert.deepEqual(init.headers, { 'Bbflow-Protocol': VERSION, 'Bbflow-Instance': 'instance' });
  });
});

test('an upload shows the error of the server, and a failed connection', async () => {
  const rejected = async () => ({ ok: false, statusText: 'Bad Request', text: async () => 'invalid file name or file larger than 32 MiB\n' });
  await withFetch(rejected, async () => {
    await assert.rejects(upload(server, 'one', photo, new AbortController().signal), { message: 'invalid file name or file larger than 32 MiB', fromServer: true });
  });
  await withFetch(async () => { throw new TypeError('Failed to fetch'); }, async () => {
    await assert.rejects(upload(server, 'one', photo, new AbortController().signal), { message: 'Connection failed. The file was not attached.', retryable: true });
  });
});

// The fetch of an abort test ends only at an abort of its request.
const untilAbort = init => new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))));

test('an abort stops the request of an upload', async () => {
  await withFetch(untilAbort, async requests => {
    const controller = new AbortController();
    const sent = upload(server, 'one', photo, controller.signal);
    controller.abort();
    await assert.rejects(sent, { name: 'AbortError' });
    assert.equal(requests[0].init.signal.aborted, true);
  });
});

test('the browser waits for an upload as long as its data takes at 1 Mbit/s', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  await withFetch(untilAbort, async requests => {
    const sent = upload(server, 'one', photo, new AbortController().signal);
    const failed = assert.rejects(sent, { message: 'Server response timed out.' });
    // 125000 bytes take one second at 1 Mbit/s.
    t.mock.timers.tick(12999);
    assert.equal(requests[0].init.signal.aborted, false);
    t.mock.timers.tick(1);
    assert.equal(requests[0].init.signal.aborted, true);
    await failed;
  });
});
