import { renderMarkdown } from './markdown.js';
import { call, errorMessage } from './protocol.js';
import type { ChatStep, ChatTurn, ChatTurns, SentMessage, ServerInfo } from './protocol.js';

// The chat view shows the turns of a chat session: each sent message, the steps of the
// CLI, and its reply. The server derives the turns from the recorded output. A read gives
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
  // The runs whose steps the user opened.
  private readonly open = new Set<string>();

  constructor(private readonly root: HTMLElement, private readonly host: {
    server(): ServerInfo | null;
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
    });
    root.addEventListener('toggle', event => {
      const details = event.target;
      if (!(details instanceof HTMLDetailsElement) || !details.dataset.run) return;
      if (details.open) this.open.add(details.dataset.run);
      else this.open.delete(details.dataset.run);
    }, true);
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
    this.open.clear();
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
    if (page.turns.some(turn => !turn.ended)) this.timer = setTimeout(() => void this.refresh(), 1000);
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
      turns.forEach((turn, i) => list.append(...this.turn(turn, i === turns.length - 1)));
      this.root.replaceChildren(list);
      if (follow && atEnd && !this.target) requestAnimationFrame(() => { this.root.scrollTop = this.root.scrollHeight; });
    }
    this.reach();
  }

  private permission(turn: ChatTurn): string {
    const value = turn.choices?.permission ?? '';
    return value && (this.host.permission(turn.toolType ?? '', value) ?? value);
  }

  private turn(turn: ChatTurn, latest: boolean): HTMLElement[] {
    const nodes: HTMLElement[] = [];
    const live = !turn.ended;
    if (turn.message) nodes.push(messageNode(turn.message, this.host.handoff()));
    const reply = add(null, 'div', 'chat-assistant');
    nodes.push(reply);
    (nodes[0] ?? reply).dataset.turn = turn.run;
    if (turn.steps.length || live) {
      const work = add(reply, 'details', 'chat-work') as HTMLDetailsElement;
      work.dataset.run = turn.run;
      work.open = this.open.has(turn.run);
      const summary = add(work, 'summary', '');
      if (live) add(summary, 'span', 'chat-spinner');
      add(summary, 'span', '', workText(turn));
      const steps = add(work, 'div', 'chat-steps');
      if (turn.omitted) add(steps, 'div', 'chat-note', `${turn.omitted} earlier ${turn.omitted === 1 ? 'step is' : 'steps are'} not shown.`);
      for (const step of turn.steps) steps.append(stepNode(step));
      const last = turn.steps[turn.steps.length - 1];
      if (live && !work.open && last) {
        const now = add(reply, 'div', 'chat-now');
        add(now, 'span', 'chat-spinner');
        add(now, 'span', '', last.kind === 'tool' ? `${last.name} ${last.input ?? ''}` : last.text ?? '');
      }
    }
    if (turn.result) {
      const text = add(reply, 'div', turn.replyError ? 'chat-reply chat-reply-error markdown-body' : 'chat-reply markdown-body');
      text.innerHTML = renderMarkdown(turn.reply);
    }
    if (turn.problem) add(reply, 'pre', 'chat-output', turn.problem);
    if (turn.denials?.length) {
      const note = add(reply, 'div', 'chat-note chat-denied');
      add(note, 'strong', '', 'Denied without a prompt: ');
      add(note, 'span', '', turn.denials.join(', '));
      if (latest && this.host.changeable()) {
        const change = add(note, 'button', 'link-button', 'Change permissions');
        change.dataset.action = 'change';
      }
    }
    if (!live && !turn.result) add(reply, 'div', 'chat-note chat-stopped', turn.status === 'stopped' ? 'Stopped.' : `Ended without a result (${turn.status}).`);
    if (!live) {
      const meta = add(reply, 'div', 'chat-meta');
      const choices = turn.choices;
      const parts = [turn.tool, choices?.model, choices?.effort, this.permission(turn), turn.durationMs ? seconds(turn.durationMs) : ''];
      for (const part of parts) if (part) add(meta, 'span', '', part);
    }
    return nodes;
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
  return ms < 60000 ? `${Math.round(ms / 1000)} s` : `${Math.floor(ms / 60000)} min ${Math.round((ms % 60000) / 1000)} s`;
}

function workText(turn: ChatTurn): string {
  const tools = turn.steps.filter(step => step.kind === 'tool');
  const names = [...new Set(tools.map(step => step.name))].join(', ');
  const lead = turn.ended ? (turn.durationMs ? `Worked for ${seconds(turn.durationMs)}` : 'Steps') : 'Working';
  return tools.length ? `${lead} · ${tools.length} tool ${tools.length === 1 ? 'call' : 'calls'}: ${names}` : lead;
}

function stepNode(step: ChatStep): HTMLElement {
  const node = add(null, 'div', `chat-step chat-step-${step.kind}`);
  if (step.kind !== 'tool') {
    add(node, 'span', 'chat-step-mark', step.kind === 'thinking' ? '✻' : '›');
    add(node, 'span', 'chat-step-text', step.text ?? '');
    return node;
  }
  add(node, 'span', 'chat-step-mark', step.error ? '⊘' : step.done ? '✓' : '…');
  const what = add(node, 'span', 'chat-step-text');
  add(what, 'strong', '', step.name ?? '');
  if (step.input) add(what, 'code', '', step.input);
  if (step.done) {
    const output = add(node, 'details', 'chat-step-output');
    add(output, 'summary', '', step.error ? 'Error' : 'Output');
    add(output, 'pre', '', step.output || '(empty)');
  }
  return node;
}
