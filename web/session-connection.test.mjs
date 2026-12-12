import { transport } from './dist/protocol.js';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SessionConnection } from './dist/session-connection.js';
import { VERSION } from './dist/protocol.js';

const server = { protocol: VERSION, instance: 'fixture', dataDir: '/fixture', port: 1234 };
const size = { cols: 80, rows: 24 };
const resume = { operation: 'session-resume', session: 'one', size };

function fixture(t, request = resume) {
  t.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] });
  const sockets = [], frames = [], errors = [];
  class Socket {
    readyState = 1;
    bufferedAmount = 0;
    sent = [];
    constructor() { sockets.push(this); }
    send(text) { this.sent.push(text); }
    receive(message) { this.onmessage(message); }
    close() { this.readyState = 3; this.onclose?.(); }
  }
  const originalView = transport.View;
  transport.View = Socket;
  t.after(() => { transport.View = originalView; });
  for (const [name, value] of Object.entries({ location: { host: 'localhost:1234' } })) {
    const original = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, { value, configurable: true });
    t.after(() => {
      if (original) Object.defineProperty(globalThis, name, original);
      else delete globalThis[name];
    });
  }
  const connection = new SessionConnection(server, {
    options: {}, parser: { registerEscHandler() { return { dispose() {} }; } },
    resize() {}, write(_bytes, parsed) { frames.push(parsed); },
  }, request, {
    size: () => size, message() {}, ready() {},
    disconnected(error, retrying) { errors.push({ error, retrying }); },
  });
  t.after(() => connection.close());
  const greet = socket => socket.receive({ type: 'server', server });
  const attach = (socket, extra = {}) => {
    greet(socket);
    socket.receive({ type: 'session', session: 'one', active: true, ...extra });
    socket.receive({ type: 'frame', data: new Uint8Array(), revision: 1, full: true, size });
  };
  // xterm.js parses the queued writes of the outstanding frame and calls their callbacks
  // in order. A callback can queue another write.
  const parse = () => { while (frames.length) frames.shift()(); };
  return { connection, sockets, frames, errors, greet, attach, parse };
}

test('reconnect joins the known session, waits for a fresh frame, and never repeats input', async t => {
  const { connection, sockets, attach, parse } = fixture(t, {
    operation: 'session-start', session: 'one', revision: 1, size,
  });
  const opened = connection.connect();
  attach(sockets[0]);
  await opened;
  assert.equal(connection.ready, false);
  parse();
  assert.equal(connection.ready, true);
  const input = connection.peer.writeInput('eA==', 'one');
  const rejected = assert.rejects(input, /delivery was not confirmed/);
  sockets[0].close();
  await rejected;
  assert.equal(connection.ready, false);
  t.mock.timers.tick(500);
  assert.equal(sockets.length, 2);
  attach(sockets[1]);
  assert.deepEqual(sockets[1].sent, [{ type: 'request', instance: server.instance, request: { ...resume } }]);
  assert.equal(connection.ready, false);
  parse();
  assert.equal(connection.ready, true);
});

test('a view asks for each size once, also before the frame of that size arrives', async t => {
  const { connection, sockets, attach, parse } = fixture(t);
  const resizes = () => sockets.at(-1).sent.filter(message => message.type === 'resize').map(message => message.size);
  const opened = connection.connect();
  attach(sockets[0]);
  await opened;
  parse();
  // The request already asked for this size.
  assert.equal(connection.resize(size), false);
  const lower = { cols: 80, rows: 20 };
  assert.equal(connection.resize(lower), true);
  t.mock.timers.tick(500);
  // The frames still have the old size. Another fit gives the same size again.
  assert.equal(connection.resize(lower), false);
  t.mock.timers.tick(500);
  assert.deepEqual(resizes(), [lower]);
  // The area grows again before the frame of the lower size arrives.
  assert.equal(connection.resize(size), true);
  t.mock.timers.tick(500);
  assert.deepEqual(resizes(), [lower, size]);
  // A new connection asks again with the size of its request.
  sockets[0].close();
  t.mock.timers.tick(500);
  attach(sockets[1]);
  assert.equal(connection.resize(size), false);
  assert.equal(connection.resize(lower), true);
  t.mock.timers.tick(500);
  assert.deepEqual(resizes(), [lower]);
});

