import { element } from './dom.js';
import { profileSummary } from './model-choice.js';
import { getPlugin, hasModels, hasPermissions } from './plugins.js';
import { isPluginTool } from './protocol.js';
import type { Profile, Tool } from './protocol.js';
import { matchingProfile } from './settings-model.js';
import type { ProfileChoices } from './settings-model.js';

// hasProfiles tells if a tool can have profiles: a plugin tool whose plugin has models or
// permission modes. Shell, a custom tool, and a plugin without these options have none.
export function hasProfiles(tool: Pick<Tool, 'origin' | 'type'> | undefined): boolean {
  const plugin = tool && isPluginTool(tool) ? getPlugin(tool.type) : undefined;
  return hasModels(plugin) || hasPermissions(plugin);
}

// ProfileRow is the Profile row of a draft and of Continue in new terminal. It shows the
// profiles of the selected tool, then Manage…, which opens Settings at the profiles of
// the tool. A profile is selected when the choices of the view match it, so a change in a
// menu can leave no profile selected. A click on a profile applies its choices. The row
// shows for each tool that can have profiles, also without profiles, so that Manage… is
// always there.
export class ProfileRow {
  private readonly row: HTMLElement;
  private readonly chips: HTMLElement;
  // The content of the last render.
  private content = '';

  constructor(prefix: string, private readonly host: { apply(profile: Profile): void; manage(tool: Tool): void }) {
    this.row = element(`${prefix}-profiles`, HTMLElement);
    this.chips = element(`${prefix}-profile-chips`, HTMLElement);
  }

  // show renders the row for tool with the choices of the view. disabled turns the buttons
  // off, as for the other fields of the view. A refresh with the same content changes
  // nothing, and a new render keeps the focus on the button of the same profile.
  show(tool: Tool | undefined, choices: ProfileChoices, disabled = false): void {
    const visible = !!tool && hasProfiles(tool);
    this.row.hidden = !visible;
    if (!tool || !visible) {
      this.chips.replaceChildren();
      this.content = '';
      return;
    }
    const plugin = getPlugin(tool.type);
    const selected = matchingProfile(tool.profiles, choices);
    const content = JSON.stringify([tool.id, tool.name, tool.profiles.map(profile => [profile.id, profile.name, profileSummary(plugin, profile)]), selected?.id, disabled]);
    if (content === this.content) return;
    this.content = content;
    const active = document.activeElement;
    const focused = active && this.chips.contains(active) ? active.getAttribute('data-profile') : null;
    const button = (key: string, text: string, click: () => void) => {
      const item = document.createElement('button');
      item.type = 'button';
      item.textContent = text;
      item.setAttribute('data-profile', key);
      item.disabled = disabled;
      item.onclick = click;
      return item;
    };
    const chips = tool.profiles.map(profile => {
      const chip = button(profile.id, profile.name, () => this.host.apply(profile));
      chip.className = 'profile-chip';
      chip.title = profileSummary(plugin, profile);
      chip.setAttribute('aria-pressed', String(profile === selected));
      return chip;
    });
    // A profile ID is never empty, so the empty key marks Manage….
    const manage = button('', 'Manage…', () => this.host.manage(tool));
    manage.className = 'link-button profile-manage';
    manage.setAttribute('aria-label', `Manage the profiles of ${tool.name}`);
    this.chips.replaceChildren(...chips, manage);
    if (focused !== null) [...chips, manage].find(item => item.getAttribute('data-profile') === focused)?.focus({ preventScroll: true });
  }
}
