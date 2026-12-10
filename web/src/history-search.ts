import { element } from './dom.js';
import { call, errorMessage } from './protocol.js';
import type { HistoryContext, HistoryCursor, HistoryFilter, HistoryHit, HistoryScope, Project, ServerInfo, TerminalInfo } from './protocol.js';
import { sameText } from './row-jump.js';
import type { RowTarget } from './row-jump.js';
import { isLive } from './terminal-picker.js';

// The page of the browser tab. A page without a session, such as Home, has no session. A
// page outside a project has no project.
export interface SearchPage { session?: string; project?: string; projectName?: string }

// The parts of the page that the Search view uses. app.ts supplies them.
export interface SearchHost {
  // Show a result in its terminal.
  show(target: RowTarget): void;
  // Show a result of a chat session: scroll the chat to the turn of the result.
  showTurn(hit: HistoryHit): void;
  // Show the Search view in the workspace pane.
  reveal(): void;
  // The terminals of the selected session in start order.
  terminals(): readonly TerminalInfo[];
  // The terminal that the session view shows.
  shown(): TerminalInfo | undefined;
}

// The recorded rows of a result show this number of rows on each side of the match. The
// server has a limit of 240.
const contextRows = 12;
// A jump to the terminal finds the row with at most this number of lines on each side.
const jumpLines = 2;

// The heading above the results of one terminal.
interface Heading { session: string; run: string; chat: boolean; badge: HTMLElement }
// The recorded rows of a result, and the read that loads them.
interface Rows { box: HTMLElement; text: HTMLPreElement; status: HTMLElement; read: AbortController | null }
interface Item { hit: HistoryHit; entry: HTMLLIElement; go: HTMLButtonElement; rows: Rows | null }

// The Search view of the workspace pane finds literal text in the rows that the terminals
// showed. A heading names the terminal of each group of results. Show in terminal scrolls
// the session terminal to the row of a result, and the list stays. When the terminal does
// not show the row, the result shows its recorded rows. The view keeps its text and its
// results in the browser tab while the page changes. A hidden view keeps them too.
export class HistorySearch {
  private readonly pane = element('search-pane', HTMLElement);
  private readonly form = element('search-form', HTMLFormElement);
  private readonly query = element('search-query', HTMLInputElement);
  private readonly scope = element('search-scope', HTMLSelectElement);
  private readonly matchCase = element('search-case', HTMLInputElement);
  private readonly status = element('search-status', HTMLElement);
  private readonly results = element('search-results', HTMLElement);
  private readonly list = element('search-list', HTMLOListElement);
  private readonly more = element('search-more', HTMLButtonElement);
  private page: SearchPage = {};
  // The project of the project option. It follows the page, except while the scope is
  // the project.
  private project: { id: string; name: string } | null = null;
  private filter: HistoryFilter | null = null;
  private items: Item[] = [];
  private headings: Heading[] = [];
  private cursor: HistoryCursor | undefined;
  private request: AbortController | undefined;
  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private loading = false;
  private shown = false;
  // The view changed This session to All sessions, because it showed on a page without a
  // session. See setShown.
  private automatic = false;
  // The scroll position of the results. A hidden scroll area loses it.
  private scrolled = 0;
  // The result of the last Show in terminal, and the target of its jump.
  private current: { item: Item; target: RowTarget } | null = null;

  constructor(private readonly server: () => ServerInfo | null, private readonly host: SearchHost, private readonly send: typeof call = call) {
    this.form.onsubmit = event => { event.preventDefault(); this.restart(); };
    this.query.oninput = () => {
      this.invalidate();
      this.reset();
      this.message(this.query.value.trim() ? 'Search text changed. Searching…' : '');
      this.timer = setTimeout(() => this.restart(), 250);
    };
    this.scope.onchange = () => { this.automatic = false; this.scopeOptions(); this.restart(); };
    this.matchCase.onchange = () => this.restart();
    this.more.onclick = () => { void this.load(); };
    this.results.addEventListener('scroll', () => { if (this.results.clientHeight) this.scrolled = this.results.scrollTop; });
    // Down in the search field goes to the first result. Up and Down move between the
    // results.
    this.query.addEventListener('keydown', event => {
      const first = this.items[0];
      if (event.key !== 'ArrowDown' || !first) return;
      event.preventDefault();
      first.go.focus();
    });
    this.list.addEventListener('keydown', event => {
      if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
      const index = this.items.findIndex(item => item.go === document.activeElement);
      if (index < 0) return;
      event.preventDefault();
      this.items[Math.max(0, Math.min(this.items.length - 1, index + (event.key === 'ArrowDown' ? 1 : -1)))]?.go.focus();
    });
    this.message('');
  }

