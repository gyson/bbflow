import { EditorState, type Extension } from '@codemirror/state';
import { EditorView, highlightSpecialChars, lineNumbers } from '@codemirror/view';
import { syntaxHighlighting } from '@codemirror/language';
import { Change, diff, MergeView, unifiedMergeView } from '@codemirror/merge';
import { markdown, markdownLanguage } from '@codemirror/lang-markdown';
import { codeHighlighter, parser } from './code-highlight.js';
import { fenceLanguage, languageName, type DiffLayout } from './diff-model.js';
import type { LineChange } from './protocol.js';

// The diff and file views are read-only. CodeMirror renders file text as DOM text, never
// as HTML.
export interface CodeView { destroy(): void }

const collapse = { margin: 3, minSize: 4 };
// The library has no time limit for the diff of some texts. Thus the browser marks the
// changed text only in small blocks, and it stops after a time limit.
const markSize = 4000; // Characters on each side of a block.
const markTime = 500; // Milliseconds for the marks of one file.

// lineStarts gives the document position of the start of each line that Git counts, and
// then the document length. Git ends a line only at "\n". A CodeMirror document also ends
// a line at a lone "\r", and it has one "\n" in place of each "\r\n".
function lineStarts(text: string): number[] {
  const starts = [0];
  let pairs = 0;
  for (let i = text.indexOf('\n'); i >= 0; i = text.indexOf('\n', i + 1)) {
    if (text.charCodeAt(i - 1) === 13) pairs++;
    starts.push(i + 1 - pairs);
  }
  starts.push(text.length - pairs);
  return starts;
}

// changesFromLines converts the changed lines of Git into changes of the documents a and
// b, which CodeMirror made from oldText and newText. Without lines, the whole text is one
// change. Then the library adds the marks of changed text in each small block.
export function changesFromLines(oldText: string, newText: string, a: string, b: string, lines: readonly LineChange[] | null, now = Date.now): Change[] {
  const blocks: Change[] = [];
  if (!lines) {
    if (a !== b) blocks.push(new Change(0, a.length, 0, b.length));
  } else {
    const oldStarts = lineStarts(oldText), newStarts = lineStarts(newText);
    const at = (starts: number[], line: number) => starts[Math.min(line, starts.length - 1)] ?? 0;
    for (const line of lines) {
      const block = new Change(at(oldStarts, line.oldFrom), at(oldStarts, line.oldTo), at(newStarts, line.newFrom), at(newStarts, line.newTo));
      const last = blocks.at(-1);
      // The library joins changes that are less than 3 characters apart. It removes one
      // array item for each join, so a long list of such changes is slow.
      if (last && block.fromA - last.toA < 3 && block.fromB - last.toB < 3) blocks[blocks.length - 1] = new Change(last.fromA, block.toA, last.fromB, block.toB);
      else blocks.push(block);
    }
  }
  const stop = now() + markTime;
  return blocks.flatMap(block => {
    const sizeA = block.toA - block.fromA, sizeB = block.toB - block.fromB;
    if (!sizeA || !sizeB || sizeA > markSize || sizeB > markSize || now() > stop) return [block];
    return diff(a.slice(block.fromA, block.toA), b.slice(block.fromB, block.toB), { scanLimit: 500 })
      .map(c => new Change(block.fromA + c.fromA, block.fromA + c.toA, block.fromB + c.fromB, block.fromB + c.toB));
  });
}

const theme = EditorView.theme({
  '&': { fontSize: '12px', backgroundColor: 'var(--diff-background)', color: 'var(--text)' },
  '.cm-content': { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', caretColor: 'var(--text)' },
  '.cm-specialChar': { color: 'var(--danger)' },
  '.cm-gutters': { backgroundColor: 'var(--inset)', color: 'var(--text-muted)', borderRight: '1px solid var(--divider)' },
  '.cm-content ::selection, .cm-content::selection': { background: 'var(--selected-border)', color: 'var(--text)' },
  '.cm-collapsedLines': { background: 'var(--inset)', color: 'var(--accent-text)', fontFamily: 'inherit' },
  '&.cm-focused': { outline: '2px solid var(--accent)', outlineOffset: '-2px' },
  // Use stronger fills for changed text within each changed line.
  '&.cm-merge-a .cm-changedLine, .cm-deletedChunk': { backgroundColor: 'var(--diff-remove-line)' },
  '&.cm-merge-b .cm-changedLine': { backgroundColor: 'var(--diff-add-line)' },
  '&.cm-merge-a .cm-changedText, .cm-deletedChunk .cm-deletedText, &.cm-merge-b .cm-deletedText': {
    background: 'var(--diff-remove-text)', borderRadius: '2px',
  },
  '&.cm-merge-b .cm-changedText': { background: 'var(--diff-add-text)', borderRadius: '2px' },
  '.cm-changeGutter': { width: '1.3em', padding: '0', textAlign: 'center' },
  '&.cm-merge-a .cm-changedLineGutter, .cm-deletedLineGutter': {
    background: 'var(--diff-remove-line)', color: 'var(--danger)',
  },
  '&.cm-merge-b .cm-changedLineGutter': { background: 'var(--diff-add-line)', color: 'var(--positive)' },
  '&.cm-merge-a .cm-changedLineGutter::before, .cm-deletedLineGutter::before': { content: '"−"' },
  '&.cm-merge-b .cm-changedLineGutter::before': { content: '"+"' },
});

// GitHub Flavored Markdown. A fenced code block with a known language gets the colors of
// that language. A nested Markdown block does not color its own fenced code blocks.
const markdownSupport = markdown({ base: markdownLanguage, codeLanguages: info => parser(fenceLanguage(info)) });

function language(path: string): Extension {
  const name = languageName(path);
  return name === 'markdown' ? markdownSupport : parser(name) ?? [];
}

function extensions(path: string): Extension[] {
  return [
    lineNumbers(),
    highlightSpecialChars(),
    EditorState.readOnly.of(true),
    syntaxHighlighting(codeHighlighter),
    language(path),
    theme,
  ];
}

function diffConfig(oldText: string, newText: string, lines: readonly LineChange[] | null) {
  return { override: (a: string, b: string) => changesFromLines(oldText, newText, a, b, lines) };
}

// unifiedDiff is the extension of the Unified layout for a document of newText. A text
// for `original` splits only at "\n" and "\r\n". Thus the old document comes from an
// EditorState, which also splits at a lone "\r", as the new document and Split do.
export function unifiedDiff(oldText: string, newText: string, lines: readonly LineChange[] | null): Extension {
  const original = EditorState.create({ doc: oldText }).doc;
  return unifiedMergeView({ original, mergeControls: false, gutter: true, highlightChanges: true, collapseUnchanged: collapse, diffConfig: diffConfig(oldText, newText, lines) });
}

export function showDiff(parent: HTMLElement, path: string, oldText: string, newText: string, lines: readonly LineChange[] | null, layout: DiffLayout): CodeView {
  if (layout === 'split') {
    return new MergeView({
      a: { doc: oldText, extensions: extensions(path) },
      b: { doc: newText, extensions: extensions(path) },
      parent,
      gutter: true,
      highlightChanges: true,
      collapseUnchanged: collapse,
      diffConfig: diffConfig(oldText, newText, lines),
    });
  }
  return new EditorView({
    parent,
    state: EditorState.create({ doc: newText, extensions: [...extensions(path), unifiedDiff(oldText, newText, lines)] }),
  });
}

export function showFile(parent: HTMLElement, path: string, text: string): CodeView {
  return new EditorView({ parent, state: EditorState.create({ doc: text, extensions: extensions(path) }) });
}
