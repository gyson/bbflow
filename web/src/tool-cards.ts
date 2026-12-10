import { profileSummary } from './model-choice.js';
import { getPlugin } from './plugins.js';
import { hasProfiles } from './profile-row.js';
import type { Tool } from './protocol.js';
import type { ProfileChoices } from './settings-model.js';

// A card of the tool cards. The empty ID is Shell. type is the plugin type, or empty for
// Shell. A disabled card is a tool that a draft keeps after the tool was turned off.
export interface ToolCardChoice { id: string; name: string; type: string; tool?: Tool | undefined; disabled?: boolean }

// The built-in agent tools have colors of their own. Another plugin gets one of the
// other colors.
const builtinColors: Record<string, string> = { agy: '#4f7bd9', claude: '#c96f45', codex: '#3f9b7a', pi: '#b0913a' };
const badgeColors = ['#7a6fb0', '#9a5f8f', '#3f8fb0', '#a0524d', '#5c8a3a', '#8a6d3b'];

// badgeColor gives the color of the badge of a tool. The color comes from the plugin
// type, so each view shows a tool in the same color.
export function badgeColor(type: string): string {
  if (!type) return '#666a70';
  const builtin = builtinColors[type];
  if (builtin) return builtin;
  let hash = 0;
  for (const char of type) hash = (hash * 31 + char.charCodeAt(0)) >>> 0;
  return badgeColors[hash % badgeColors.length] ?? '#666a70';
}

// toolBadge makes the badge of a tool: the first letter of its name, or $ for Shell.
export function toolBadge(name: string, type: string): HTMLElement {
  const badge = document.createElement('span');
  badge.className = 'tool-badge';
  badge.setAttribute('aria-hidden', 'true');
  badge.setAttribute('style', `--badge: ${badgeColor(type)}`);
  badge.textContent = type ? (name.trim()[0] ?? '?').toUpperCase() : '$';
  return badge;
}

// toolDetail is the second line of a card: the choices of the selected tool, or the
// default profile of another tool. Shell and a plugin without options have none.
export function toolDetail(tool: Tool | undefined, selected: boolean, choices: ProfileChoices): string {
  if (!tool || !hasProfiles(tool)) return 'No options';
  if (selected) return profileSummary(getPlugin(tool.type), choices);
  return tool.profiles.find(profile => profile.id === tool.defaultProfile)?.name ?? 'CLI defaults';
}

// ToolCards shows the tools of a draft or of the bar of a new terminal as cards. One
// click selects a tool. The view keeps its tool menu as the value, and a click selects
// the tool in that menu.
export class ToolCards {
  // The content of the last render.
  private content = '';

  constructor(private readonly root: HTMLElement, private readonly pick: (id: string) => void) {}

  // show renders the cards. selected is the ID of the selected tool, and choices are the
  // choices of its menus. disabled turns the cards off, as for the other fields. A
  // refresh with the same content changes nothing, and a new render keeps the focus on
  // the card of the same tool.
  show(cards: readonly ToolCardChoice[], selected: string, choices: ProfileChoices, disabled = false): void {
    const items = cards.map(card => ({ ...card, on: card.id === selected, detail: toolDetail(card.tool, card.id === selected, choices) }));
    const content = JSON.stringify([items.map(item => [item.id, item.name, item.type, item.disabled, item.on, item.detail]), disabled]);
    if (content === this.content) return;
    this.content = content;
    const active = document.activeElement;
    const focused = active && this.root.contains(active) ? active.getAttribute('data-tool') : null;
    const buttons = items.map(item => {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'tool-card';
      button.setAttribute('data-tool', item.id);
      button.setAttribute('aria-pressed', String(item.on));
      button.disabled = disabled || !!item.disabled;
      const name = document.createElement('strong');
      name.textContent = item.name;
      const detail = document.createElement('small');
      detail.textContent = item.detail;
      const text = document.createElement('span');
      text.className = 'tool-card-text';
      text.replaceChildren(name, detail);
      button.replaceChildren(toolBadge(item.name, item.type), text);
      button.onclick = () => { if (!item.on) this.pick(item.id); };
      return button;
    });
    this.root.replaceChildren(...buttons);
    if (focused !== null) buttons.find(button => button.getAttribute('data-tool') === focused)?.focus({ preventScroll: true });
  }
}
