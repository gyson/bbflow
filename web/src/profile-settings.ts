import { element, revealCard, showCommand } from './dom.js';
import { ModelPicker, profileSummary } from './model-choice.js';
import { currentPluginsRevision, getPlugin, onPluginsChanged, PreviewRequester } from './plugins.js';
import { hasProfiles } from './profile-row.js';
import { call, errorMessage } from './protocol.js';
import type { Profile, ServerInfo, Tool } from './protocol.js';
import { defaultProfileChange, noChoices, profileEdit, profileMove, profileProblem, profileRemoval, sameTools } from './settings-model.js';
import type { SettingsChange, SettingsSaves } from './settings-model.js';
import { sortedBuiltins } from './tool-menu.js';

interface Host {
  saves: SettingsSaves;
  server(): ServerInfo | null;
  send: typeof call;
  // The number of times that the user left Settings. A reply after a close has no entry
  // in the view any more, so its error goes to a toast.
  visits(): number;
  hidden(): boolean;
  report(title: string, detail: string): void;
  // status shows the status of Settings again after an edit.
  status(): void;
}

// The Profiles card of Settings shows one group for each tool that can have profiles,
// sorted by name as in the Tools table. Each group has the Default profile menu of its
// tool, its profiles in the order of the Profile row of a draft, and Add profile. One
// editor dialog adds a profile or edits a saved profile. The fields save only with the
// button of the dialog. A removal asks first, because it has no undo. This card is the
// only place that changes profiles. Drafts and new terminals only select them.
export class ProfileSettings {
  private readonly card = element('settings-profiles', HTMLElement);
  private readonly heading = element('settings-profiles-title', HTMLElement);
  private readonly groups = element('settings-profile-groups', HTMLElement);
  private readonly error = element('profile-error', HTMLElement);
  private readonly dialog = element('profile-editor-dialog', HTMLDialogElement);
  private readonly editor = element('profile-editor', HTMLFormElement);
  private readonly title = element('profile-editor-title', HTMLElement);
  private readonly name = element('profile-name', HTMLInputElement);
  private readonly command = element('profile-command', HTMLElement);
  private readonly editorError = element('profile-editor-error', HTMLElement);
  private readonly submit = element('profile-submit', HTMLButtonElement);
  private readonly cancel = element('profile-cancel', HTMLButtonElement);
  private readonly closeButton = element('profile-close', HTMLButtonElement);
  private readonly removeDialog = element('profile-remove-dialog', HTMLDialogElement);
  private readonly removeForm = element('profile-remove-form', HTMLFormElement);
  private readonly removeSummary = element('profile-remove-summary', HTMLElement);
  private readonly removeCancel = element('cancel-profile-remove', HTMLButtonElement);
  private readonly models: ModelPicker;
  private readonly previewReq: PreviewRequester;
  private rendered: Tool[] | null = null;
  // The plugins revision and the highlighted group of the last render. The groups depend
  // on the descriptors.
  private renderedPlugins = -1;
  private renderedFocus = '';
  // The editor holds a new profile of tool, or an edit of profile.
  private editing: { tool: Tool; profile: Profile | null } | null = null;
  // The ID of the new profile of the editor. It stays for each attempt of the same entry.
  private newId = '';
  private removing: { tool: Tool; profile: Profile } | null = null;
  // The group that Manage… of a draft or of a new terminal opened.
  private focused = '';
  private busy = false;

  constructor(private readonly host: Host) {
    this.models = new ModelPicker('profile', { server: () => this.host.server(), changed: () => this.editorChanged(), send: this.host.send, launch: true, hidden: () => !this.editorOpen() });
    this.previewReq = new PreviewRequester(this.host.send);
    this.cancel.onclick = this.closeButton.onclick = () => this.closeEditor();
    this.name.oninput = () => this.host.status();
    this.editor.onsubmit = event => { event.preventDefault(); this.save(); };
    // Escape is Cancel. The dialog stays open while a save runs.
    this.dialog.oncancel = event => {
      event.preventDefault();
      if (!this.busy) this.closeEditor();
    };
    this.removeCancel.onclick = () => this.removeDialog.close();
    this.removeForm.onsubmit = event => { event.preventDefault(); this.remove(); };
    // A plugin change can add or remove a group, for example after an install. The open
    // editor shows the command of the new plugin.
    onPluginsChanged(() => {
      if (this.rendered) this.render();
      if (this.editing) this.editorChanged();
    });
  }