  // Select the page of the browser tab. A search of This session follows the selected
  // session. The view searches again when it shows. After an automatic change to All
  // sessions, the next session returns to This session.
  select(page: SearchPage): void {
    this.page = page;
    if (this.automatic && page.session) {
      this.automatic = false;
      this.scope.value = 'session';
    }
    this.scopeOptions();
    this.mark();
  }

  // The projects changed, for example after a rename or a removal. The project option
  // shows the current name. A page whose project was removed has no project. A search of
  // a removed project changes to All sessions.
  projectsChanged(projects: readonly Pick<Project, 'id' | 'name'>[]): void {
    const current = projects.find(project => project.id === this.page.project);
    const page: SearchPage = this.page.session ? { session: this.page.session } : {};
    this.page = current ? { ...page, project: current.id, projectName: current.name } : page;
    let removed = false;
    if (this.scope.value === 'project' && this.project) {
      const id = this.project.id, scoped = projects.find(project => project.id === id);
      if (scoped) this.project = { id, name: scoped.name || 'This project' };
      else {
        this.scope.value = 'all';
        removed = true;
      }
    }
    this.scopeOptions();
    if (removed && this.shown) this.restart();
  }

  // Search this project, from the menu of a project. The project option then names that
  // project, also when the page has another project.
  searchProject(project: string, name: string): void {
    this.automatic = false;
    this.scope.value = 'project';
    this.project = { id: project, name: name || 'This project' };
    this.scopeOptions();
    this.restart();
  }

  // The workspace pane shows or hides the view. A click on the search icon moves the focus
  // to the search field, except on a touch screen, where the on-screen keyboard would
  // cover the results.
  //
  // A page without a session has no This session. A search of This session that shows on
  // such a page changes to All sessions. A hidden view keeps its scope.
  setShown(shown: boolean, click = false): void {
    const opened = shown && !this.shown;
    this.shown = shown;
    if (!shown) return;
    if (this.scope.value === 'session' && !this.page.session) {
      this.scope.value = 'all';
      this.automatic = true;
    }
    this.scopeOptions();
    if (opened) this.results.scrollTop = this.scrolled;
    if (this.stale()) this.restart();
    if (click && matchMedia('(pointer: fine)').matches) this.focus();
  }

  // Move the focus to the search field and select its text.
  focus(): void {
    this.query.focus();
    this.query.select();
  }

  // Whether the shown view has the keyboard focus. A jump then leaves the focus in the
  // view, so that the keys for the next result do not go to the terminal.
  hasFocus(): boolean {
    return this.shown && this.pane.contains(document.activeElement);
  }

  // Show which terminal the session view shows. A result of another terminal of the
  // selected session gets a button that names its terminal.
  mark(): void {
    const terminals = this.host.terminals(), shown = this.page.session ? this.host.shown() : undefined;
    for (const heading of this.headings) heading.badge.hidden = heading.chat || !shown || heading.session !== this.page.session || heading.run !== shown.run;
    for (const item of this.items) {
      const button = showButton(item.hit, this.page.session, terminals, shown);
      item.go.textContent = button.text;
      item.go.title = button.title;
    }
  }

  // The terminal does not show the row of a jump. The result shows its recorded rows,
  // and the pane shows the view. Return false when the list no longer has the result.
  notShown(target: RowTarget): boolean {
    const current = this.current;
    if (current?.target !== target) return false;
    this.host.reveal();
    // A search that runs when the view shows replaces the results.
    if (this.current !== current) return false;
    void this.loadRows(current.item);
    current.item.entry.scrollIntoView({ block: 'nearest' });
    return true;
  }

