import { joinRows, rowAt } from './message-marks.js';

// A row of a terminal that Search history found. session, run, and terminal identify the
// terminal. lead, match, and tail are the text of the line of the match: the text before
// the match, the match, and the text after it. before and after are the lines around
// that line, nearest last and nearest first. cutStart and cutEnd tell that the line can
// have more text before lead or after tail, because the context of the result ends there.
// later is the number of copies of the target below it in the same terminal. See
// sameText.
export interface RowTarget {
  session: string;
  run: string;
  terminal: number;
  title: string;
  workspace: string;
  before: readonly string[];
  lead: string;
  match: string;
  tail: string;
  after: readonly string[];
  cutStart?: boolean;
  cutEnd?: boolean;
  later?: number;
}

// The text of a target that locateRow looks for.
type TargetText = Pick<RowTarget, 'before' | 'lead' | 'match' | 'tail' | 'after' | 'cutStart' | 'cutEnd'>;

const spaces = /\s+/g;
const strip = (text: string) => text.replace(spaces, '');

// The parts of the text of a target, without spaces and line breaks.
function parts(target: TargetText): { lead: string; line: string; before: string; after: string } {
  const lead = strip(target.lead);
  return { lead, line: lead + strip(target.match) + strip(target.tail), before: target.before.map(strip).join(''), after: target.after.map(strip).join('') };
}

// sameText tells whether two targets are copies: locateRow finds them at the same places
// of a terminal.
export function sameText(a: TargetText, b: TargetText): boolean {
  const x = parts(a), y = parts(b);
  return x.lead === y.lead && x.line === y.line && x.before === y.before && x.after === y.after && !a.cutStart === !b.cutStart && !a.cutEnd === !b.cutEnd;
}

// locateRow returns the row of the terminal that shows the match of a target, or -1.
// rows are the text rows of the terminal from the oldest row.
//
// The view can show the text at another width than the row log has, and an application
// can indent a row. Thus the search ignores all spaces and line breaks. It looks first
// for the line with the lines around it, then with the lines of one side, then for the
// line alone. It takes the last place, because an application that draws its output
// again leaves earlier copies above the current one. For a target with later copies, it
// skips one place for each copy. A form with too few places goes to the next form.
//
// The line of the target must be all of a line of the terminal: it starts at the start
// of a row and ends at the end of a row. Thus the line `cat` is not in a row with
// `catalog`. A side that the context of the result cut has no such rule.
export function locateRow(rows: readonly string[], target: TargetText & Pick<RowTarget, 'later'>): number {
  const { lead, line, before, after } = parts(target);
  if (!line) return -1;
  const joined = joinRows(rows);
  // The offsets in the joined text where a row starts. The end of a row is the start of
  // the next one.
  const edges = new Set(joined.starts);
  const forms: [string, string][] = [[before, after], ['', after], [before, ''], ['', '']];
  const tried = new Set<string>();
  for (const [above, below] of forms) {
    const needle = above + line + below;
    if (tried.has(needle)) continue;
    tried.add(needle);
    let skip = target.later ?? 0;
    for (let offset = joined.text.lastIndexOf(needle); offset >= 0; offset = offset > 0 ? joined.text.lastIndexOf(needle, offset - 1) : -1) {
      const start = offset + above.length, end = start + line.length;
      if (!(target.cutStart || edges.has(start)) || !(target.cutEnd || edges.has(end))) continue;
      if (skip === 0) return rowAt(joined.starts, start + lead.length);
      skip--;
    }
  }
  return -1;
}

