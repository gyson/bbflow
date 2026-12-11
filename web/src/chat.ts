import { renderMarkdown } from './markdown.js';
import { call, errorMessage } from './protocol.js';
import type { ChatStep, ChatTurn, ChatTurns, SentMessage, ServerInfo } from './protocol.js';
import { toolBadge } from './tool-cards.js';

// The chat view shows the turns of a chat session: each sent message, the steps of the
// CLI, and its reply. The server derives the turns from the recorded lines of the CLI. A read gives
// the latest turns that fit in one reply, and Earlier turns reads the turns before them.
// While a turn runs, the view reads the latest turns again each second.
export class ChatView {
  private session = '';
  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private shown = '';
  private pages = new ChatPages();
  // The read of earlier turns that runs now.
  private reading: Promise<boolean> | undefined;
  // The run of a turn to scroll to after the next render.
  private target = '';
  // The runs whose steps the user opened or closed. The steps of a running turn are open
  // by default, and the steps of an ended turn are closed.
  private readonly work = new Map<string, boolean>();
  // The tool steps whose output the user opened, as run:index.
  private readonly outputs = new Set<string>();
  // The run whose details show, or an empty string.
  private details = '';

  constructor(private readonly root: HTMLElement, private readonly host: {
    server(): ServerInfo | null;
    // Tell whether the latest turn runs, after each read of the latest turns.
    running(running: boolean): void;
    // Open the choices of the next message.
    change(): void;
    // True when the view can change the choices of the next message.
    changeable(): boolean;
    // The label of a permission mode of a plugin, or undefined.
    permission(type: string, value: string): string | undefined;
    // The handoff prompt of the session, or an empty string.
    handoff(): string;
  }) {
    root.addEventListener('click', event => {
      const target = event.target instanceof Element ? event.target.closest<HTMLElement>('[data-action]') : null;
      if (!target) return;
      if (target.dataset.action === 'change') this.host.change();
      if (target.dataset.action === 'earlier') void this.readEarlier();
      if (target.dataset.action === 'details') this.showDetails(target.dataset.run === this.details ? '' : target.dataset.run ?? '');
    });
    root.addEventListener('toggle', event => {
      const details = event.target;
      if (!(details instanceof HTMLDetailsElement)) return;
      const step = details.dataset.step;
      if (step && details.open) this.outputs.add(step);
      else if (step) this.outputs.delete(step);
      else workChoice(this.work, details);
    }, true);
    // A click outside the details or Escape closes them.
    document.addEventListener('click', event => {
      if (this.details && !(event.target instanceof Element && event.target.closest('.chat-details, [data-action="details"]'))) this.showDetails('');
    });
    document.addEventListener('keydown', event => {
      if (event.key === 'Escape' && this.details) this.showDetails('');
    });
  }

  // Show the turns of a session. Another session clears the view first. The view reads
  // the turns again on refresh.
  show(session: string): void {
    if (session === this.session) return;
    this.session = session;
    this.shown = '';
    this.target = '';
    this.pages = new ChatPages();
    this.reading = undefined;
    this.work.clear();
    this.outputs.clear();
    this.details = '';
    this.root.replaceChildren();
    void this.refresh();
  }

  hide(): void {
    this.session = '';
    this.generation++;
    clearTimeout(this.timer);
  }

  async refresh(): Promise<void> {
    const server = this.host.server(), session = this.session;
    if (!server || !session) return;
    const generation = ++this.generation;
    clearTimeout(this.timer);
    let page: ChatTurns;
    try {
      page = await call(server, { operation: 'chat-turns', session });
    } catch (error) {
      if (generation === this.generation) this.problem(errorMessage(error));
      return;
    }
    if (generation !== this.generation) return;
    this.pages.latest(page);
    this.render();
    this.tick();
    const running = page.turns.some(turn => !turn.ended);
    if (running) this.timer = setTimeout(() => void this.refresh(), 1000);
    this.host.running(running);
  }

  // Scroll to the turn of a run. The view reads earlier turns until it has that turn.
  async reveal(session: string, run: string): Promise<void> {
    this.show(session);
    this.target = run;
    if (!this.reach()) await this.refresh();
    while (this.target === run && this.session === session && !this.reach() && this.pages.more) {
      if (!await this.readEarlier()) return;
    }
  }

  // Read the turns before the first turn that the view has. A second call during a read
  // waits for that read. The view keeps the turns that it shows in place. Return false
  // after a failure.
  private readEarlier(): Promise<boolean> {
    this.reading ??= this.readPage().finally(() => { this.reading = undefined; });
    return this.reading;
  }