  // The tools of the groups. A tool that is off keeps its group, so its profiles stay
  // for the time that it is on again. A tool whose plugin lost its options keeps its group
  // while it has profiles, so that the user can remove them.
  private get tools(): Tool[] {
    return sortedBuiltins((this.host.saves.saved?.tools ?? []).filter(tool => hasProfiles(tool) || tool.profiles.length > 0 || tool.defaultProfile));
  }

  private tool(id: string): Tool | undefined {
    return this.host.saves.saved?.tools.find(tool => tool.id === id);
  }

  editorOpen(): boolean { return !!this.editing; }

  // The entries that are not saved, by the names that the status of Settings shows.
  unsaved(): string[] {
    const entry = this.editing;
    if (!entry) return [];
    const { model, effort, permission } = this.models.options;
    const original = entry.profile ?? { name: '', ...noChoices };
    const edited = this.name.value.trim() !== original.name || model !== original.model || effort !== original.effort || permission !== original.permission;
    if (!edited) return [];
    return [entry.profile ? `Edit of ${entry.profile.name}` : `New profile for ${entry.tool.name}`];
  }

  // reveal scrolls to the group of a tool and moves the focus to its heading. Without a
  // group, it shows the card. Manage… of a draft and of a new terminal opens Settings
  // here.
  reveal(toolId: string): void {
    this.focused = toolId;
    this.render(true);
    const group = document.getElementById(groupId(toolId));
    const heading = document.getElementById(headingId(toolId));
    if (group && heading) revealCard(group, heading);
    else revealCard(this.card, this.heading);
  }

  // close discards the entries of the card when the user leaves Settings. A running save
  // continues.
  close(): void {
    this.removing = null;
    this.focused = '';
    if (this.removeDialog.open) this.removeDialog.close();
    if (this.editing) this.discardEditor();
    this.error.hidden = true;
  }

  // render shows the saved profiles. Without force, it changes nothing when the tools, the
  // plugins, and the highlighted group are the same as at the last render.
  render(force = false): void {
    const saved = this.host.saves.saved?.tools ?? [];
    if (!force && this.rendered && sameTools(saved, this.rendered) && this.renderedPlugins === currentPluginsRevision() && this.renderedFocus === this.focused) return;
    this.rendered = saved;
    this.renderedPlugins = currentPluginsRevision();
    this.renderedFocus = this.focused;
    // The buttons wait while a dialog is open or a change saves.
    const locked = this.busy || this.editorOpen();
    const active = document.activeElement;
    const focusedId = (active instanceof HTMLButtonElement || active instanceof HTMLSelectElement) && this.groups.contains(active) ? active.id : '';
    this.groups.replaceChildren(...this.tools.map(tool => this.group(tool, locked)));
    if (focusedId) document.getElementById(focusedId)?.focus({ preventScroll: true });
  }

