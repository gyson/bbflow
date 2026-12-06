import { test } from 'node:test';
import assert from 'node:assert/strict';
import { RowJump, locateRow, sameText } from './dist/row-jump.js';

const line = (lead, match, tail, before = [], after = []) => ({ before, lead, match, tail, after });
const turns = async () => { for (let turn = 0; turn < 5; turn++) await Promise.resolve(); };

test('locateRow finds the row of the match by its text', () => {
  const rows = ['$ make test', 'ok  package a', 'FAIL package b', '', '$ git status', 'nothing to commit'];
  assert.equal(locateRow(rows, line('FAIL ', 'package', ' b')), 2);
  assert.equal(locateRow(rows, line('', 'nothing', ' to commit')), 5);
  assert.equal(locateRow(rows, line('', 'missing', '')), -1);
  assert.equal(locateRow([], line('', 'text', '')), -1);
  // A line with only spaces has no place.
  assert.equal(locateRow(rows, line(' ', ' ', '')), -1);
});

test('locateRow ignores the width and the indent of the view', () => {
  // The row log has one line. The view wraps it into three rows and indents it.
  const rows = ['intro', '  a long answer that', '  the terminal wraps', '  at its width', 'outro'];
  const target = line('a long answer that the terminal ', 'wraps', ' at its width');
  // The row is the row of the match, not the first row of the line.
  assert.equal(locateRow(rows, target), 2);
  assert.equal(locateRow(rows, line('', 'a long', ' answer that the terminal wraps at its width')), 1);
  assert.equal(locateRow(rows, line('a long answer that the terminal wraps at its ', 'width', '')), 3);
});

test('locateRow needs all of a line of the terminal', () => {
  // The line `cat` is not in a row with `catalog`, `concat`, or `a cat sat`.
  assert.equal(locateRow(['catalog'], line('', 'cat', '')), -1);
  assert.equal(locateRow(['concat'], line('', 'cat', '')), -1);
  assert.equal(locateRow(['a cat sat'], line('', 'cat', '')), -1);
  assert.equal(locateRow(['catalog', '  cat  ', 'concat'], line('', 'cat', '')), 1);
  // The rule holds with the lines around the line too.
  assert.equal(locateRow(['foo', 'catalog'], line('', 'cat', '', ['foo'], [])), -1);
  assert.equal(locateRow(['foo', 'cat', 'alog'], line('', 'cat', '', ['foo'], ['alog'])), 1);
  // An earlier place that is all of a line wins over a later place that is not.
  assert.equal(locateRow(['cat', 'catalog'], line('', 'cat', '')), 0);
  // A line of several rows starts at a row start and ends at a row end.
  assert.equal(locateRow(['x', 'a long line that', 'wraps here', 'y'], line('a long line ', 'that', ' wraps here')), 1);
  assert.equal(locateRow(['x', 'a long line that', 'wraps here and more', 'y'], line('a long line ', 'that', ' wraps here')), -1);
  // The context of a result can end inside a long line. That side has no rule.
  const cut = { ...line('line ', 'that', ' wraps'), cutStart: true, cutEnd: true };
  assert.equal(locateRow(['x', 'a long line that', 'wraps here', 'y'], cut), 1);
  assert.equal(locateRow(['x', 'a long line that', 'wraps here', 'y'], { ...cut, cutEnd: false }), -1);
  assert.equal(locateRow(['x', 'a long line that', 'wraps', 'y'], { ...cut, cutEnd: false }), 1);
  assert.equal(locateRow(['x', 'line that', 'wraps here', 'y'], { ...cut, cutStart: false }), 1);
});

test('locateRow uses the lines around a line that the terminal shows more than once', () => {
  const rows = ['func a() {', '  return nil', '}', 'func b() {', '  return nil', '}', 'func c() {', '  return nil', '}'];
  // Without other lines, the last place.
  assert.equal(locateRow(rows, line('  ', 'return', ' nil')), 7);
  assert.equal(locateRow(rows, line('  ', 'return', ' nil', ['func b() {'], ['}'])), 4);
  assert.equal(locateRow(rows, line('  ', 'return', ' nil', ['}', 'func b() {'], ['}', 'func c() {'])), 4);
  // The lines of one side are enough when the other side changed.
  assert.equal(locateRow(rows, line('  ', 'return', ' nil', ['func a() {'], ['changed'])), 1);
  assert.equal(locateRow(rows, line('  ', 'return', ' nil', ['changed'], ['}', 'func b() {'])), 1);
  // The line alone is the last form.
  assert.equal(locateRow(rows, line('  ', 'return', ' nil', ['changed'], ['changed'])), 7);
  // An application that draws its output again leaves earlier copies above.
  const again = ['message', 'reply', 'message', 'reply', 'prompt'];
  assert.equal(locateRow(again, line('', 'message', '', [], ['reply'])), 2);
});