  private async readPage(): Promise<boolean> {
    const server = this.host.server(), session = this.session, first = this.pages.turns[0];
    if (!server || !first) return false;
    let page: ChatTurns;
    try {
      page = await call(server, { operation: 'chat-turns', session, run: first.run });
    } catch (error) {
      if (session === this.session) this.problem(errorMessage(error));
      return false;
    }
    if (session !== this.session) return false;
    this.pages.earlier(page, first.number);
    const height = this.root.scrollHeight, keep = !this.target;
    this.render(false);
    if (keep) this.root.scrollTop += this.root.scrollHeight - height;
    return true;
  }

  // Scroll to the target turn when the view shows it.
  private reach(): boolean {
    if (!this.target) return true;
    const node = [...this.root.querySelectorAll<HTMLElement>('[data-turn]')].find(item => item.dataset.turn === this.target);
    if (!node) return false;
    this.target = '';
    node.scrollIntoView({ block: 'start' });
    return true;
  }

  private problem(text: string): void {
    const note = document.createElement('p');
    note.className = 'chat-problem';
    note.textContent = `Cannot read the chat. ${text}`;
    this.root.replaceChildren(note);
    this.shown = '';
  }

  // A render of the latest turns keeps the view at the end when it was there. A render
  // after earlier turns keeps the turns that the view shows in place.
  private render(follow = true): void {
    const turns = this.pages.turns, more = this.pages.more;
    const labels = turns.map(turn => this.permission(turn));
    const key = JSON.stringify([this.host.handoff(), this.host.changeable(), more, turns, labels]);
    if (key !== this.shown) {
      this.shown = key;
      const atEnd = this.root.scrollTop + this.root.clientHeight >= this.root.scrollHeight - 40;
      const list = document.createElement('div');
      list.className = 'chat-turns';
      if (more) {
        const button = add(list, 'button', 'chat-earlier', 'Earlier turns');
        button.dataset.action = 'earlier';
      }
      const prompt = this.host.handoff();
      turns.forEach((turn, i) => {
        const rule = switchNode(turns[i - 1], turn, prompt);
        if (rule) list.append(rule);
        list.append(this.turn(turn, i === turns.length - 1));
      });
      this.root.replaceChildren(list);
      if (follow && atEnd && !this.target) requestAnimationFrame(() => { this.root.scrollTop = this.root.scrollHeight; });
    }
    this.reach();
  }

  // Update the time of each running tool call.
  private tick(): void {
    for (const cell of this.root.querySelectorAll<HTMLElement>('[data-since]')) runningTime(cell, Date.now());
  }

  // Show the details of the turn of run, or of no turn.
  private showDetails(run: string): void {
    this.details = run;
    for (const button of this.root.querySelectorAll<HTMLElement>('[data-action="details"]')) {
      const open = button.dataset.run === run;
      button.setAttribute('aria-expanded', String(open));
      const list = button.nextElementSibling;
      if (list instanceof HTMLElement) list.hidden = !open;
    }
  }

  private permission(turn: ChatTurn): string {
    const value = turn.choices?.permission ?? '';
    return value && (this.host.permission(turn.toolType ?? '', value) ?? value);
  }

  // A turn shows the message, a line with the steps and the details, and the reply.
  private turn(turn: ChatTurn, latest: boolean): HTMLElement {
    const live = !turn.ended;
    const node = add(null, 'article', 'chat-turn');
    node.dataset.turn = turn.run;
    if (turn.message) node.append(messageNode(turn.message, this.host.handoff()));
    const agent = add(node, 'div', 'chat-agent');
    if (turn.steps.length || live) {
      const work = add(agent, 'details', 'chat-work') as HTMLDetailsElement;
      work.dataset.run = turn.run;
      work.open = this.work.get(turn.run) ?? live;
      work.dataset.shown = String(work.open);
      const summary = add(work, 'summary', '');
      summary.append(live ? add(null, 'span', 'chat-spinner') : chevron());
      add(summary, 'span', '', workText(turn));
      const steps = add(work, 'div', 'chat-steps');
      if (turn.omitted) add(steps, 'div', 'chat-note', `${turn.omitted} earlier ${turn.omitted === 1 ? 'step is' : 'steps are'} not shown.`);
      turn.steps.forEach((step, i) => steps.append(this.step(step, `${turn.run}:${(turn.omitted ?? 0) + i}`, live)));
    } else {
      const line = add(agent, 'div', 'chat-work');
      line.append(chevron());
      add(line, 'span', '', workText(turn));
    }
    agent.append(...detailsNodes(turn, this.permission(turn), this.details === turn.run));
    const last = turn.steps[turn.steps.length - 1];
    if (live && last) {
      const now = add(node, 'div', 'chat-now');
      add(now, 'span', 'chat-spinner');
      add(now, 'span', '', last.kind === 'tool' ? `${last.name} ${last.input ?? ''}` : last.text ?? '');
    }
    if (turn.result) {
      const text = add(node, 'div', turn.replyError ? 'chat-reply chat-reply-error markdown-body' : 'chat-reply markdown-body');
      text.innerHTML = renderMarkdown(turn.reply);
    }
    if (turn.problem) add(node, 'pre', 'chat-output', turn.problem);
    if (turn.denials?.length) {
      const note = add(node, 'div', 'chat-note chat-denied');
      add(note, 'strong', '', 'Denied without a prompt: ');
      add(note, 'span', '', turn.denials.join(', '));
      if (latest && this.host.changeable()) {
        const change = add(note, 'button', 'link-button', 'Change permissions');
        change.dataset.action = 'change';
      }
    }
    if (!live && !turn.result) add(node, 'div', 'chat-note chat-stopped', turn.status === 'stopped' ? 'Stopped.' : `Ended without a result (${turn.status}).`);
    return node;
  }