  private group(tool: Tool, locked: boolean): HTMLElement {
    const plugin = getPlugin(tool.type);
    const section = document.createElement('section');
    section.className = tool.id === this.focused ? 'prompt-group profile-group focus' : 'prompt-group profile-group';
    section.id = groupId(tool.id);
    const head = document.createElement('div');
    head.className = 'prompt-group-head';
    const name = document.createElement('h4');
    name.id = headingId(tool.id);
    name.tabIndex = -1;
    name.textContent = tool.name;
    // The default profile of the tool. New drafts start with it, and new terminals of
    // another tool than the latest terminal. CLI defaults adds no option.
    const label = document.createElement('label');
    label.className = 'profile-default';
    label.textContent = 'Default profile';
    const select = document.createElement('select');
    select.id = `profile-default-${tool.id}`;
    select.append(new Option('CLI defaults', ''), ...tool.profiles.map(profile => new Option(profile.name, profile.id)));
    select.value = tool.defaultProfile;
    select.disabled = locked;
    select.onchange = () => void this.change(tool.id, defaultProfileChange(tool.id, select.value), `The default profile of “${tool.name}” did not save.`);
    label.append(select);
    head.append(name, label);
    section.append(head);
    const button = (id: string, text: string, ariaLabel: string, click: () => void, disabled = false) => {
      const item = document.createElement('button');
      item.type = 'button';
      item.id = id;
      item.textContent = text;
      item.setAttribute('aria-label', ariaLabel);
      item.disabled = locked || disabled;
      item.onclick = click;
      return item;
    };
    tool.profiles.forEach((profile, index) => {
      const row = document.createElement('div');
      row.className = this.editing?.profile?.id === profile.id && this.editing.tool.id === tool.id ? 'prompt-row editing' : 'prompt-row';
      const rowName = document.createElement('div');
      rowName.className = 'prompt-row-name';
      rowName.textContent = profile.name;
      const summary = document.createElement('div');
      summary.className = 'prompt-row-text';
      summary.textContent = profileSummary(plugin, profile);
      const actions = document.createElement('div');
      actions.className = 'prompt-actions';
      const key = `${tool.id}-${profile.id}`;
      actions.append(
        button(`profile-edit-${key}`, 'Edit', `Edit ${profile.name}`, () => this.openEditor(tool, profile)),
        button(`profile-move-up-${key}`, '↑', `Move up ${profile.name}`, () => this.move(tool, profile, -1), index === 0),
        button(`profile-move-down-${key}`, '↓', `Move down ${profile.name}`, () => this.move(tool, profile, 1), index === tool.profiles.length - 1),
        button(`profile-remove-${key}`, 'Remove', `Remove ${profile.name}`, () => this.confirmRemove(tool, profile)),
      );
      row.append(rowName, summary, actions);
      section.append(row);
    });
    if (hasProfiles(tool)) {
      const add = button(addId(tool.id), '＋ Add profile', `Add a profile to ${tool.name}`, () => this.openEditor(tool, null));
      add.className = 'prompt-add-row';
      section.append(add);
    }
    return section;
  }

  // openEditor shows the editor with a saved profile of a tool, or empty for a new
  // profile.
  private openEditor(tool: Tool, original: Profile | null): void {
    if (!this.host.saves.saved || this.editorOpen() || this.busy) return;
    this.editing = { tool, profile: original };
    if (!original) this.newId = '';
    this.title.textContent = original ? `Edit of ${original.name}` : `New profile for ${tool.name}`;
    this.submit.textContent = original ? 'Save' : 'Add profile';
    this.name.value = original?.name ?? '';
    const choices = original ?? noChoices;
    this.models.set(tool.type, choices.model, choices.effort, choices.permission);
    this.editorError.hidden = true;
    this.error.hidden = true;
    if (!this.dialog.open) this.dialog.showModal();
    this.render(true);
    this.editorChanged();
    this.name.focus({ preventScroll: true });
  }

  // editorChanged shows the command that new sessions with the profile submit. The
  // server builds it with the CLI path of the tool.
  private editorChanged(): void {
    const entry = this.editing;
    if (!entry) return;
    showCommand(this.command, entry.tool.command);
    this.previewReq.request(
      this.host.server(),
      { toolType: entry.tool.type, path: entry.tool.path, ...this.models.options },
      preview => {
        if (preview.command) showCommand(this.command, preview.command);
        if (preview.error) {
          this.editorError.textContent = preview.error;
          this.editorError.hidden = false;
        } else if (!this.busy) {
          this.editorError.hidden = true;
        }
      },
    );
    this.host.status();
  }

  // discardEditor hides the editor and forgets its entry.
  private discardEditor(): void {
    this.editing = null;
    this.newId = '';
    this.previewReq.cancel();
    if (this.dialog.open) this.dialog.close();
    this.editorError.hidden = true;
    this.render(true);
  }

