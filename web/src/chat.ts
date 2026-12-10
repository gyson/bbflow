import { renderMarkdown } from './markdown.js';
import { call, errorMessage } from './protocol.js';
import type { ChatStep, ChatTurn, ServerInfo } from './protocol.js';

// The chat view shows the turns of a chat session: each sent message, the steps of the
// CLI, and its reply. The server derives the turns from the recorded output. While a
// turn runs, the view reads the turns again each second.
export class ChatView {
  private session = '';
  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private shown = '';
  // The runs whose steps the user opened.
  private readonly open = new Set<string>();

  constructor(private readonly root: HTMLElement, private readonly host: {
    server(): ServerInfo | null;
    // Open the choices of the next message.
    change(): void;
    // The label of a permission mode of a tool, or undefined.
    permission(tool: string, value: string): string | undefined;
    // The handoff prompt of the session, or an empty string.
    handoff(): string;
  }) {
    root.addEventListener('click', event => {
      const target = event.target instanceof Element ? event.target.closest<HTMLElement>('[data-action]') : null;
      if (!target) return;
      if (target.dataset.action === 'change') this.host.change();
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
    let turns: ChatTurn[];
    try {
      turns = await call(server, { operation: 'chat-turns', session });
    } catch (error) {
      if (generation === this.generation) this.problem(errorMessage(error));
      return;
    }
    if (generation !== this.generation) return;
    this.render(turns);
    if (turns.some(turn => !turn.ended)) this.timer = setTimeout(() => void this.refresh(), 1000);
  }

  private problem(text: string): void {
    const note = document.createElement('p');
    note.className = 'chat-problem';
    note.textContent = `Cannot read the chat. ${text}`;
    this.root.replaceChildren(note);
    this.shown = '';
  }

  private render(turns: ChatTurn[]): void {
    const key = JSON.stringify([this.host.handoff(), turns]);
    if (key === this.shown) return;
    this.shown = key;
    const atEnd = this.root.scrollTop + this.root.clientHeight >= this.root.scrollHeight - 40;
    const list = document.createElement('div');
    list.className = 'chat-turns';
    turns.forEach((turn, i) => list.append(...this.turn(turn, i === turns.length - 1)));
    this.root.replaceChildren(list);
    if (atEnd) requestAnimationFrame(() => { this.root.scrollTop = this.root.scrollHeight; });
  }

  private turn(turn: ChatTurn, latest: boolean): HTMLElement[] {
    const nodes: HTMLElement[] = [];
    const live = !turn.ended;
    if (turn.message) {
      const message = add(null, 'div', 'chat-user');
      const prompt = this.host.handoff(), text = turn.message.text;
      if (prompt && text.startsWith(prompt)) {
        const block = add(message, 'details', 'chat-handoff');
        add(block, 'summary', '', 'Handoff prompt');
        add(block, 'div', '', prompt);
        const rest = text.slice(prompt.length).replace(/^\n+/, '');
        if (rest) add(message, 'div', '', rest);
      } else {
        message.textContent = text;
      }
      for (const file of turn.message.attachments) add(message, 'div', 'chat-file', file.name);
      nodes.push(message);
    }
    const reply = add(null, 'div', 'chat-assistant');
    nodes.push(reply);
    if (turn.steps.length || live) {
      const work = add(reply, 'details', 'chat-work') as HTMLDetailsElement;
      work.dataset.run = turn.run;
      work.open = this.open.has(turn.run);
      const summary = add(work, 'summary', '');
      if (live) add(summary, 'span', 'chat-spinner');
      add(summary, 'span', '', workText(turn));
      const steps = add(work, 'div', 'chat-steps');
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
      if (latest) {
        const change = add(note, 'button', 'link-button', 'Change permissions');
        change.dataset.action = 'change';
      }
    }
    if (!live && !turn.result) add(reply, 'div', 'chat-note chat-stopped', turn.status === 'stopped' ? 'Stopped.' : `Ended without a result (${turn.status}).`);
    if (!live) {
      const meta = add(reply, 'div', 'chat-meta');
      const choices = turn.choices;
      const permission = choices?.permission ? this.host.permission(turn.toolId, choices.permission) ?? choices.permission : '';
      const parts = [turn.tool, choices?.model, choices?.effort, permission, turn.durationMs ? seconds(turn.durationMs) : ''];
      for (const part of parts) if (part) add(meta, 'span', '', part);
    }
    return nodes;
  }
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