  // A tool step is a row that opens its output. A running call shows a spinner and its
  // time so far.
  private step(step: ChatStep, key: string, live: boolean): HTMLElement {
    if (step.kind !== 'tool') {
      const node = add(null, 'div', `chat-step chat-step-${step.kind}`);
      add(node, 'span', 'chat-step-mark', step.kind === 'thinking' ? '✻' : '›');
      add(node, 'span', 'chat-step-text', step.text ?? '');
      return node;
    }
    const node = add(null, step.done ? 'details' : 'div', 'chat-step chat-step-tool');
    const row = add(node, step.done ? 'summary' : 'div', 'chat-step-row');
    const mark = add(row, 'span', step.error ? 'chat-step-mark chat-step-error' : 'chat-step-mark');
    if (step.done) mark.textContent = step.error ? '⊘' : '✓';
    else if (live) add(mark, 'span', 'chat-spinner');
    else mark.textContent = '…';
    add(row, 'strong', 'chat-step-name', step.name ?? '');
    add(row, 'code', 'chat-step-input', step.input ?? '');
    const time = live || step.done ? callTime(step, Date.now()) : null;
    const cell = add(row, 'span', time?.long ? 'chat-time chat-time-long' : 'chat-time', time?.text ?? '');
    if (step.done) {
      row.append(chevron());
      node.dataset.step = key;
      (node as HTMLDetailsElement).open = this.outputs.has(key);
      add(node, 'pre', 'chat-step-output', step.output || '(empty)');
    } else {
      if (time) {
        cell.classList.add('chat-time-running');
        cell.dataset.since = step.started ?? '';
      }
      add(row, 'span', '');
    }
    return node;
  }
}

// ChatPages joins the pages of chat-turns into one list of turns in start order. turns
// has no gap, and more tells that turns exist before the first of them.
export class ChatPages {
  turns: ChatTurn[] = [];
  more = false;

  // Apply the latest page. The turns before it stay when they reach it. After a gap, the
  // list starts again with the page.
  latest(page: ChatTurns): void {
    const first = page.turns[0];
    const kept = first ? this.turns.filter(turn => turn.number < first.number) : [];
    if (!first || (kept.length && kept[kept.length - 1]!.number !== first.number - 1)) {
      this.turns = page.turns;
      this.more = page.more;
      return;
    }
    if (!kept.length) this.more = page.more;
    this.turns = [...kept, ...page.turns];
  }

  // Apply a page of the turns before the turn with the number before. A page that does
  // not end just before the first turn of the list is out of date.
  earlier(page: ChatTurns, before: number): void {
    const last = page.turns[page.turns.length - 1];
    if (this.turns[0]?.number !== before || (last && last.number !== before - 1)) return;
    this.turns = [...page.turns, ...this.turns];
    this.more = page.more;
  }
}

// messageNode shows the message of a turn. prompt is the handoff prompt of the session,
// and a message that starts with it shows it as a block. A message without a receipt of
// its delivery gets the badge of the Messages view.
export function messageNode(message: SentMessage, prompt: string): HTMLElement {
  const node = add(null, 'div', 'chat-user');
  if (!message.confirmed) {
    const state = add(node, 'span', 'badge unconfirmed', 'Not confirmed');
    state.title = 'bbflow did not get a receipt for this message. Check the terminal output.';
  }
  let text = message.text;
  if (prompt && text.startsWith(prompt)) {
    const block = add(node, 'details', 'chat-handoff');
    add(block, 'summary', '', 'Handoff prompt');
    add(block, 'div', '', prompt);
    text = text.slice(prompt.length).replace(/^\n+/, '');
  }
  if (text) add(node, 'div', '', text);
  for (const file of message.attachments) add(node, 'div', 'chat-file', file.name);
  return node;
}

function add(parent: HTMLElement | null, tag: string, className: string, text?: string): HTMLElement {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  parent?.append(node);
  return node;
}

function seconds(ms: number): string {
  const total = Math.round(ms / 1000);
  return total < 60 ? `${total} s` : `${Math.floor(total / 60)} min ${total % 60} s`;
}