test('locateRow skips one place for each later copy of the target', () => {
  // The same reply to three messages.
  const reply = ['- Search "period"', '  1 matches', '- Read part5.go', '  62 lines', '- Search "period"'];
  const rows = ['> first', ...reply, '> second', ...reply, '> third', ...reply];
  const target = line('- Read ', 'part5', '.go', ['- Search "period"', '  1 matches'], ['  62 lines', '- Search "period"']);
  assert.equal(locateRow(rows, target), 15);
  assert.equal(locateRow(rows, { ...target, later: 0 }), 15);
  assert.equal(locateRow(rows, { ...target, later: 1 }), 9);
  assert.equal(locateRow(rows, { ...target, later: 2 }), 3);
  // The scrollback dropped the first copy. No other place is taken for it.
  assert.equal(locateRow(rows.slice(6), { ...target, later: 2 }), -1);
  // A form with too few places goes to the next form. Here the line above the first copy
  // changed after the search.
  const changed = ['z', 'needle', 'y', 'x', 'needle', 'y', 'x', 'needle', 'y'];
  const copy = line('', 'needle', '', ['x'], ['y']);
  assert.equal(locateRow(changed, { ...copy, later: 2 }), 1);
  assert.equal(locateRow(changed, { ...copy, later: 1 }), 4);
  // A place that is not all of a line is not a copy.
  assert.equal(locateRow(['cat', 'catalog', 'cat', 'concat'], { ...line('', 'cat', ''), later: 1 }), 0);
});

test('sameText compares the text that locateRow looks for', () => {
  const target = line('- Read ', 'part5', '.go', ['- Search', '1 matches'], ['62 lines']);
  assert.equal(sameText(target, { ...target }), true);
  // Spaces and line breaks do not count.
  assert.equal(sameText(target, line('-  Read ', 'part5', '.go', ['- Search', '  1 matches'], ['62 lines  '])), true);
  assert.equal(sameText(target, line('- Read ', 'part5', '.go', ['- Search 1', 'matches'], ['62 lines'])), true);
  // Another line, other lines around it, or another place of the match.
  assert.equal(sameText(target, line('- Read ', 'Part5', '.go', ['- Search', '1 matches'], ['62 lines'])), false);
  assert.equal(sameText(target, line('- Read ', 'part5', '.go', ['- Search', '2 matches'], ['62 lines'])), false);
  assert.equal(sameText(target, line('- Read ', 'part5', '.go', ['- Search', '1 matches'], ['63 lines'])), false);
  assert.equal(sameText(target, line('- Read ', 'part5', '.go', ['1 matches'], ['62 lines'])), false);
  assert.equal(sameText(line('a ', 'b', ' b'), line('a b ', 'b', '')), false);
  // A side that the context cut.
  assert.equal(sameText(target, { ...target, cutStart: false, cutEnd: false }), true);
  assert.equal(sameText(target, { ...target, cutEnd: true }), false);
});

// A fake host. An open shows the run at once and draws its frame when the test says so.
function fixture() {
  const state = { session: 'one', shown: 'run-2', drawn: true, opens: 0, busy: false, hold: null, rows: ['first', 'needle here', 'last'],
    opened: [], scrolled: [], toasts: [], reveals: 0, top: 0, end: 9, now: 0 };
  const jump = new RowJump({
    session: () => state.session,
    shownRun: () => state.shown,
    drawn: () => state.drawn,
    opens: () => state.opens,
    reveal() { state.reveals++; },
    async open(target) {
      if (state.busy) return null;
      const open = ++state.opens;
      state.busy = true;
      state.drawn = false;
      if (state.hold) await state.hold;
      state.busy = false;
      state.opened.push(`${target.session}/${target.run}`);
      state.session = target.session;
      state.shown = target.run;
      return open;
    },
    rows: () => state.rows,
    scroll(row) { state.scrolled.push(row); state.top = row; },
    top: () => state.top,
    atEnd: () => state.top >= state.end,
    now: () => state.now,
    failed(target, detail) { state.toasts.push(`${target.terminal}: ${detail}`); },
  });
  const target = (session, run, match = 'needle') => ({ session, run, terminal: 2, title: 'Example', workspace: '/fixture', ...line('', match, ' here') });
  return { state, jump, target };
}