test('a fit asks for its size at once, and a size that waits does not follow it', async t => {
  const { connection, sockets, attach, parse } = fixture(t);
  const resizes = () => sockets.at(-1).sent.filter(message => message.type === 'resize').map(message => message.size);
  const opened = connection.connect();
  attach(sockets[0]);
  await opened;
  parse();
  const lower = { cols: 80, rows: 20 };
  const fitted = { cols: 60, rows: 18 };
  assert.equal(connection.resize(lower), true);
  connection.fit(fitted);
  assert.deepEqual(resizes(), [fitted]);
  t.mock.timers.tick(500);
  assert.deepEqual(resizes(), [fitted]);
  // The fit counts as asked, so the same size is not sent again.
  assert.equal(connection.resize(fitted), false);
});

test('a view asks for a size only after the size stayed the same for the settle time', async t => {
  const { connection, sockets, attach, parse } = fixture(t);
  const resizes = () => sockets.at(-1).sent.filter(message => message.type === 'resize').map(message => message.size);
  const opened = connection.connect();
  attach(sockets[0]);
  await opened;
  parse();
  // A drag gives a new size each 100 milliseconds. No size reaches the server.
  for (let cols = 81; cols <= 90; cols++) {
    assert.equal(connection.resize({ cols, rows: 24 }), true);
    t.mock.timers.tick(100);
  }
  assert.deepEqual(resizes(), []);
  // The drag ends. The last size reaches the server after the settle time.
  t.mock.timers.tick(399);
  assert.deepEqual(resizes(), []);
  t.mock.timers.tick(1);
  assert.deepEqual(resizes(), [{ cols: 90, rows: 24 }]);
  // Each frame of continuous output fits the view again. The same size keeps its wait.
  for (let frame = 0; frame < 9; frame++) {
    assert.equal(connection.resize({ cols: 95, rows: 24 }), true);
    t.mock.timers.tick(50);
  }
  assert.deepEqual(resizes(), [{ cols: 90, rows: 24 }]);
  t.mock.timers.tick(50);
  assert.deepEqual(resizes(), [{ cols: 90, rows: 24 }, { cols: 95, rows: 24 }]);
  connection.resize({ cols: 90, rows: 24 });
  t.mock.timers.tick(500);
  // A drag that returns to the size of the PTY sends nothing.
  connection.resize({ cols: 70, rows: 24 });
  t.mock.timers.tick(100);
  assert.equal(connection.resize({ cols: 90, rows: 24 }), false);
  t.mock.timers.tick(1000);
  assert.equal(resizes().length, 3);
  // Input of the user sends the size that waits at once, before the input. The timer
  // sends nothing more.
  const order = () => sockets.at(-1).sent.filter(message => message.type === 'resize' || message.type === 'input')
    .map(message => message.type === 'resize' ? `resize ${message.size.cols}` : `input ${message.id ?? message.data}`);
  connection.resize({ cols: 100, rows: 30 });
  t.mock.timers.tick(150);
  assert.equal(connection.peer.send({ type: 'input', data: 'key' }), true);
  assert.deepEqual(order().slice(-2), ['resize 100', 'input key']);
  t.mock.timers.tick(1000);
  assert.equal(resizes().length, 4);
  // A message of the message editor is input of the user too.
  connection.resize({ cols: 110, rows: 30 });
  t.mock.timers.tick(150);
  void connection.peer.writeInput('draft', 'draft-7').catch(() => {});
  assert.deepEqual(order().slice(-2), ['resize 110', 'input draft-7']);
  // A report does not send the size that waits. Input without such a size sends none.
  connection.resize({ cols: 120, rows: 30 });
  connection.peer.send({ type: 'input', data: 'focus', report: true });
  connection.peer.send({ type: 'signal', signal: 2 });
  assert.deepEqual(order().slice(-2), ['input draft-7', 'input focus']);
  t.mock.timers.tick(500);
  connection.peer.send({ type: 'input', data: 'later' });
  assert.deepEqual(order().slice(-3), ['input focus', 'resize 120', 'input later']);
  assert.equal(resizes().length, 6);
  // A closed view sends no size that waited.
  connection.resize({ cols: 60, rows: 20 });
  connection.close();
  t.mock.timers.tick(1000);
  assert.equal(resizes().length, 6);
});