// workChoice keeps the open state that the user gave the steps of a run. A render puts
// the state that it sets in data-shown, so that the toggle of a render is no choice.
export function workChoice(choices: Map<string, boolean>, details: { open: boolean; dataset: DOMStringMap }): void {
  const run = details.dataset.run;
  if (!run || String(details.open) === details.dataset.shown) return;
  choices.set(run, details.open);
  details.dataset.shown = String(details.open);
}

// workText summarizes the steps of a turn. A turn without steps has only its time.
export function workText(turn: ChatTurn): string {
  const tools = turn.steps.filter(step => step.kind === 'tool');
  const names = [...new Set(tools.map(step => step.name))].join(', ');
  if (turn.ended && !turn.steps.length) return turn.durationMs ? `Worked for ${seconds(turn.durationMs)}` : '';
  const lead = turn.ended ? (turn.durationMs ? `Worked for ${seconds(turn.durationMs)}` : 'Steps') : 'Working';
  return tools.length ? `${lead} · ${tools.length} tool ${tools.length === 1 ? 'call' : 'calls'}: ${names}` : lead;
}

// A tool call of at least this time is long, and its time stands out.
const longCall = 5000;

// callTime gives the time of a tool call: the duration that the CLI reported, or else the
// time from its start to its end, or to now while it runs. A running call counts in whole
// seconds. It is null without a start time. The time of a running call uses the clock of
// the device.
export function callTime(step: ChatStep, now: number): { text: string; long: boolean } | null {
  const start = Date.parse(step.started ?? ''), end = step.ended ? Date.parse(step.ended) : now;
  if (Number.isNaN(start) || Number.isNaN(end)) return null;
  const ms = step.ended && step.durationMs ? step.durationMs : Math.max(0, end - start);
  let text = `${(ms / 1000).toFixed(1)} s`;
  if (!step.ended) text = seconds(Math.floor(ms / 1000) * 1000);
  else if (ms >= 10000) text = seconds(ms);
  else if (ms < 100) text = '<0.1 s';
  return { text, long: ms >= longCall };
}

// runningTime shows the time of a running tool call in its cell, which has the start time
// in data-since.
export function runningTime(cell: HTMLElement, now: number): void {
  const time = callTime({ kind: 'tool', started: cell.dataset.since ?? '' }, now);
  cell.textContent = time?.text ?? '';
  cell.classList.toggle('chat-time-long', !!time?.long);
}

// switchNode marks the change of tool before a turn: a turn with another tool starts a
// new native session. It is null for the first turn and for a turn with the same tool.
export function switchNode(previous: ChatTurn | undefined, turn: ChatTurn, prompt: string): HTMLElement | null {
  if (!previous || (previous.toolId || previous.tool) === (turn.toolId || turn.tool)) return null;
  const node = add(null, 'div', 'chat-switch');
  const label = add(node, 'span', '');
  label.append(toolBadge(turn.tool, turn.toolType || turn.tool));
  add(label, 'strong', '', turn.tool);
  add(label, 'span', '', prompt && turn.message?.text.startsWith(prompt) ? '· new session with the handoff prompt' : '· new session');
  return node;
}

const infoIcon = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.25"/><path d="M8 7.6v3.6"/><circle class="dot" cx="8" cy="4.85" r=".85"/></svg>';

// detailsNodes gives the details button of a turn and the list that it shows: the tool,
// the model, the thinking effort, the permissions, and the time.
export function detailsNodes(turn: ChatTurn, permission: string, open: boolean): HTMLElement[] {
  const all: [string, string | undefined][] = [['Tool', turn.tool], ['Model', turn.choices?.model], ['Thinking effort', turn.choices?.effort], ['Permissions', permission], ['Time', turn.durationMs ? seconds(turn.durationMs) : '']];
  const rows = all.filter((row): row is [string, string] => !!row[1]);
  if (!rows.length) return [];
  const button = add(null, 'button', 'chat-info');
  button.setAttribute('type', 'button');
  button.setAttribute('aria-label', 'Details');
  button.setAttribute('aria-expanded', String(open));
  button.dataset.action = 'details';
  button.dataset.run = turn.run;
  button.dataset.tip = rows.map(row => row[1]).join(' · ');
  button.innerHTML = infoIcon;
  const list = add(null, 'dl', 'chat-details');
  list.hidden = !open;
  for (const [name, value] of rows) {
    add(list, 'dt', '', name);
    add(list, 'dd', '', value);
  }
  return [button, list];
}

const chevronIcon = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 3.5L10.5 8 6 12.5"/></svg>';

function chevron(): HTMLElement {
  const node = add(null, 'span', 'chat-chevron');
  node.innerHTML = chevronIcon;
  return node;
}
