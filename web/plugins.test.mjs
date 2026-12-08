import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applyPluginsRevision, currentPluginsRevision, getPlugin, loadPlugins, onPluginsChanged, PreviewRequester, setPlugins } from './dist/plugins.js';
import { VERSION } from './dist/protocol.js';

const server = { protocol: VERSION, instance: 'plugins-test', dataDir: '/fixture', port: 1 };
const tick = () => new Promise(resolve => setTimeout(resolve, 0));
// microtasks runs the waiting promise callbacks, also while a test mocks the timers.
const microtasks = async () => { for (let turn = 0; turn < 5; turn++) await Promise.resolve(); };
const plugin = (id, name) => ({ id, name, origin: 'external', program: id, hasSession: true });

// The listeners of this file count the notifications of each test.
let notified = 0;
onPluginsChanged(() => { notified++; });

// fakeServer answers plugin-list when the test calls reply or fail. calls keeps each request.
function fakeServer() {
  const calls = [];
  const send = (_server, request) => new Promise((resolve, reject) => calls.push({ request, resolve, reject }));
  return { calls, send };
}

test('a preview waits for its delay, and a newer request replaces a waiting one', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const { calls, send } = fakeServer();
  const previews = new PreviewRequester(send);
  const results = [];
  previews.request(server, { toolType: 'codex', base: 'codex a' }, preview => results.push(preview.command), 150);
  previews.request(server, { toolType: 'codex', base: 'codex ab' }, preview => results.push(preview.command), 150);
  t.mock.timers.tick(149);
  assert.equal(calls.length, 0);
  t.mock.timers.tick(1);
  assert.deepEqual(calls.map(call => call.request.base), ['codex ab']);
  calls[0].resolve({ command: 'codex ab' });
  await microtasks();
  assert.deepEqual(results, ['codex ab']);
});

test('a late reply of a preview does not replace the reply of a newer request', async () => {
  const { calls, send } = fakeServer();
  const previews = new PreviewRequester(send);
  const results = [];
  previews.request(server, { toolType: 'codex', model: 'old' }, preview => results.push(preview.command));
  previews.request(server, { toolType: 'codex', model: 'new' }, preview => results.push(preview.command));
  calls[1].resolve({ command: 'codex --model new' });
  calls[0].resolve({ command: 'codex --model old' });
  await tick();
  assert.deepEqual(results, ['codex --model new']);
  // A cancel drops the reply of a request that waits, and a failed request changes nothing.
  previews.request(server, { toolType: 'codex', model: 'gone' }, preview => results.push(preview.command));
  previews.cancel();
  calls[2].resolve({ command: 'codex --model gone' });
  previews.request(server, { toolType: 'codex', model: 'failed' }, preview => results.push(preview.command));
  calls[3].reject(new Error('disconnected'));
  await tick();
  assert.deepEqual(results, ['codex --model new']);
});

test('loadPlugins reads the list once for a revision, and shares a read that runs', async () => {
  setPlugins([], -1);
  const { calls, send } = fakeServer();
  const first = loadPlugins(server, send), second = loadPlugins(server, send);
  assert.equal(calls.length, 1);
  calls[0].resolve({ revision: 3, plugins: [plugin('acme/a', 'A')] });
  assert.deepEqual((await first).map(p => p.id), ['acme/a']);
  assert.deepEqual((await second).map(p => p.id), ['acme/a']);
  assert.equal(currentPluginsRevision(), 3);
  await loadPlugins(server, send);
  assert.equal(calls.length, 1);
});

test('a newer revision reads the descriptors, then tells the listeners once', async () => {
  setPlugins([plugin('acme/a', 'A')], 3);
  const { calls, send } = fakeServer();
  const before = notified;
  // A revision that the page knows changes nothing.
  assert.equal(await applyPluginsRevision(server, 3, send), false);
  assert.equal(calls.length, 0);
  const applied = applyPluginsRevision(server, 4, send);
  await tick();
  assert.equal(calls.length, 1);
  assert.equal(notified, before);
  calls[0].resolve({ revision: 4, plugins: [plugin('acme/a', 'A2')] });
  assert.equal(await applied, true);
  assert.equal(notified, before + 1);
  assert.equal(getPlugin('acme/a').name, 'A2');
});

test('an older plugin-list reply and a failed read keep the descriptors', async () => {
  setPlugins([plugin('acme/a', 'A')], 5);
  const { calls, send } = fakeServer();
  const before = notified;
  // The reply of an older revision does not replace the descriptors of the newer one.
  const older = applyPluginsRevision(server, 6, send);
  await tick();
  calls[0].resolve({ revision: 4, plugins: [plugin('acme/a', 'Old')] });
  assert.equal(await older, true);
  assert.equal(getPlugin('acme/a').name, 'A');
  // A failed read keeps the descriptors, and the listeners still learn of the revision.
  const failed = applyPluginsRevision(server, 7, send);
  await tick();
  calls[1].reject(new Error('disconnected'));
  assert.equal(await failed, true);
  assert.equal(getPlugin('acme/a').name, 'A');
  assert.equal(notified, before + 2);
  // The next read asks again, because the descriptors of revision 7 are not loaded.
  const again = loadPlugins(server, send);
  assert.equal(calls.length, 3);
  calls[2].resolve({ revision: 7, plugins: [plugin('acme/a', 'A7')] });
  await again;
  assert.equal(getPlugin('acme/a').name, 'A7');
});
