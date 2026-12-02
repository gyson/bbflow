import { test } from 'node:test';
import assert from 'node:assert/strict';
import { HistorySearch } from './dist/history-search.js';

class Node {
  children = [];
  attributes = new Map();
  hidden = false;
  disabled = false;
  value = '';
  checked = false;
  open = false;
  scrollTop = 0;
  scrollHeight = 100;
  listeners = {};
  classList = { toggle() {} };
  constructor(tag = 'div') { this.tag = tag; }
  set textContent(text) { this.text = text; this.children = []; }
  get textContent() { return (this.text || '') + this.children.map(child => child.textContent).join(''); }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.text = ''; this.children = children; }
  setAttribute(key, value) { this.attributes.set(key, value); }
  querySelectorAll(tag) { return this.children.flatMap(child => [...(child.tag === tag ? [child] : []), ...child.querySelectorAll(tag)]); }
  querySelector(selector) { return this.options?.[selector] || null; }
  addEventListener(name, listener) { this.listeners[name] = listener; }
  showModal() { this.open = true; }
  close() { this.open = false; this.onclose?.(); }
  focus() {}
  select() {}
}

const ids = ['history-dialog', 'history-form', 'history-query', 'history-scope', 'history-case', 'history-results',
  'history-status', 'history-more', 'history-context', 'history-context-title', 'history-context-meta',
  'history-context-text', 'history-source', 'history-before', 'history-after', 'history-previous', 'history-next',
  'history-copy', 'history-show', 'history-context-status', 'history-close', 'history-context-empty'];
const server = { protocol: 'test', instance: 'test', port: 1234, dataDir: '/fixture' };
const context = { before: '<script>before</script> ', match: 'needle', after: ' after', moreBefore: true, moreAfter: true };
const hit = (row = 1) => ({ anchor: { session: 'own', run: 'run', row, offset: 0, length: 6, text: 'needle' },
  title: 'Example', workspace: '/fixture', terminal: row, tool: 'Shell', created: '2026-10-28T12:00:00Z', context });
const tick = async () => { await Promise.resolve(); await Promise.resolve(); };

function setup() {
  const nodes = Object.fromEntries(ids.map(id => [id, new Node()]));
  nodes['history-scope'].options = { 'option[value="session"]': new Node(), 'option[value="project"]': new Node() };
  for (const name of ['HTMLElement', 'HTMLDialogElement', 'HTMLFormElement', 'HTMLInputElement', 'HTMLSelectElement', 'HTMLOListElement', 'HTMLPreElement', 'HTMLButtonElement']) globalThis[name] = Node;
  globalThis.document = { getElementById: id => nodes[id], createElement: tag => new Node(tag), createTextNode: text => { const node = new Node('#text'); node.textContent = text; return node; } };
  const pending = [];
  const send = (server, request, signal) => new Promise((resolve, reject) => pending.push({ request, signal, resolve, reject }));
  const jumps = [];
  const search = new HistorySearch(() => server, send, target => jumps.push(target));
  search.open({ session: 'own', project: 'project', title: 'Example', projectName: 'bbflow' });
  const submit = query => { nodes['history-query'].value = query; nodes['history-form'].onsubmit({ preventDefault() {} }); };
  return { nodes, pending, search, submit, jumps };
}

test('search renders plain text and appends cursor pages in oldest-first order', async () => {
  const { nodes, pending, submit } = setup();
  submit('needle');
  assert.deepEqual(pending[0].request.search, { query: 'needle', scope: 'session', session: 'own', matchCase: false });
  const cursor = { run: 3, row: 2 };
  pending[0].resolve({ matches: [hit(1), hit(2)], more: true, cursor });
  await tick();
  assert.equal(pending[1].request.operation, 'history-context');
  // The context pane asks for rows on each side of the match.
  assert.deepEqual(pending[1].request.context, { anchor: hit(1).anchor, before: 12, after: 12 });
  pending[1].resolve(context);
  await tick();
  assert.match(nodes['history-status'].textContent, /Oldest first/);
  assert.equal(nodes['history-context-text'].textContent, '<script>before</script> needle after');
  assert.equal(nodes['history-context-text'].querySelectorAll('script').length, 0);
  assert.equal(nodes['history-context-text'].querySelectorAll('mark').length, 1);
  nodes['history-more'].onclick();
  assert.deepEqual(pending[2].request.search, { query: 'needle', scope: 'session', session: 'own', matchCase: false, cursor });
  pending[2].resolve({ matches: [hit(3)], more: false });
  await tick();
  const rows = nodes['history-results'].querySelectorAll('button');
  assert.equal(rows.length, 3);
  assert.match(rows[0].textContent, /Terminal 1/);
  assert.match(rows[2].textContent, /Terminal 3/);
  assert.equal(nodes['history-more'].hidden, true);
});