  // closeEditor hides the editor and moves the focus to Edit of the profile, or to Add
  // profile of its tool.
  private closeEditor(profileId = this.editing?.profile?.id): void {
    const toolId = this.editing?.tool.id ?? '';
    this.discardEditor();
    this.host.status();
    const edit = profileId ? document.getElementById(`profile-edit-${toolId}-${profileId}`) : null;
    (edit ?? document.getElementById(addId(toolId)) ?? this.heading).focus({ preventScroll: true });
  }

  private save(): void {
    const entry = this.editing;
    if (!this.host.saves.saved || this.busy || !entry) return;
    const original = entry.profile;
    const name = this.name.value.trim();
    const id = original?.id ?? (this.newId ||= crypto.randomUUID());
    // This check gives the error without a request. The change checks the name again
    // against the latest settings, which can have a profile from another view.
    const problem = profileProblem(this.tool(entry.tool.id)?.profiles ?? [], name, id);
    if (problem) {
      this.editorError.textContent = problem;
      this.editorError.hidden = false;
      this.name.focus();
      return;
    }
    const failure = original ? `The edit of “${original.name}” did not save.` : `The new profile “${name}” did not save.`;
    void this.change(entry.tool.id, profileEdit(entry.tool.id, { id, name, ...this.models.options }, original ?? undefined), failure, this.editorError, () => this.closeEditor(id));
  }

  private confirmRemove(tool: Tool, profile: Profile): void {
    if (this.busy) return;
    this.removing = { tool, profile };
    this.error.hidden = true;
    const fallback = tool.defaultProfile === profile.id ? ` New ${tool.name} sessions then start with the CLI defaults.` : '';
    this.removeSummary.textContent = `“${profile.name}” leaves the Profile row of ${tool.name}. Drafts and terminals keep their choices.${fallback} A removal has no undo.`;
    this.removeDialog.showModal();
  }

  private remove(): void {
    const removal = this.removing;
    this.removing = null;
    this.removeDialog.close();
    if (removal) void this.change(removal.tool.id, profileRemoval(removal.tool.id, removal.profile.id), `The removal of “${removal.profile.name}” did not save.`);
  }

  private move(tool: Tool, profile: Profile, offset: number): void {
    void this.change(tool.id, profileMove(tool.id, profile.id, offset), `The move of “${profile.name}” did not save.`);
  }

  private setBusy(busy: boolean): void {
    this.busy = busy;
    for (const control of [this.name, this.submit, this.cancel, this.closeButton]) control.disabled = busy;
    this.models.disabled = busy;
  }

  // Save a change of the profiles of a tool. failure names the action for the error
  // toast. The toast shows when the user left Settings before the reply. Otherwise the
  // error shows in error.
  private async change(toolId: string, change: SettingsChange, failure: string, error = this.error, done?: () => void): Promise<void> {
    if (this.busy) return;
    const visit = this.host.visits();
    const focused = document.activeElement;
    this.setBusy(true);
    error.hidden = true;
    this.render(true);
    let saved = false;
    try {
      await this.host.saves.enqueue(() => this.host.saves.save(change));
      saved = true;
    } catch (cause) {
      if (visit !== this.host.visits()) this.host.report(failure, errorMessage(cause));
      else {
        error.textContent = errorMessage(cause);
        error.hidden = false;
      }
    } finally {
      this.setBusy(false);
      this.render(true);
      if (saved && done && visit === this.host.visits()) done();
      else if ((focused instanceof HTMLButtonElement || focused instanceof HTMLSelectElement) && document.activeElement === document.body && !this.host.hidden()) this.restoreFocus(focused.id, toolId);
    }
  }

  // restoreFocus moves the focus back to the control of the change. After a removal, it
  // moves the focus to Add profile of the tool.
  private restoreFocus(controlId: string, toolId: string): void {
    const control = document.getElementById(controlId);
    if ((control instanceof HTMLButtonElement || control instanceof HTMLSelectElement) && !control.disabled) {
      control.focus();
      return;
    }
    document.getElementById(addId(toolId))?.focus();
  }
}

const groupId = (toolId: string) => `profile-group-${toolId}`;
const headingId = (toolId: string) => `profile-group-title-${toolId}`;
const addId = (toolId: string) => `profile-add-${toolId}`;
