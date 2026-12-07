import { test } from 'node:test';
import assert from 'node:assert/strict';
import { exactWidths } from './dist/terminal-width.js';

// A measure element of the width cache. Each character of its text is width pixels
// wide. offsetWidth rounds the width to a whole pixel, as a browser does.
function element(width) {
  return {
    textContent: '',
    get offsetWidth() { return Math.round(this.textContent.length * width); },
    getBoundingClientRect() { return { width: this.textContent.length * width }; },
  };
}

// A terminal with the private parts of the DOM renderer of xterm.js 6.0.0.
function terminal(renderer) {
  const refreshed = [];
  return { refreshed, rows: 24, refresh(start, end) { refreshed.push([start, end]); }, _core: { _renderService: { _renderer: { value: renderer } } } };
}

function renderer600() {
  const events = [];
  const cache = {
    _measureElements: [element(7.82666015625), element(7.9)],
    _measure(text, variant) {
      const measured = this._measureElements[variant];
      measured.textContent = text.repeat(32);
      return measured.offsetWidth / 32;
    },
    clear() { events.push('clear'); },
  };
  return { events, cache, renderer: { _widthCache: cache, _setDefaultSpacing() { events.push('spacing'); } } };
}

test('the width cache of xterm.js 6.0.0 measures fractional pixels after the correction', () => {
  const { events, cache, renderer } = renderer600();
  assert.equal(cache._measure('W', 0), 7.8125);
  const view = terminal(renderer);
  assert.equal(exactWidths(view), true);
  assert.equal(cache._measure('W', 0), 7.82666015625);
  assert.equal(cache._measure('W', 1), 7.9);
  assert.equal(cache._measure('W', 4), 0);
  assert.deepEqual(events, ['clear', 'spacing']);
  assert.deepEqual(view.refreshed, [[0, 23]]);
});

test('a renderer without the private parts of xterm.js 6.0.0 keeps its measurement', () => {
  // xterm.js 6.1.0 measures with a canvas, and its width cache has no measure elements.
  const measure = () => 7.82666015625;
  const events = [];
  const shapes = [
    undefined,
    { _setDefaultSpacing() { events.push('spacing'); } },
    { _widthCache: { _canvasElements: [], _measure: measure, clear() { events.push('clear'); } }, _setDefaultSpacing() { events.push('spacing'); } },
    { _widthCache: { _measureElements: [], _measure: measure, clear() { events.push('clear'); } } },
  ];
  for (const shape of shapes) {
    const view = terminal(shape);
    assert.equal(exactWidths(view), false);
    assert.deepEqual(view.refreshed, []);
    if (shape?._widthCache) assert.equal(shape._widthCache._measure, measure);
  }
  assert.deepEqual(exactWidths({ rows: 24, refresh() {} }), false);
  assert.deepEqual(events, []);
});