test('a result of the shown terminal scrolls at once', async () => {
  const { state, jump, target } = fixture();
  await jump.show(target('one', 'run-2'));
  assert.deepEqual(state.opened, []);
  assert.deepEqual(state.scrolled, [1]);
  assert.equal(state.reveals, 1);
  await jump.show(target('one', 'run-2', 'missing'));
  assert.deepEqual(state.scrolled, [1]);
  assert.match(state.toasts[0], /^2: The terminal does not show this row/);
});

test('a result of another terminal or session opens it and scrolls after its first frame', async () => {
  const { state, jump, target } = fixture();
  await jump.show(target('one', 'run-1'));
  assert.deepEqual(state.opened, ['one/run-1']);
  // The rows of the earlier view are still there. The jump waits for the new frame.
  assert.deepEqual(state.scrolled, []);
  state.rows = ['needle here'];
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, [0]);
  // A later frame does not scroll again.
  jump.rendered();
  assert.deepEqual(state.scrolled, [0]);
  state.rows = ['a', 'b', 'c', 'needle here'];
  await jump.show(target('other', 'run-9'));
  assert.deepEqual(state.opened, ['one/run-1', 'other/run-9']);
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, [0, 3]);
});

test('an open that did not occur, a move, and another open stop the jump', async () => {
  const { state, jump, target } = fixture();
  // The page refuses an open while another action runs.
  state.busy = true;
  await jump.show(target('one', 'run-1'));
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, []);
  state.busy = false;
  // The user moves the terminal before the first frame.
  await jump.show(target('one', 'run-1'));
  jump.cancel();
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, []);
  // Another open of the session view comes before the first frame.
  await jump.show(target('one', 'run-3'));
  state.opens++;
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, []);
  assert.deepEqual(state.toasts, []);
});

test('a newer click waits for the open of an older click, then shows its own row', async () => {
  const { state, jump, target } = fixture();
  let release;
  state.hold = new Promise(done => { release = done; });
  const older = jump.show(target('two', 'run-4'));
  await turns();
  // The page refuses a second open while the first runs. Thus the newer click waits.
  const newer = jump.show({ ...target('three', 'run-5'), match: 'last', tail: '' });
  await turns();
  assert.deepEqual(state.opened, []);
  release();
  await older; await newer;
  assert.deepEqual(state.opened, ['two/run-4', 'three/run-5']);
  assert.deepEqual([state.session, state.shown], ['three', 'run-5']);
  // The older click does not scroll. The newer click scrolls to its own row.
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, [2]);
  // A newer click on a row of the shown terminal also waits, and then scrolls without
  // an open.
  state.hold = new Promise(done => { release = done; });
  const third = jump.show(target('four', 'run-6'));
  await turns();
  const fourth = jump.show({ ...target('four', 'run-6'), match: 'first', tail: '' });
  state.drawn = true;
  release();
  await third; await fourth;
  assert.deepEqual(state.opened, ['two/run-4', 'three/run-5', 'four/run-6']);
  assert.deepEqual(state.scrolled, [2, 0]);
  assert.deepEqual(state.toasts, []);
});

test('a full frame soon after the jump scrolls to the row again', async () => {
  const { state, jump, target } = fixture();
  await jump.show(target('one', 'run-1'));
  state.drawn = true;
  jump.rendered();
  assert.deepEqual(state.scrolled, [1]);
  // A frame that keeps the place of the view scrolls nothing.
  jump.rendered();
  assert.deepEqual(state.scrolled, [1]);
  // The view fits its size, and the full frame of that size shows the latest output.
  state.now = 500;
  state.rows = ['first', 'wrapped', 'needle here', 'last'];
  state.top = state.end;
  jump.rendered();
  assert.deepEqual(state.scrolled, [1, 2]);
  // The user scrolls to another row that is not the latest output. The view stays.
  state.top = 0;
  jump.rendered();
  assert.deepEqual(state.scrolled, [1, 2]);
  // After the hold, a full frame keeps the latest output.
  state.now = 2500;
  state.top = state.end;
  jump.rendered();
  state.now = 600;
  jump.rendered();
  assert.deepEqual(state.scrolled, [1, 2]);
  // A full frame without the row shows no error toast, because the first jump showed it.
  await jump.show(target('one', 'run-1'));
  assert.deepEqual(state.scrolled, [1, 2, 2]);
  state.rows = ['other'];
  state.top = state.end;
  jump.rendered();
  assert.deepEqual(state.toasts, []);
  // A move in the terminal ends the hold.
  await jump.show(target('one', 'run-1', 'other'));
  jump.cancel();
  state.top = state.end;
  jump.rendered();
  assert.equal(state.scrolled.length, 3);
});