test('a close ends a connect that still waits for its session', async t => {
  const { connection, sockets, greet } = fixture(t);
  const opened = connection.connect();
  greet(sockets[0]);
  const rejected = assert.rejects(opened, /Session view is closed/);
  connection.close();
  await rejected;
});

test('a close after the session message keeps the result of the connect', async t => {
  const { connection, sockets, attach } = fixture(t);
  const opened = connection.connect();
  attach(sockets[0]);
  connection.close();
  await opened;
});

test('leaving a session cancels retries and pending frame callbacks', async t => {
  const { connection, sockets, attach, parse } = fixture(t);
  const opened = connection.connect();
  attach(sockets[0]);
  await opened;
  sockets[0].close();
  connection.close();
  parse();
  t.mock.timers.tick(30000);
  assert.equal(sockets.length, 1);
  assert.equal(connection.ready, false);
  assert.equal(sockets[0].sent.some(message => message.type === 'frame-ack'), false);
});

test('reconnect backs off on transport errors but stops on identity mismatch', async t => {
  const { connection, sockets, errors } = fixture(t);
  const opened = assert.rejects(connection.connect(), /Connection lost/);
  sockets[0].close();
  await opened;
  t.mock.timers.tick(500);
  sockets[1].close();
  t.mock.timers.tick(999);
  assert.equal(sockets.length, 2);
  t.mock.timers.tick(1);
  sockets[2].receive({ type: 'server', server: { ...server, instance: 'replacement' } });
  t.mock.timers.tick(30000);
  assert.equal(sockets.length, 3);
  assert.equal(errors.at(-1).retrying, false);
  assert.equal(sockets[2].sent.length, 0);
});

test('an uncertain prepared session start is never submitted twice', async t => {
  const request = { operation: 'session-start', session: 'one', revision: 3, size };
  const { connection, sockets, errors, greet } = fixture(t, request);
  const opened = assert.rejects(connection.connect(), /Connection lost/);
  greet(sockets[0]);
  sockets[0].close();
  await opened;
  t.mock.timers.tick(30000);
  assert.equal(sockets.length, 1);
  assert.equal(errors[0].retrying, false);
  assert.deepEqual(sockets[0].sent[0].request, request);
});

test('a lost view of an earlier terminal reconnects to the same terminal', async t => {
  const earlier = { ...resume, run: 'run-1' };
  const { connection, sockets, frames, greet } = fixture(t, earlier);
  const opened = connection.connect();
  greet(sockets[0]);
  sockets[0].receive({ type: 'session', session: 'one', status: 'exited' });
  await opened;
  sockets[0].close();
  t.mock.timers.tick(500);
  assert.equal(sockets.length, 2);
  greet(sockets[1]);
  assert.deepEqual(sockets[1].sent, [{ type: 'request', instance: server.instance, request: { ...earlier } }]);
  assert.equal(frames.length, 0);
});

test('a lost side terminal rejoins its shell and never starts another shell', async t => {
  const open = { operation: 'side-terminal-open', session: 'one', size };
  const { connection, sockets, attach, greet, parse } = fixture(t, open);
  const opened = connection.connect();
  attach(sockets[0], { shell: 'first' });
  await opened;
  parse();
  sockets[0].close();
  t.mock.timers.tick(500);
  assert.equal(sockets.length, 2);
  greet(sockets[1]);
  const rejoin = { type: 'request', instance: server.instance, request: { operation: 'side-terminal-resume', session: 'one', size, shell: 'first' } };
  assert.deepEqual(sockets[1].sent, [rejoin]);
  // A later retry still names the first shell. It cannot join a shell of another view.
  sockets[1].close();
  t.mock.timers.tick(1000);
  assert.equal(sockets.length, 3);
  greet(sockets[2]);
  assert.deepEqual(sockets[2].sent, [rejoin]);
});

test('a lost side terminal open before its session message is not retried', async t => {
  const open = { operation: 'side-terminal-open', session: 'one', size };
  const { connection, sockets, errors, greet } = fixture(t, open);
  const opened = assert.rejects(connection.connect(), /Connection lost/);
  greet(sockets[0]);
  sockets[0].close();
  await opened;
  t.mock.timers.tick(30000);
  assert.equal(sockets.length, 1);
  assert.equal(errors[0].retrying, false);
});
