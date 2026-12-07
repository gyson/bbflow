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

  constructor(prefix: string, private readonly host: { apply(profile: Profile): void; manage(tool: Tool): void }) {
    this.row = element(`${prefix}-profiles`, HTMLElement);
    this.chips = element(`${prefix}-profile-chips`, HTMLElement);
  }

  // show renders the row for tool with the choices of the view. disabled turns the buttons
  // off, as for the other fields of the view.
  show(tool: Tool | undefined, choices: ProfileChoices, disabled = false): void {
    this.row.hidden = !tool || !hasProfiles(tool);
    if (!tool || this.row.hidden) {
      this.chips.replaceChildren();
      return;
    }
    const plugin = getPlugin(tool.type);
    const selected = matchingProfile(tool.profiles, choices);
    const buttons = tool.profiles.map(profile => {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'profile-chip';
      button.textContent = profile.name;
      button.title = profileSummary(plugin, profile);
      button.setAttribute('aria-pressed', String(profile === selected));
      button.disabled = disabled;
      button.onclick = () => this.host.apply(profile);
      return button;
    });
    const manage = document.createElement('button');
    manage.type = 'button';
    manage.className = 'link-button profile-manage';
    manage.textContent = 'Manage…';
    manage.setAttribute('aria-label', `Manage the profiles of ${tool.name}`);
    manage.disabled = disabled;
    manage.onclick = () => this.host.manage(tool);
    this.chips.replaceChildren(...buttons, manage);
  }
}
