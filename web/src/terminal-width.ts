import type { Terminal } from '@xterm/xterm';

// xterm.js 6.0.0 measures characters in whole pixels. Its DOM renderer thus draws each
// character too wide, and a wide row clips its last character. Remove this module with
// the upgrade to xterm.js 6.1.0. See "Upgrade to xterm.js 6.1.0" in docs/PLAN.md.

// The private parts of the DOM renderer of xterm.js 6.0.0 that the correction uses.
interface WidthCache {
  _measureElements: HTMLElement[];
  _measure(text: string, variant: number): number;
  clear(): void;
}
interface DomRenderer { _widthCache?: WidthCache; _setDefaultSpacing?(): void }

const copies = 32;

// exactWidths makes the DOM renderer of a terminal measure characters in fractional
// pixels. Call it after Terminal.open. It returns false and changes nothing when the
// renderer does not have the private parts of xterm.js 6.0.0.
export function exactWidths(view: Terminal): boolean {
  const core = (view as unknown as { _core?: { _renderService?: { _renderer?: { value?: DomRenderer } } } })._core;
  const renderer = core?._renderService?._renderer?.value;
  const cache = renderer?._widthCache;
  if (!renderer || typeof renderer._setDefaultSpacing !== 'function') return false;
  if (!cache || typeof cache._measure !== 'function' || typeof cache.clear !== 'function' || !Array.isArray(cache._measureElements)) return false;
  const elements = cache._measureElements;
  cache._measure = (text, variant) => {
    const element = elements[variant];
    if (!element) return 0;
    element.textContent = text.repeat(copies);
    return element.getBoundingClientRect().width / copies;
  };
  cache.clear();
  renderer._setDefaultSpacing();
  view.refresh(0, view.rows - 1);
  return true;
}
