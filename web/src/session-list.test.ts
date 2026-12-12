import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mountPage, node } from './test/page.js';
import { RowMenus } from './row-menu.js';
import { SessionList } from './session-list.js';
import type { SessionInfo } from './protocol.js';

function fixture() {
  mountPage();
  const root = node('sessions');
  const project = { id: 'p', name: 'Example', workspace: '/project', created: '' };
  const parent: SessionInfo = { id: 'a', projectId: 'p', parentId: '', title: 'Parent', autoTitle: '', workspace: '/project',
    archived: false, pinned: true, viewers: 0, updated: '', status: 'ended' };
  const child = { ...parent, id: 'b', parentId: 'a', title: 'Child', pinned: false };
  const state = { projects: [project], sessions: [parent, child], archived: false, query: '', selected: 'b',
    collapsed: new Set<string>(), expanded: new Set<string>(), more: new Set<string>() };
  const statuses = new Map<string, string>();
  const menus = new RowMenus(() => list.update(state), node('row-menu-status'));
  const actions: string[] = [];
  const list = new SessionList(root, {
    menus, step: 5, status: session => statuses.get(session.id) ?? session.status,
    open: session => actions.push(session.id), pin: (_, keyboard) => actions.push(keyboard ? 'key' : 'pointer'),
    copyID() {}, copyPath() {}, addChild() {}, fork() {}, archive() {}, stop() {}, add() {}, toggle() {}, expand() {}, loadMore() {},
    projectActions: () => [],
  });
  const render = () => list.update(state);
  render();
  const button = (key: string) => root.querySelector<HTMLButtonElement>(`[data-focus="${key}"]`)!;
  return { root, button, render, statuses, state, actions };
}

test('the sidebar keeps the open menu and updates stop actions until the menu closes', () => {
  const { root, button, render, statuses, state, actions } = fixture();
  const trigger = button('menu:a');
  trigger.click();
  const menu = root.querySelector<HTMLElement>('.open .row-menu')!;
  const items = () => [...menu.querySelectorAll('button:not([hidden])')].map(button => button.textContent);
  assert.ok(!items().includes('Stop family'));
  statuses.set('b', 'running');
  state.query = 'no matches';
  render();
  assert.ok(button('menu:a') === trigger);
  assert.equal(menu.hidden, false);
  assert.equal(trigger.getAttribute('aria-expanded'), 'true');
  assert.ok(items().includes('Stop family'));
  assert.equal(document.activeElement?.textContent, 'Unpin');
  menu.querySelector('button')!.click();
  assert.deepEqual(actions, ['key']);
  assert.equal(root.textContent, 'No matching projects or sessions.');
});

test('a child match keeps the parent as context and opens the selected child', () => {
  const { root, button, render, state, actions } = fixture();
  state.query = 'child';
  render();
  assert.equal(root.querySelector('.context-tag')?.textContent, 'Parent of a match');
  assert.ok(!button('menu:a'));
  assert.equal(button('session:b').getAttribute('aria-current'), 'true');
  button('session:b').click();
  assert.deepEqual(actions, ['b']);
});