  // The project option names the project of the page, except while the scope is the
  // project. A page without a session has no This session.
  private scopeOptions(): void {
    if (this.scope.value !== 'project') this.project = this.page.project ? { id: this.page.project, name: this.page.projectName || 'This project' } : null;
    const own = this.scope.querySelector<HTMLOptionElement>('option[value="session"]');
    const project = this.scope.querySelector<HTMLOptionElement>('option[value="project"]');
    if (own) own.disabled = !this.page.session;
    if (project) {
      project.disabled = !this.project;
      project.textContent = this.project?.name || 'This project';
    }
  }

  private invalidate(): void {
    clearTimeout(this.timer);
    this.generation++;
    this.request?.abort();
    for (const item of this.items) item.rows?.read?.abort();
    this.loading = false;
  }

  private reset(): void {
    this.filter = null;
    this.items = [];
    this.headings = [];
    this.current = null;
    this.cursor = undefined;
    this.list.replaceChildren();
    this.more.hidden = true;
    this.more.disabled = false;
    this.scrolled = this.results.scrollTop = 0;
  }

  // Whether the results do not belong to the text and the scope of the view on the
  // selected page, for example after a change of the session.
  private stale(): boolean {
    const filter = this.filter;
    if (!filter) return !!this.query.value.trim();
    return filter.scope !== this.scope.value || (filter.scope === 'session' && filter.session !== this.page.session);
  }

  private restart(): void {
    this.invalidate();
    this.reset();
    const scope = this.scope.value as HistoryScope;
    if (!this.query.value.trim()) { this.message(''); return; }
    if (Array.from(this.query.value).length > 256) { this.message('Use at most 256 characters.', true); return; }
    // A hidden view on a page without a session keeps This session. It searches when it
    // shows. See setShown.
    if (scope === 'session' && !this.page.session) return;
    this.filter = { query: this.query.value, scope, matchCase: this.matchCase.checked,
      ...(scope === 'session' && this.page.session ? { session: this.page.session } : {}),
      ...(scope === 'project' && this.project ? { project: this.project.id } : {}) };
    void this.load();
  }

  private message(text: string, error = false): void {
    this.status.textContent = text;
    this.status.classList.toggle('form-error', error);
  }

  private async load(): Promise<void> {
    const server = this.server();
    if (!server || !this.filter || this.loading) return;
    const generation = this.generation;
    const filter = { ...this.filter, ...(this.cursor ? { cursor: this.cursor } : {}) };
    const controller = this.request = new AbortController();
    this.loading = true;
    this.more.disabled = true;
    this.message(this.items.length ? 'Loading more results…' : 'Searching recorded output…');
    try {
      const page = await this.send(server, { operation: 'history-search', search: filter }, controller.signal);
      if (generation !== this.generation) return;
      this.cursor = page.cursor ?? (page.incomplete ? filter.cursor : undefined);
      for (const hit of page.matches) this.add(hit, filter.scope);
      this.mark();
      this.more.hidden = !page.more && !page.incomplete;
      this.more.textContent = page.incomplete ? (page.more ? 'Continue search' : 'Retry search') : 'Show more results';
      const count = `${this.items.length} ${this.items.length === 1 ? 'result' : 'results'}`;
      // The server reads each earlier terminal into the row log once. Until then, search
      // does not find its rows.
      const preparing = page.preparing ? ' Some earlier terminals are not ready for search yet. Search again later.' : '';
      this.message((page.incomplete ? `${count} loaded · Search incomplete · Oldest first. ${page.more ? 'Continue search to reach newer output.' : 'No progress before the time limit. Retry this page or select a smaller scope.'}` : this.items.length ? `${count}${page.more ? ' loaded' : ''} · Oldest first.`
        : 'No matching output. Try another search term or a broader scope.') + preparing);
    } catch (error) {
      if (generation === this.generation) this.message(`Cannot search history: ${errorMessage(error)}`, true);
    } finally {
      if (generation === this.generation) {
        this.loading = false;
        this.more.disabled = false;
      }
    }
  }