// The parts of the page that a jump to a row uses. app.ts supplies them.
export interface RowJumpHost {
  // The selected session, or empty.
  session(): string;
  // The run of the terminal that the session view shows, or empty.
  shownRun(): string;
  // Whether the terminal of the view drew its first frame.
  drawn(): boolean;
  // The number of opens of a session view. Each open adds one.
  opens(): number;
  // Show the session in place of the workspace pane, when the pane covers it.
  reveal(): void;
  // Open the terminal of a target. Resolve with the number of that open, or null when
  // the open did not occur or failed.
  open(target: RowTarget): Promise<number | null>;
  // The text rows of the shown terminal from the oldest row, or null without a terminal.
  rows(): string[] | null;
  // Scroll the shown terminal to a row and mark the row for a moment.
  scroll(row: number): void;
  // The first row that the view shows, and whether the view shows the latest output.
  top(): number;
  atEnd(): boolean;
  // The time in milliseconds. Tests replace it.
  now?(): number;
  // Show an error toast for a jump.
  failed(target: RowTarget, detail: string): void;
}

// RowJump shows a result of Search history in its terminal. It opens the terminal of
// the result when the view shows another one. Then it finds the row by its text and
// scrolls to it.
//
// A newer click stops an older one. The newer click waits until the open of the older
// click ends, so that the page does not refuse its own open. Thus the last click decides
// the session, the terminal, and the row. Another open of the session view, and a move
// in the shown terminal, also stop a jump that did not scroll yet. See cancel.
//
// A view that opens a terminal can fit its size after the first frame, for example
// when the terminal selector takes a row. The server then sends a full frame, and a full
// frame shows the latest output. Thus the jump scrolls to its row again when such a
// frame comes within holdTime of the jump.
const holdTime = 2000;

export class RowJump {
  private clicks = 0;
  private opening: Promise<unknown> = Promise.resolve(); // The open of the last click.
  // The jump that waits for the first frame of its terminal.
  private waiting: { target: RowTarget; open: number } | null = null;
  // The last jump, the first row of the view after it, and the end of its hold.
  private placed: { target: RowTarget; open: number; top: number; until: number } | null = null;

  constructor(private readonly host: RowJumpHost) {}

  // Stop a jump that did not scroll yet. Call it when the user moves the shown terminal.
  cancel(): void {
    this.clicks++;
    this.waiting = this.placed = null;
  }

  async show(target: RowTarget): Promise<void> {
    const click = ++this.clicks;
    this.waiting = this.placed = null;
    this.host.reveal();
    await this.opening;
    if (click !== this.clicks) return;
    if (this.host.session() === target.session && this.host.shownRun() === target.run && this.host.drawn()) {
      this.seek(target, true);
      return;
    }
    const opening = this.opening = this.host.open(target);
    const open = await opening;
    if (open === null || click !== this.clicks || this.host.opens() !== open) return;
    this.waiting = { target, open };
    if (this.host.drawn()) this.rendered();
  }

  // The terminal of the view drew a frame.
  rendered(): void {
    const waiting = this.waiting;
    if (waiting) {
      this.waiting = null;
      if (this.host.opens() === waiting.open && this.host.session() === waiting.target.session) this.seek(waiting.target, true);
      return;
    }
    const placed = this.placed;
    if (!placed) return;
    if (this.now() > placed.until || this.host.opens() !== placed.open || this.host.session() !== placed.target.session) {
      this.placed = null;
    } else if (this.host.top() !== placed.top && this.host.atEnd()) {
      // A full frame moved the view to the latest output.
      this.seek(placed.target, false);
    }
  }

  private now(): number { return this.host.now?.() ?? performance.now(); }

  // Scroll to the row of a target. report shows an error toast when the terminal does
  // not show the row.
  private seek(target: RowTarget, report: boolean): void {
    const rows = this.host.rows();
    const row = rows ? locateRow(rows, target) : -1;
    if (row < 0) {
      if (report) this.host.failed(target, 'The terminal does not show this row. The terminal can have dropped the row from its scrollback, or the application can have drawn its output again.');
      return;
    }
    this.host.scroll(row);
    this.placed = { target, open: this.host.opens(), top: this.host.top(), until: this.placed?.until ?? this.now() + holdTime };
  }
}