test('the menu of a project opens the search of that project without a selected session', () => {
  const { nodes, pending, search, submit } = setup();
  search.open({ project: 'other', projectName: 'Docs' }, 'project');
  assert.equal(nodes['history-scope'].value, 'project');
  assert.equal(nodes['history-scope'].options['option[value="session"]'].disabled, true);
  assert.equal(nodes['history-scope'].options['option[value="project"]'].disabled, false);
  assert.equal(nodes['history-scope'].options['option[value="project"]'].textContent, 'Docs');
  submit('needle');
  assert.deepEqual(pending[0].request.search, { query: 'needle', scope: 'project', project: 'other', matchCase: false });
  search.open({ project: 'other', projectName: 'Docs' });
  assert.equal(nodes['history-scope'].value, 'all');
});

test('query changes and close cancel obsolete searches and context reads', async () => {
  const { nodes, pending, submit } = setup();
  submit('old');
  submit('new');
  assert.equal(pending[0].signal.aborted, true);
  pending[1].resolve({ matches: [hit(2)], more: false });
  await tick();
  pending[0].resolve({ matches: [hit(1)], more: false });
  await tick();
  assert.match(nodes['history-results'].textContent, /Terminal 2/);
  assert.doesNotMatch(nodes['history-results'].textContent, /Terminal 1/);
  submit('pending');
  assert.equal(pending[2].signal.aborted, true);
  nodes['history-dialog'].close();
  assert.equal(pending[3].signal.aborted, true);
  pending[3].resolve({ matches: [hit(3)], more: false });
  await tick();
  assert.equal(nodes['history-results'].children.length, 0);
});

test('a context failure preserves results and selection cancels an older context read', async () => {
  const { nodes, pending, submit } = setup();
  submit('needle');
  pending[0].resolve({ matches: [hit(1), hit(2)], more: false });
  await tick();
  pending[1].reject(new Error('Context timed out.'));
  await tick();
  assert.equal(nodes['history-results'].children.length, 2);
  assert.match(nodes['history-context-text'].textContent, /needle/);
  assert.match(nodes['history-context-status'].textContent, /Context timed out/);
  nodes['history-before'].onclick();
  assert.equal(pending[2].request.context.before, 36);
  assert.equal(pending[2].request.context.after, 12);
  nodes['history-next'].onclick();
  assert.equal(pending[2].signal.aborted, true);
  pending[2].resolve({ ...context, before: 'stale context' });
  await tick();
  assert.doesNotMatch(nodes['history-context-text'].textContent, /stale/);
  assert.match(nodes['history-source'].textContent, /row 2 /);
  nodes['history-scope'].value = 'project'; nodes['history-scope'].onchange();
  assert.equal(pending[3].signal.aborted, true);
  assert.equal(pending[4].request.search.project, 'project');
  assert.equal(pending[4].request.search.session, undefined);
  nodes['history-scope'].value = 'all'; nodes['history-scope'].onchange();
  assert.equal(pending[5].request.search.scope, 'all');
  assert.equal(pending[5].request.search.project, undefined);
});

test('an incomplete scan can continue with no matches and retains its cursor after a temporary error', async () => {
  const { nodes, pending, submit } = setup();
  submit('needle');
  const cursor = { run: 7, row: 100001 };
  pending[0].resolve({ matches: [], more: true, incomplete: true, cursor });
  await tick();
  assert.match(nodes['history-status'].textContent, /Search incomplete/);
  assert.equal(nodes['history-more'].textContent, 'Continue search');
  assert.equal(nodes['history-more'].hidden, false);
  nodes['history-more'].onclick();
  assert.deepEqual(pending[1].request.search.cursor, cursor);
  pending[1].reject(new Error('Connection failed.'));
  await tick();
  nodes['history-more'].onclick();
  assert.deepEqual(pending[2].request.search.cursor, cursor);
  pending[2].resolve({ matches: [], more: false, incomplete: false });
  await tick();
  assert.equal(nodes['history-more'].hidden, true);
  assert.match(nodes['history-status'].textContent, /No matching output/);
});

test('a stopped incomplete page offers retry and uses the singular result label', async () => {
  const { nodes, pending, submit } = setup();
  submit('needle');
  pending[0].resolve({ matches: [hit(1)], more: false, incomplete: true });
  await tick();
  assert.match(nodes['history-status'].textContent, /1 result loaded/);
  assert.doesNotMatch(nodes['history-status'].textContent, /1 results/);
  assert.match(nodes['history-status'].textContent, /No progress/);
  assert.equal(nodes['history-more'].hidden, false);
  assert.equal(nodes['history-more'].textContent, 'Retry search');
});

test('copy takes the rows that the context pane shows', async () => {
  const { nodes, pending, submit } = setup();
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
  let copied;
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { clipboard: { async writeText(text) { copied = text; } } } });
  try {
    submit('needle');
    const text = { ...context, before: 'one\n\nthe ', after: ' row\n\nend' };
    pending[0].resolve({ matches: [{ ...hit(1), context: text }], more: false });
    await tick();
    pending[1].resolve(text);
    await tick();
    assert.equal(nodes['history-context-text'].textContent, 'one\n\nthe needle row\n\nend');
    await nodes['history-copy'].onclick();
    assert.equal(copied, 'one\n\nthe needle row\n\nend');
  } finally {
    if (originalNavigator) Object.defineProperty(globalThis, 'navigator', originalNavigator);
    else delete globalThis.navigator;
  }
});