  // Add a result below the others. A result of another terminal than the result above it
  // gets a heading first.
  private add(hit: HistoryHit, scope: HistoryScope): void {
    const last = this.headings.at(-1);
    if (last?.session !== hit.anchor.session || last.run !== hit.anchor.run) this.headings.push(this.heading(hit, scope));
    const entry = document.createElement('li');
    entry.className = 'search-result';
    const meta = document.createElement('div');
    meta.className = 'search-meta';
    const time = document.createElement('time');
    time.dateTime = hit.created;
    time.textContent = new Date(hit.created).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
    const go = document.createElement('button');
    go.type = 'button';
    go.className = 'search-go';
    meta.append(time, go);
    entry.append(meta, snippet(hit.context));
    const item: Item = { hit, entry, go, rows: null };
    go.onclick = () => this.show(item);
    this.items.push(item);
    this.list.append(entry);
  }

  // The heading above the results of one terminal. It names the terminal and its tool.
  // Outside the scope of one session, it names the session first. It says when the
  // session view shows the terminal.
  private heading(hit: HistoryHit, scope: HistoryScope): Heading {
    const row = document.createElement('li');
    row.className = 'search-terminal';
    const names = document.createElement('span');
    names.className = 'search-terminal-names';
    const terminal = `${hit.chat ? 'Turn' : 'Terminal'} ${hit.terminal} · ${hit.tool || 'Tool not recorded'}`;
    const first = document.createElement('strong');
    names.append(first);
    if (scope === 'session') first.textContent = terminal;
    else {
      first.textContent = hit.title || 'Untitled session';
      first.title = hit.workspace;
      const second = document.createElement('span');
      second.textContent = terminal;
      names.append(second);
    }
    const badge = document.createElement('span');
    badge.className = 'badge';
    badge.textContent = 'Shown';
    badge.hidden = true;
    row.append(names, badge);
    this.list.append(row);
    return { session: hit.anchor.session, run: hit.anchor.run, chat: !!hit.chat, badge };
  }

  // Show in terminal. The jump looks for the line of the match and its nearest lines. A
  // later result of the same terminal can have the same text, for example the same reply
  // to another message. The jump then skips the places of such copies.
  private show(item: Item): void {
    const hit = item.hit, target = jumpTarget(hit);
    target.later = this.items.filter(other => other.hit.anchor.run === hit.anchor.run && other.hit.anchor.row > hit.anchor.row && sameText(jumpTarget(other.hit), target)).length;
    // The user works with these results now. A jump to another session keeps them.
    this.automatic = false;
    if (this.current) {
      this.current.item.entry.classList.remove('current');
      this.current.item.entry.removeAttribute('aria-current');
    }
    item.entry.classList.add('current');
    item.entry.setAttribute('aria-current', 'true');
    this.current = { item, target };
    if (hit.chat) this.host.showTurn(hit);
    else this.host.show(target);
  }

  // Read the recorded rows around the match of a result, and show them below its
  // snippet. A failed read keeps the result and its snippet.
  private async loadRows(item: Item): Promise<void> {
    const server = this.server();
    if (!server) return;
    const rows = item.rows ?? this.rowsBox(item);
    rows.read?.abort();
    const controller = rows.read = new AbortController();
    rows.status.textContent = 'Loading the recorded rows…';
    rows.status.classList.remove('form-error');
    try {
      const text = await this.send(server, { operation: 'history-context', context: { anchor: item.hit.anchor, before: contextRows, after: contextRows } }, controller.signal);
      if (rows.read !== controller) return;
      rows.status.textContent = '';
      const mark = document.createElement('mark');
      mark.textContent = text.match;
      rows.text.replaceChildren(document.createTextNode(text.before), mark, document.createTextNode(text.after));
      // The rows before the match can fill the box. Show the match in the middle.
      rows.text.scrollTop = mark.offsetTop - rows.text.clientHeight / 2;
    } catch (error) {
      if (rows.read !== controller) return;
      rows.status.textContent = `Cannot read the recorded rows: ${errorMessage(error)}`;
      rows.status.classList.add('form-error');
    } finally {
      if (rows.read === controller) rows.read = null;
    }
  }