test('the context limit is a number of rows', async () => {
  const { nodes, pending, submit } = setup();
  submit('needle');
  pending[0].resolve({ matches: [hit(1)], more: false });
  await tick();
  pending[1].resolve(context);
  await tick();
  // Each request adds 24 rows, to at most 240 rows.
  for (const [index, after] of [36, 60, 84, 108, 132, 156, 180, 204, 228, 240].entries()) {
    assert.equal(nodes['history-after'].disabled, false);
    nodes['history-after'].onclick();
    assert.equal(pending[index + 2].request.context.after, after);
    assert.equal(pending[index + 2].request.context.before, 12);
    pending[index + 2].resolve(context);
    await tick();
  }
  assert.equal(nodes['history-after'].disabled, true);
  assert.equal(nodes['history-after'].textContent, 'Context limit reached');
  assert.equal(nodes['history-before'].disabled, false);
});

test('Show in terminal closes the dialog and gives the line of the match with its nearest lines', async () => {
  const { nodes, pending, submit, jumps } = setup();
  assert.equal(nodes['history-show'].hidden, false);
  assert.equal(nodes['history-show'].disabled, true);
  submit('needle');
  pending[0].resolve({ matches: [{ ...hit(4), terminal: 2 }], more: false });
  await tick();
  assert.equal(nodes['history-show'].disabled, false);
  pending[1].resolve({ before: 'a\nb\nc\nthe ', match: 'needle', after: ' row\nd\ne\nf', moreBefore: true, moreAfter: true });
  await tick();
  nodes['history-show'].onclick();
  assert.equal(nodes['history-dialog'].open, false);
  assert.deepEqual(jumps, [{ session: 'own', run: 'run', terminal: 2, title: 'Example', workspace: '/fixture',
    before: ['b', 'c'], lead: 'the ', match: 'needle', tail: ' row', after: ['d', 'e'], cutStart: false, cutEnd: false }]);
});

test('Show in terminal tells when the context ends inside the line of the match', async () => {
  const { nodes, pending, submit, jumps } = setup();
  submit('needle');
  pending[0].resolve({ matches: [hit(1)], more: false });
  await tick();
  // The context has no line break on either side, and more rows on both sides.
  pending[1].resolve({ before: 'part of a long line ', match: 'needle', after: ' and more of it', moreBefore: true, moreAfter: true });
  await tick();
  nodes['history-show'].onclick();
  assert.deepEqual([jumps[0].cutStart, jumps[0].cutEnd], [true, true]);
  // The line ends in the context, and the terminal has no more rows after it.
  nodes['history-dialog'].showModal();
  submit('other');
  pending[2].resolve({ matches: [hit(1)], more: false });
  await tick();
  pending[3].resolve({ before: 'a\nthe ', match: 'needle', after: ' row', moreBefore: true, moreAfter: false });
  await tick();
  nodes['history-show'].onclick();
  assert.deepEqual([jumps[1].cutStart, jumps[1].cutEnd], [false, false]);
});

test('a match without other rows gives no lines around it, and a dialog without a jump has no button', async () => {
  const { nodes, pending, submit, jumps } = setup();
  submit('needle');
  pending[0].resolve({ matches: [{ ...hit(1), context: { before: '', match: 'needle', after: '', moreBefore: false, moreAfter: false } }], more: false });
  await tick();
  nodes['history-show'].onclick();
  assert.deepEqual([jumps[0].before, jumps[0].lead, jumps[0].tail, jumps[0].after, jumps[0].cutStart, jumps[0].cutEnd], [[], '', '', [], false, false]);
  new HistorySearch(() => server, () => new Promise(() => {}));
  assert.equal(nodes['history-show'].hidden, true);
});

test('the status tells that earlier terminals are not ready for search', async () => {
  const { nodes, pending, submit } = setup();
  submit('needle');
  pending[0].resolve({ matches: [], more: false, preparing: true });
  await tick();
  assert.match(nodes['history-status'].textContent, /No matching output.*Some earlier terminals are not ready for search yet/);
  submit('other');
  pending[1].resolve({ matches: [hit(1)], more: false, preparing: false });
  await tick();
  assert.doesNotMatch(nodes['history-status'].textContent, /not ready/);
});

test('retry after a stopped page retains the attempted cursor', async () => {
  const { nodes, pending, submit } = setup();
  const cursor = { run: 19, row: 3 };
  submit('needle');
  pending[0].resolve({ matches: [hit(1)], more: true, cursor });
  await tick();
  nodes['history-more'].onclick();
  assert.deepEqual(pending[2].request.search.cursor, cursor);
  pending[2].resolve({ matches: [], more: false, incomplete: true });
  await tick();
  assert.equal(nodes['history-results'].children.length, 1);
  assert.equal(nodes['history-more'].textContent, 'Retry search');
  nodes['history-more'].onclick();
  assert.deepEqual(pending[3].request.search.cursor, cursor);
  pending[3].resolve({ matches: [hit(2)], more: false });
  await tick();
  assert.equal(nodes['history-results'].children.length, 2);
  assert.equal(nodes['history-more'].hidden, true);
});