  // The box of the recorded rows below the snippet of a result. Its close button removes
  // it.
  private rowsBox(item: Item): Rows {
    const box = document.createElement('div');
    box.className = 'search-rows';
    const head = document.createElement('div');
    head.className = 'search-rows-head';
    const note = document.createElement('span');
    note.textContent = 'The terminal no longer shows this row. These rows come from the recorded output.';
    const hide = document.createElement('button');
    hide.type = 'button';
    hide.className = 'icon-button';
    hide.textContent = '×';
    hide.title = 'Hide the recorded rows';
    hide.setAttribute('aria-label', hide.title);
    head.append(note, hide);
    const status = document.createElement('p');
    status.className = 'search-rows-status';
    status.setAttribute('role', 'status');
    const text = document.createElement('pre');
    box.append(head, status, text);
    item.entry.append(box);
    const rows: Rows = { box, text, status, read: null };
    hide.onclick = () => {
      rows.read?.abort();
      rows.read = null;
      box.remove();
      item.rows = null;
      item.go.focus();
    };
    item.rows = rows;
    return rows;
  }
}

// The Show in terminal button of a result. A result of another terminal of the selected
// session names that terminal. A result of another session opens that session.
export function showButton(hit: HistoryHit, session: string | undefined, terminals: readonly TerminalInfo[], shown: TerminalInfo | undefined): { text: string; title: string } {
  if (hit.chat) {
    const title = hit.anchor.session === session ? `Scroll the chat to turn ${hit.terminal}.` : `Open “${hit.title || 'Untitled session'}” and scroll its chat to turn ${hit.terminal}.`;
    return { text: 'Show in chat', title };
  }
  if (hit.anchor.session !== session) return { text: 'Show in terminal', title: `Open “${hit.title || 'Untitled session'}” and scroll its terminal to this row.` };
  if (!shown || hit.anchor.run === shown.run) return { text: 'Show in terminal', title: 'Scroll the session terminal to this row. The position comes from the terminal text.' };
  const terminal = terminals.find(item => item.run === hit.anchor.run);
  const live = !!terminal && terminal === terminals.at(-1) && isLive(terminal);
  return {
    text: `Show in terminal ${hit.terminal}`,
    title: live ? `Open terminal ${hit.terminal}, the live terminal, and scroll it to this row.`
      : `Open the saved final screen of terminal ${hit.terminal} and scroll it to this row. Input and Send are off in that view.`,
  };
}

// The target of a jump to the row of a result: the line of the match and its nearest
// lines.
function jumpTarget(hit: HistoryHit): RowTarget {
  const text = hit.context, above = text.before.split('\n'), below = text.after.split('\n');
  return { session: hit.anchor.session, run: hit.anchor.run, terminal: hit.terminal, title: hit.title, workspace: hit.workspace,
    before: above.slice(0, -1).slice(-jumpLines), lead: above.at(-1) ?? '', match: text.match, tail: below[0] ?? '', after: below.slice(1, 1 + jumpLines),
    // The context can end inside a long line. That side of the line is then not all of it.
    cutStart: above.length === 1 && text.moreBefore, cutEnd: below.length === 1 && text.moreAfter };
}

// The text around the match in at most three lines. The match is marked.
function snippet(text: HistoryContext): HTMLElement {
  const node = document.createElement('div');
  node.className = 'search-snippet';
  const mark = document.createElement('mark');
  mark.textContent = text.match;
  const before = Array.from(text.before).slice(-60).join('');
  const after = Array.from(text.after).slice(0, 90).join('');
  node.append(document.createTextNode((text.moreBefore || text.before.length > before.length ? '…' : '') + before), mark,
    document.createTextNode(after + (text.moreAfter || text.after.length > after.length ? '…' : '')));
  return node;
}
