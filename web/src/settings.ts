import { element, revealCard } from './dom.js';
import { ProfileSettings } from './profile-settings.js';
import { PromptSettings } from './prompt-settings.js';
import { compareNames, fillToolMenu, sortedBuiltins } from './tool-menu.js';
import { forgetModelLists, ModelPicker } from './model-choice.js';
import { allPlugins, applyPluginsRevision, getPlugin, loadPlugins, pathUsesDescription, PreviewRequester } from './plugins.js';
import { call, ConnectionError, errorMessage, isPluginTool } from './protocol.js';
import type { PluginCheck, PluginDescriptor, ServerInfo, Settings, TitleTool, Tool } from './protocol.js';
import { defaultLabels, defaultProfileChoices, duplicateName, duplicateNameError, failedTitleChange, FieldEdit, parsePort, portStatus, portText, remoteStatus, remoteValue, fallbackTool, sameTools, SettingsSaves, statusText, titleControls, toolEdit, toolRemoval, toolSwitch } from './settings-model.js';
import type { Defaults, RemoteKey, RemoteValues, SettingsChange } from './settings-model.js';

// The categories of Settings. Each category shows its own cards.
export type SettingsCategory = 'general' | 'sessions' | 'prompts' | 'server';
const categories: readonly SettingsCategory[] = ['general', 'sessions', 'prompts', 'server'];

// An external plugin of the manifest editor or the Remove dialog.
interface PluginRef { id: string; name: string }

// The size limit of a manifest. The server checks it too.
const maxManifestBytes = 128 * 1024;

// supported names what a plugin supports, for the preview of a manifest.
function supported(plugin: PluginDescriptor): string {
  const names = [
    plugin.hasSession && 'sessions', plugin.hasTitle && 'automatic titles', plugin.models && 'models',
    plugin.permissions?.length && 'permissions', plugin.firstMessage && 'first message', plugin.hasUsage && 'usage',
  ].filter((name): name is string => typeof name === 'string');
  const text = names.join(', ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

// The helpers below make the parts of a row of the tool table.
function cell(row: HTMLTableRowElement, className: string, text = ''): HTMLTableCellElement {
  const td = document.createElement('td');
  td.className = className;
  td.textContent = text;
  row.append(td);
  return td;
}

function groupRow(name: string): HTMLTableRowElement {
  const row = document.createElement('tr');
  row.className = 'tool-group';
  cell(row, '', name).colSpan = 4;
  return row;
}

// chip adds a mark to the name of a tool.
function chip(name: HTMLElement, text: string, className = 'tool-chip'): void {
  const span = document.createElement('span');
  span.className = className;
  span.textContent = text;
  name.append(span);
}

// pluginID shows the ID of an external plugin below its name.
function pluginID(name: HTMLElement, id: string): void {
  const hint = document.createElement('div');
  hint.className = 'tool-plugin-id';
  hint.textContent = id;
  name.append(hint);
}

function code(text: string): HTMLElement {
  const element = document.createElement('code');
  element.textContent = text;
  return element;
}

// actionButton adds a button to the actions of a row. A quick button shows only for the
// row under the pointer or with the focus.
function actionButton(actions: HTMLElement, id: string, text: string, label: string, click: () => void, disabled: boolean, quick = false): void {
  const button = document.createElement('button');
  button.type = 'button';
  button.id = id;
  button.textContent = text;
  button.setAttribute('aria-label', label);
  if (quick) button.className = 'quick';
  button.disabled = disabled;
  button.onclick = click;
  actions.append(button);
}

const portRange = 'Enter a port from 1024 to 65535, or leave the field empty for an automatic port.';
const portNotSaved = 'The port did not save.';
const remoteNotSaved = 'Remote access did not save.';
const remoteFieldNotSaved = 'Remote access stays off, because a field did not save. Correct the field, or press Esc to restore its saved value. Then turn the switch on.';
const defaultNotSaved = 'A setting did not save.';
const titleToolNotSaved = 'Automatic titles did not save.';

// A field of remote access. It saves alone, as Port does, and it shows its own error.
// sending is the running save of the current text, so that Enter and the blur after it
// save the text once. Its result tells if the text saved. An input or a reset ends it,
// so that the next Enter or blur saves again.
interface RemoteField {
  key: RemoteKey;
  label: string;
  input: HTMLInputElement;
  error: HTMLElement;
  edit: FieldEdit<string>;
  sending: { text: string; saved: Promise<boolean> } | null;
}

export class SettingsView {
  private readonly panel = element('settings-view', HTMLElement);
  private readonly form = element('settings-form', HTMLFormElement);
  private readonly appearance = element('settings-appearance', HTMLSelectElement);
  private readonly tool = element('settings-tool', HTMLSelectElement);
  private readonly worktree = element('settings-worktree', HTMLInputElement);
  private readonly base = element('settings-base', HTMLInputElement);
  private readonly updateCheck = element('settings-update-check', HTMLInputElement);
  private readonly portForm = element('settings-port-form', HTMLFormElement);
  private readonly port = element('settings-port', HTMLInputElement);
  private readonly portError = element('settings-port-error', HTMLElement);
  private readonly portStatus = element('settings-port-status', HTMLElement);
  private readonly remoteSwitch = element('settings-remote-switch', HTMLButtonElement);
  private readonly remoteError = element('settings-remote-error', HTMLElement);
  private readonly remoteStatus = element('settings-remote-status', HTMLElement);
  private readonly error = element('settings-error', HTMLElement);
  private readonly status = element('settings-status', HTMLElement);
  private readonly scroll = element('settings-scroll', HTMLElement);
  private readonly categoryViews = categories.map(name => ({ name, button: element(`settings-cat-${name}`, HTMLButtonElement), pane: element(`settings-pane-${name}`, HTMLElement) }));
  private readonly defaultsCard = element('session-defaults', HTMLElement);
  private readonly defaultsHeading = element('session-defaults-title', HTMLElement);
  // One table has all tools: the session tools, the custom tools, and the title-only
  // plugins.
  private readonly tools = element('settings-tools', HTMLElement);
  // One editor dialog adds a tool or a plugin, edits a saved tool, or updates the
  // manifest of a plugin.
  private readonly toolAdd = element('tool-add', HTMLButtonElement);
  private readonly editorDialog = element('tool-editor-dialog', HTMLDialogElement);
  private readonly editor = element('tool-editor', HTMLFormElement);
  private readonly toolClose = element('tool-close', HTMLButtonElement);
  private readonly editorTitle = element('tool-editor-title', HTMLElement);
  // Add tool has a tab for a custom tool and a tab for a CLI plugin.
  private readonly toolTabs = element('tool-tabs', HTMLElement);
  private readonly tabCustom = element('tool-tab-custom', HTMLButtonElement);
  private readonly tabPlugin = element('tool-tab-plugin', HTMLButtonElement);
  // The editor of an external plugin tool can open the manifest or remove the plugin.
  private readonly toolPluginActions = element('tool-plugin-actions', HTMLElement);
  private readonly toolManifest = element('tool-manifest', HTMLButtonElement);
  private readonly toolPluginRemove = element('tool-plugin-remove', HTMLButtonElement);
  // The manifest editor. The server checks each manifest, and the preview shows what
  // it found.
  private readonly pluginEditor = element('plugin-editor', HTMLFormElement);
  private readonly pluginJSON = element('plugin-json', HTMLTextAreaElement);
  private readonly pluginOpen = element('plugin-open', HTMLButtonElement);
  private readonly pluginFile = element('plugin-file', HTMLInputElement);
  private readonly pluginPreview = element('plugin-preview', HTMLElement);
  private readonly pluginResetReason = element('plugin-reset-reason', HTMLElement);
  private readonly pluginResetField = element('plugin-reset-field', HTMLElement);
  private readonly pluginReset = element('plugin-reset', HTMLInputElement);
  // pluginResetFor is the reason of the reset that the checkbox applies to.
  private pluginResetFor = '';
  private readonly pluginEnableField = element('plugin-enable-field', HTMLElement);
  private readonly pluginEnable = element('plugin-enable', HTMLInputElement);
  private readonly pluginError = element('plugin-editor-error', HTMLElement);
  private readonly pluginCancel = element('plugin-cancel', HTMLButtonElement);
  private readonly pluginSubmit = element('plugin-submit', HTMLButtonElement);
  // The installed plugin of the manifest editor, or null for a new plugin.
  private manifestOf: PluginRef | null = null;
  // The text that the manifest editor showed at its start. Other text is an edit.
  private pluginText = '';
  // The reply of the last check of the manifest, and the parsed JSON that it checked.
  private pluginCheck: PluginCheck | null = null;
  private pluginManifest: unknown;
  private checkToken = 0;
  private checkTimer: ReturnType<typeof setTimeout> | undefined;
  private readonly toolName = element('tool-name', HTMLInputElement);
  private readonly toolCommand = element('tool-command', HTMLInputElement);
  private readonly toolCommandHelp = element('tool-command-help', HTMLElement);
  // The CLI path shows only for a built-in tool.
  private readonly toolPathField = element('tool-path-field', HTMLElement);
  private readonly toolPath = element('tool-path', HTMLInputElement);
  private readonly toolPathHelp = element('tool-path-help', HTMLElement);
  // How a session start delivers the first message. Only a built-in tool has the choice.
  private readonly toolFirstField = element('tool-first-message-field', HTMLElement);
  private readonly toolFirst = element('tool-first-message', HTMLSelectElement);
  // A built-in tool shows a note in place of its name, type, and command, which bbflow
  // keeps.
  private readonly toolBuiltinNote = element('tool-builtin-note', HTMLElement);
  private readonly toolIdentity = element('tool-identity', HTMLElement);
  private readonly toolCommandField = element('tool-command-field', HTMLElement);
  private readonly toolPreview = element('tool-preview', HTMLElement);
  private readonly toolSubmit = element('tool-submit', HTMLButtonElement);
  private readonly toolCancel = element('tool-cancel', HTMLButtonElement);
  private readonly editorError = element('tool-editor-error', HTMLElement);
  private readonly toolPreviewReq: PreviewRequester;
  private readonly titlePreviewReq: PreviewRequester;
  // adding reports that the editor holds a new custom tool.
  private adding = false;
  private readonly toolError = element('tool-error', HTMLElement);
  private readonly removeDialog = element('tool-remove-dialog', HTMLDialogElement);
  private readonly removeForm = element('tool-remove-form', HTMLFormElement);
  private readonly removeCancel = element('cancel-tool-remove', HTMLButtonElement);
  private readonly removeTitle = element('tool-remove-title', HTMLElement);
  private readonly removeSummary = element('tool-remove-summary', HTMLElement);
  private readonly removeDefault = element('tool-remove-default', HTMLElement);
  private readonly removeTitles = element('tool-remove-titles', HTMLElement);
  private readonly removeSubmit = element('tool-remove-submit', HTMLButtonElement);
  // The plugin of the open Remove dialog.
  private removingPlugin: PluginRef | null = null;
  private readonly titleTool = element('title-tool', HTMLSelectElement);
  // The controls of the title tool in the list. None shows none of them.
  private readonly titlePanel = element('title-panel', HTMLElement);
  private readonly titleNotes = element('title-notes', HTMLElement);
  private readonly titleNoteArguments = element('title-note-arguments', HTMLElement);
  private readonly titleCancel = element('title-cancel', HTMLButtonElement);
  private readonly titleSpinner = element('title-spinner', HTMLElement);
  private readonly titleBuiltin = element('title-builtin', HTMLElement);
  private readonly titleCommand = element('title-tool-command', HTMLElement);
  private readonly titlePreviewError = element('title-preview-error', HTMLElement);
  private readonly customForm = element('title-custom', HTMLFormElement);
  private readonly customCommand = element('title-custom-command', HTMLInputElement);
  private readonly customSave = element('title-custom-save', HTMLButtonElement);
  private readonly titleTest = element('title-test', HTMLButtonElement);
  private readonly titleModelSave = element('title-model-save', HTMLButtonElement);
  private readonly titleModels: ModelPicker;
  // The saved title tool, model, and effort that the model controls showed last. Other
  // values are an edit.
  private renderedTitle = '';
  // titlePending is a title tool of an agent CLI that the list shows but that is not
  // saved. Its model controls wait for Save and test, so the user can choose a model first.
  private titlePending: string | null = null;
  private readonly testResult = element('title-test-result', HTMLElement);
  private readonly testSample = element('title-test-sample', HTMLElement);
  private readonly testOutcome = element('title-test-outcome', HTMLElement);
  private readonly testDetail = element('title-test-detail', HTMLElement);

  private readonly saves: SettingsSaves;
  // The Prompts card. It saves through saves, as the tools do.
  private readonly prompts: PromptSettings;
  private readonly profiles: ProfileSettings;
  private renderedBase = '';
  private readonly portField = new FieldEdit(portText);
  private readonly remoteFields: RemoteField[] = [
    { key: 'remoteHost', label: 'Tailscale host name', input: element('settings-remote-host', HTMLInputElement), error: element('settings-remote-host-error', HTMLElement), edit: new FieldEdit((host: string) => host), sending: null },
    { key: 'remoteLogin', label: 'Tailscale login', input: element('settings-remote-login', HTMLInputElement), error: element('settings-remote-login-error', HTMLElement), edit: new FieldEdit((login: string) => login), sending: null },
  ];
  // switchBusy reports a running save of the switch of remote access. The switch then
  // takes no click.
  private switchBusy = false;
  // The title tools, their commands, and the sample message of a test come from the
  // server.
  private titleTools: TitleTool[] = [];
  private titleSample = '';
  // The number of the latest title test. A result shows only for the latest test.
  private titleRun = 0;
  // busy reports a running title test or title tool change.
  private busy = false;
  // The tool of a running title tool change. The list shows it until the change ends.
  private settingTool: string | null = null;
  // The tool of the shown test result. A result shows only under this tool.
  private testedTool = '';
  // customOpen reports that the list shows Custom, but Custom is not saved. The custom
  // command field then waits for a command, or keeps a command that failed its test.
  private customOpen = false;
  // The saved custom command that the field showed last. Other text is an edit.
  private renderedCustom = '';
  private editing: Tool | null = null;
  // The tool of the open Remove dialog.
  private removing: Tool | null = null;
  private newToolId = '';
  private toolBusy = false;
  private renderedTools: Tool[] | null = null;
  private renderedShellOff = false;
  // The agent types whose CLI the server found on PATH, or null before the check.
  private installed: Record<string, boolean> | null = null;

  // The number of times that the user left Settings. A request that started before the
  // latest close has no entry in the view any more, and no place for its error.
  private visits = 0;

  // report shows an error toast. It tells about an entry that did not save when the user
  // left Settings, because the view keeps no entry and no error of it. onSaved runs after
  // each change of the saved settings. send is the server call. A fixture replaces it to
  // control the time of each reply.
  constructor(private readonly server: () => ServerInfo | null, private readonly updateAppearance: () => void,
    private readonly report: (title: string, detail: string) => void, private readonly onSaved: (settings: Settings) => void,
    private readonly send: typeof call = call) {
    this.toolPreviewReq = new PreviewRequester(this.send);
    this.titlePreviewReq = new PreviewRequester(this.send);
    this.toolName.oninput = this.toolCommand.oninput = () => this.editorChanged();
    this.toolPath.oninput = () => this.editorChanged(150);
    this.toolFirst.onchange = () => this.editorChanged();
    this.toolAdd.onclick = () => this.openEditor(null);
    this.toolCancel.onclick = this.toolClose.onclick = this.pluginCancel.onclick = () => this.closeEditor();
    this.editor.onsubmit = event => { event.preventDefault(); this.saveTool(); };
    for (const view of this.categoryViews) {
      view.button.onclick = () => {
        this.showCategory(view.name);
        this.scroll.scrollTop = 0;
      };
    }
    this.tabCustom.onclick = () => this.selectTab(false);
    this.tabPlugin.onclick = () => this.selectTab(true);
    this.toolManifest.onclick = () => {
      if (this.editing) this.openManifest(this.editing.type);
    };
    this.toolPluginRemove.onclick = () => {
      if (this.editing) this.confirmRemovePlugin(this.editing.type);
    };
    this.pluginJSON.oninput = () => this.checkManifest(300);
    this.pluginOpen.onclick = () => this.pluginFile.click();
    this.pluginFile.onchange = () => void this.readManifestFile();
    this.pluginReset.onchange = () => this.showPluginCheck();
    this.pluginEditor.onsubmit = event => { event.preventDefault(); void this.addPlugin(); };
    // Escape is Cancel. The dialog stays open while a save runs.
    this.editorDialog.oncancel = event => {
      event.preventDefault();
      if (!this.toolBusy) this.closeEditor();
    };
    const connected = (): ServerInfo => {
      const server = this.server();
      if (!server) throw new Error('Settings are unavailable.');
      return server;
    };
    this.saves = new SettingsSaves({
      save: settings => this.send(connected(), { operation: 'settings-save', settings }),
      get: () => this.send(connected(), { operation: 'settings-get' }),
      conflict: error => error instanceof ConnectionError && error.fromServer,
    }, () => {
      this.render();
      if (this.saves.saved) this.onSaved(this.saves.saved);
    }, () => this.showStatus());
    this.prompts = new PromptSettings({
      saves: this.saves,
      visits: () => this.visits,
      hidden: () => !!this.panel.hidden,
      report: (title, detail) => this.report(title, detail),
      status: () => this.showStatus(),
    });
    this.profiles = new ProfileSettings({
      saves: this.saves,
      server: () => this.server(),
      send: this.send,
      visits: () => this.visits,
      hidden: () => !!this.panel.hidden,
      report: (title, detail) => this.report(title, detail),
      status: () => this.showStatus(),
    });
    this.appearance.onchange = () => {
      this.applyAppearance(this.appearance.value);
      this.saveDefault('appearance', this.appearance.value);
    };
    this.tool.onchange = () => this.saveDefault('defaultTool', this.tool.value);
    this.worktree.onchange = () => this.saveDefault('worktree', this.worktree.checked);
    this.updateCheck.onchange = () => this.saveDefault('updateCheck', this.updateCheck.checked);
    this.base.onchange = () => this.saveBase();
    this.base.oninput = () => this.showStatus();
    // Escape restores the saved value of a text field that saves on blur.
    this.base.onkeydown = event => {
      if (event.key === 'Escape' && (this.base.value !== this.renderedBase || this.saves.rejected.has('base'))) this.restoreBase();
    };
    this.port.onkeydown = event => {
      if (event.key === 'Escape' && this.portField.edited) this.restorePort();
    };
    this.form.onsubmit = event => { event.preventDefault(); this.saveBase(); };
    this.port.onchange = () => this.savePort();
    this.port.oninput = () => {
      this.portField.input(this.port.value, this.saved?.port ?? 0);
      // The error is about the earlier text. Leaving Settings reports an error in view.
      this.portError.hidden = true;
      this.showStatus();
    };
    this.portForm.onsubmit = event => { event.preventDefault(); this.savePort(); };
    // A press on the switch keeps the focus in a field, as Safari does for each button.
    // Thus the field gets no blur before the click, and its save does not go out before
    // the switch. A click that turns access off then saves first. See switchRemote.
    this.remoteSwitch.onmousedown = event => event.preventDefault();
    this.remoteSwitch.onclick = () => void this.switchRemote();
    for (const field of this.remoteFields) {
      field.input.onchange = () => void this.saveRemoteField(field);
      field.input.oninput = () => {
        field.sending = null;
        field.edit.input(field.input.value, this.saved?.[field.key] ?? '');
        // The error is about the earlier text.
        field.error.hidden = true;
        this.showStatus();
      };
      // The card has two fields, so Enter does not submit a form. The field saves itself.
      field.input.onkeydown = event => {
        if (event.key === 'Enter') {
          event.preventDefault();
          void this.saveRemoteField(field);
        }
        if (event.key === 'Escape' && field.edit.edited) this.restoreRemote(field);
      };
    }
    this.removeCancel.onclick = () => this.removeDialog.close();
    this.removeForm.onsubmit = event => { event.preventDefault(); this.removeTool(); };
    this.titleTool.onchange = () => this.selectTitleTool(this.titleTool.value);
    this.customForm.onsubmit = event => { event.preventDefault(); this.saveCustom(); };
    this.customCommand.oninput = () => {
      // A result tells about the command that ran. An edit makes the result stale, and
      // Test waits until the edit saves.
      if (this.testedTool === 'custom') this.testResult.hidden = true;
      this.showTitleTool();
      this.showStatus();
    };
    this.titleTest.onclick = () => void this.testTitleTool();
    this.titleCancel.onclick = () => this.cancelTitle();
    this.titleModels = new ModelPicker('title', { server: () => this.server(), changed: () => { this.showTitleTool(); this.showStatus(); }, send: this.send });
    // A change of the model or the effort saves only after a passed test.
    this.titleModelSave.onclick = () => void this.setTitleTool(this.titleTool.value, '', this.titleModels.model, this.titleModels.effort);
    window.addEventListener('beforeunload', event => { if (this.unsaved) event.preventDefault(); });
  }

  get unsaved(): boolean { return this.pending(); }

  private get saved(): Settings | null { return this.saves.saved; }

  async open(): Promise<void> {
    const server = this.server();
    if (!server) return;
    await loadPlugins(server, this.send);
    if (!this.titleTools.length) {
      ({ tools: this.titleTools, sample: this.titleSample } = await this.send(server, { operation: 'title-tools' }));
      this.renderTitleToolOptions();
    } else void this.refreshTitleTools(server);
    await this.reload(server);
    this.panel.hidden = false;
    void this.checkInstalled(server);
  }

  // refreshPlugins reloads Settings, Automatic titles, and installed-CLI chips when
  // another view or the CLI adds, updates, or removes an external plugin while Settings is open.
  async refreshPlugins(): Promise<void> {
    const server = this.server();
    if (!server || this.panel.hidden) return;
    if (this.idle()) {
      await this.reload(server).catch(() => { /* The earlier settings stay. */ });
    } else if (this.editing && isPluginTool(this.editing)) {
      this.editorChanged();
    } else if (!this.pluginEditor.hidden && this.editorOpen()) {
      // An install or an update of the manifest can have another result now.
      this.checkManifest(0);
    }
    this.renderTools();
    void this.refreshTitleTools(server);
    void this.checkInstalled(server);
  }

  // idle tells that the view has no entry that a reload of the settings would replace.
  private idle(): boolean {
    return !this.pending() && !this.editorOpen() && !this.prompts.editorOpen() && !this.profiles.editorOpen();
  }

  // reload reads the settings again while the view is idle. A title tool change can save
  // while the read runs. The saves keep the newer settings.
  private async reload(server: ServerInfo): Promise<void> {
    if (!this.idle()) return;
    const settings = await this.send(server, { operation: 'settings-get' });
    if (!this.idle()) return;
    this.saves.update(settings);
    this.render();
  }

  // showCategory shows the cards of one category of Settings.
  showCategory(category: SettingsCategory): void {
    for (const view of this.categoryViews) {
      view.pane.hidden = view.name !== category;
      view.button.setAttribute('aria-current', view.name === category ? 'page' : 'false');
    }
  }

  // renderTitleToolOptions updates the Automatic titles <select> list while preserving
  // the current selection (or falling back to the saved title tool if removed).
  private renderTitleToolOptions(): void {
    const current = this.titleTool.value;
    // An external plugin shows its ID, so it differs from a built-in tool of the same name.
    const label = (tool: TitleTool) => {
      const notes = [tool.origin === 'external' ? tool.id : '', this.installed && !this.installed[tool.id] ? 'not found' : ''].filter(Boolean);
      return notes.length ? `${tool.name} (${notes.join(', ')})` : tool.name;
    };
    this.titleTool.replaceChildren(
      new Option('None', 'none'),
      ...this.titleTools.map(tool => new Option(label(tool), tool.id)),
      new Option('Custom', 'custom'),
    );
    const valid = new Set(['none', 'custom', ...this.titleTools.map(tool => tool.id)]);
    if (current && valid.has(current)) this.titleTool.value = current;
    else if (this.saved?.titleTool && valid.has(this.saved.titleTool)) this.titleTool.value = this.saved.titleTool;
    else this.titleTool.value = 'none';
  }

  // refreshTitleTools reads the title commands again. The CLI path of a session+title
  // plugin is the program of its title tool, and live plugin changes can add or remove
  // external title tools.
  private async refreshTitleTools(server: ServerInfo): Promise<void> {
    try {
      this.titleTools = (await this.send(server, { operation: 'title-tools' })).tools;
      this.renderTitleToolOptions();
      this.showTitleTool();
    } catch { /* The earlier commands stay. */ }
  }

  // checkInstalled asks the server which agent CLIs it finds. A plugin tool then tells
  // when its CLI is missing. A failed check shows nothing.
  private async checkInstalled(server: ServerInfo): Promise<void> {
    try {
      this.installed = (await this.send(server, { operation: 'tool-check' })).installed ?? {};
    } catch {
      this.installed = null;
    }
    this.renderTools();
    // A title tool tells when its CLI is missing.
    this.renderTitleToolOptions();
  }

  // Leave Settings. Entries that are not saved do not stay in the hidden view. There
  // they would block the reload after a server restart, and the browser would warn about
  // them at a close of the tab, with no entry in view. A running save or title tool
  // change continues.
  close(): void {
    this.panel.hidden = true;
    this.visits++;
    this.removing = this.removingPlugin = null;
    if (this.removeDialog.open) this.removeDialog.close();
    // A default that a save rejected does not join a later save from the hidden view.
    // As for the port below, the click on Done can save a field and get the rejection
    // before the click ends, so the toast repeats the error.
    if (this.saves.rejected.size && !this.error.hidden) this.report(defaultNotSaved, this.error.textContent ?? '');
    this.saves.discardRejected();
    this.error.hidden = true;
    this.base.value = this.renderedBase;
    // The click on Done first takes focus from the Port field, and the field saves. The
    // server can reject the port before the click ends. The error of the field is then
    // in view only for a moment, so the toast repeats it. A reply after this close
    // gives its own toast.
    if (this.portField.edited) {
      const reason = !this.portError.hidden ? this.portError.textContent ?? '' : parsePort(this.port.value) === null ? portRange : '';
      if (reason) this.report(portNotSaved, reason);
    }
    this.restorePort();
    // The click on Done also saves a remote access field. As for the port, the toast
    // repeats an error that came before the click ended.
    for (const field of this.remoteFields) {
      if (field.edit.edited && !field.error.hidden) this.report(remoteNotSaved, field.error.textContent ?? '');
      this.restoreRemote(field);
    }
    this.remoteError.hidden = true;
    // A running title tool change continues. Its end discards the custom entry.
    if (!this.busy) {
      this.discardCustom();
      this.titlePending = null;
      this.renderedTitle = '';
    }
    if (this.editorOpen()) this.discardEditor();
    this.prompts.close();
    this.profiles.close();
    this.render();
  }

  // Show the Prompts card. Settings must be open.
  revealPrompts(): void {
    this.showCategory('prompts');
    this.prompts.reveal();
  }

  // Show the profiles of a tool in the Profiles card. Settings must be open.
  revealProfiles(toolId: string): void {
    this.showCategory('sessions');
    this.profiles.reveal(toolId);
  }

  // The entries that are not saved, by the names that the status shows.
  private unsavedNames(): string[] {
    const names = new Set<string>();
    for (const key of Object.keys(this.saves.defaults) as (keyof Defaults)[]) names.add(defaultLabels[key]);
    if (this.base.value !== this.renderedBase) names.add(defaultLabels.base);
    if (this.portField.edited) names.add('Port');
    for (const field of this.remoteFields) if (field.edit.edited) names.add(field.label);
    if (this.customOpen || this.customCommand.value !== this.renderedCustom) names.add('Custom title command');
    if (this.titleModelEdited()) names.add('Title model');
    if (this.titlePending) names.add('Automatic titles');
    if (this.adding && (this.toolName.value || this.toolCommand.value)) names.add('New tool');
    if ((this.adding || this.manifestOf) && this.pluginJSON.value.trim() !== this.pluginText.trim()) {
      names.add(this.manifestOf ? `Manifest of ${this.manifestOf.name}` : 'New plugin');
    }
    if (this.editing && (this.toolName.value !== this.editing.name || this.toolCommand.value !== this.editing.command ||
      this.editorFirst() !== this.editing.firstMessage ||
      this.toolPath.value.trim() !== this.editing.path)) {
      names.add(`Edit of ${this.editing.name}`);
    }
    for (const name of this.prompts.unsaved()) names.add(name);
    for (const name of this.profiles.unsaved()) names.add(name);
    return [...names];
  }

  private saving(): boolean { return this.saves.writes > 0 || this.settingTool !== null; }

  private pending(): boolean { return this.saving() || this.unsavedNames().length > 0; }

  private showStatus(): void {
    this.status.textContent = statusText(this.saving(), this.unsavedNames());
  }

  // Show the saved starting branch or commit again. A rejected value does not stay
  // pending.
  private restoreBase(): void {
    this.saves.discard('base');
    this.base.value = this.renderedBase;
    if (!this.saves.rejected.size) this.error.hidden = true;
    this.render();
  }

  // Discard a custom title command that is not saved, and the result of its test.
  private discardCustom(): void {
    if (!this.customOpen && this.customCommand.value === this.renderedCustom) return;
    this.customOpen = false;
    this.customCommand.value = this.renderedCustom;
    this.testResult.hidden = true;
  }

  // Show the saved port again, and hide the error of the discarded text.
  private restorePort(): void {
    this.portField.reset();
    this.portError.hidden = true;
    this.render();
  }

  // Show the saved value of a remote access field again, and hide its error.
  private restoreRemote(field: RemoteField): void {
    field.sending = null;
    field.edit.reset();
    field.error.hidden = true;
    this.render();
  }

  private applyAppearance(appearance: string): void {
    this.appearance.value = appearance;
    document.documentElement.dataset.appearance = appearance;
    this.updateAppearance();
  }

  private render(): void {
    const saved = this.saved;
    if (!saved) return;
    const defaults = this.saves.defaults;
    this.applyAppearance(defaults.appearance ?? saved.appearance);
    this.worktree.checked = defaults.worktree ?? saved.worktree;
    this.updateCheck.checked = defaults.updateCheck ?? saved.updateCheck;
    // Keep any text entered since the last blur or submit.
    if (this.base.value === this.renderedBase) {
      this.renderedBase = defaults.base ?? saved.base;
      this.base.value = this.renderedBase;
    }
    const port = this.portField.render(saved.port);
    if (this.port.value !== port) this.port.value = port;
    const server = this.server();
    this.portStatus.textContent = server ? portStatus(saved.port, server.port) : '';
    for (const field of this.remoteFields) {
      const text = field.edit.render(saved[field.key]);
      if (field.input.value !== text) field.input.value = text;
    }
    this.remoteSwitch.setAttribute('aria-checked', String(saved.remoteOn));
    this.remoteStatus.textContent = remoteStatus(saved.remoteOn, saved.remoteHost, saved.remoteLogin);
    this.remoteSwitch.disabled = this.switchBusy;
    this.titleTool.value = this.settingTool ?? (this.customOpen ? 'custom' : this.titlePending ?? saved.titleTool ?? 'none');
    // Keep any text entered in the custom command field since the last render.
    if (this.customCommand.value === this.renderedCustom) {
      this.renderedCustom = saved.titleCommand ?? '';
      this.customCommand.value = this.renderedCustom;
    }
    // Keep a model choice that is not saved. Otherwise show the saved model of the tool.
    // renderedTitle holds the tool, the model, and the effort that the controls show.
    const title = `${saved.titleTool}\n${saved.titleModel ?? ''}\n${saved.titleEffort ?? ''}`;
    if (!this.busy && !this.titlePending && title !== this.renderedTitle && !this.titleModelEdited()) {
      this.renderedTitle = title;
      this.titleModels.set(this.titleType(saved.titleTool), saved.titleModel ?? '', saved.titleEffort ?? '');
    }
    this.showTitleTool();
    if (!this.renderedTools || !sameTools(saved.tools, this.renderedTools) || !!saved.shellOff !== this.renderedShellOff) {
      // A tool that is off cannot be the default tool. Shell too.
      fillToolMenu(this.tool, saved.tools, !saved.shellOff);
    }
    // The marks and the actions of the rows show the default tool and the title tool.
    this.renderTools();
    const defaultTool = defaults.defaultTool ?? saved.defaultTool;
    this.tool.value = !defaultTool || saved.tools.some(tool => tool.id === defaultTool) ? defaultTool : saved.defaultTool;
    this.prompts.render();
    this.profiles.render();
    this.showStatus();
  }

  // renderTools shows the tools in one table. The plugin tools and Shell come first,
  // sorted by name, as in the tool menus. The custom tools and the title-only plugins
  // follow, each group below a row with its name. Each tool row starts with its switch.
  // The buttons of the rows wait while the editor dialog is open or a change saves.
  private renderTools(): void {
    const saved = this.saved;
    const tools = saved?.tools ?? [];
    this.renderedTools = tools;
    this.renderedShellOff = !!saved?.shellOff;
    const locked = this.toolBusy || this.editorOpen();
    const focused = document.activeElement;
    const focusedRowButton = focused instanceof HTMLButtonElement && this.tools.contains(focused) ? focused : null;
    const own = tools.filter(tool => !isPluginTool(tool));
    // Shell is a built-in tool without a command.
    const shell: Tool = { id: '', name: 'Shell', command: '', type: 'shell', origin: 'builtin', profiles: [], defaultProfile: '', enabled: !saved?.shellOff, path: '', firstMessage: 'manual' };
    const rows = sortedBuiltins([shell, ...tools.filter(tool => isPluginTool(tool))]).map(tool => this.toolRow(tool, own, locked));
    if (own.length) rows.push(groupRow('Custom tools'), ...own.map(tool => this.toolRow(tool, own, locked)));
    const titleOnly = allPlugins().filter(plugin => plugin.hasTitle && !plugin.hasSession)
      .sort((a, b) => compareNames(this.titleName(a), this.titleName(b)));
    if (titleOnly.length) rows.push(groupRow('Title only'), ...titleOnly.map(plugin => this.titleRow(plugin, locked)));
    this.tools.replaceChildren(...rows);
    this.toolAdd.disabled = locked;
    if (focusedRowButton) document.getElementById(focusedRowButton.id)?.focus({ preventScroll: true });
  }

  // toolRow is the row of a tool of the settings, or of Shell. own lists the custom tools,
  // which move only among themselves.
  private toolRow(tool: Tool, own: readonly Tool[], locked: boolean): HTMLTableRowElement {
    const pluginTool = isPluginTool(tool);
    const plugin = pluginTool ? getPlugin(tool.type) : undefined;
    const key = tool.id || 'shell';
    const defaultTool = this.saves.defaults.defaultTool ?? this.saved?.defaultTool ?? '';
    const row = document.createElement('tr');
    row.dataset.toolId = tool.id;
    row.className = [tool.id === this.editing?.id ? 'editing' : '', tool.enabled ? '' : 'off'].filter(Boolean).join(' ');
    const toggle = document.createElement('button');
    toggle.type = 'button';
    toggle.id = `tool-switch-${key}`;
    toggle.className = 'switch';
    toggle.setAttribute('role', 'switch');
    toggle.setAttribute('aria-checked', String(tool.enabled));
    toggle.setAttribute('aria-label', `${tool.name} on`);
    toggle.disabled = locked;
    toggle.onclick = () => this.switchTool(tool.id, tool.name, tool.enabled);
    cell(row, 'tool-on').append(toggle);
    const name = cell(row, 'tool-name', tool.name);
    if (tool.origin === 'external') chip(name, 'PLUGIN', 'tool-chip plugin');
    if (tool.id === defaultTool) chip(name, 'DEFAULT');
    if (plugin?.hasTitle && plugin.id === this.saved?.titleTool) chip(name, 'TITLES', 'tool-chip titles');
    if (pluginTool && tool.id && this.installed && !this.installed[tool.type]) chip(name, 'NOT FOUND', 'tool-chip missing');
    if (tool.origin === 'external') pluginID(name, tool.type);
    if (tool.id) cell(row, 'tool-command-cell').append(code(tool.command));
    else cell(row, 'tool-command-cell muted-cell', '—');
    const actions = cell(row, 'tool-actions');
    if (tool.id) actionButton(actions, `tool-edit-${key}`, 'Edit', `Edit ${tool.name}`, () => this.openEditor(tool), locked);
    if (!pluginTool) {
      const index = own.indexOf(tool);
      actionButton(actions, `tool-move-up-${key}`, '↑', `Move up ${tool.name}`, () => this.moveTool(tool.id, -1), locked || index === 0);
      actionButton(actions, `tool-move-down-${key}`, '↓', `Move down ${tool.name}`, () => this.moveTool(tool.id, 1), locked || index === own.length - 1);
      actionButton(actions, `tool-remove-${key}`, 'Remove', `Remove ${tool.name}`, () => this.confirmRemove(tool), locked);
    } else if (tool.origin === 'external') {
      actionButton(actions, `tool-remove-${key}`, 'Remove', `Remove ${tool.name}`, () => this.confirmRemovePlugin(tool.type), locked);
    }
    // A tool that is off cannot be the default tool.
    if (tool.enabled && tool.id !== defaultTool) {
      actionButton(actions, `tool-default-${key}`, 'Set default', `Make ${tool.name} the default tool`, () => this.saveDefault('defaultTool', tool.id), locked, true);
    }
    if (plugin?.hasTitle) this.titleButton(actions, key, plugin, locked);
    return row;
  }

  // titleRow is the row of a plugin that makes only titles. It has no switch, because
  // Automatic titles selects it.
  private titleRow(plugin: PluginDescriptor, locked: boolean): HTMLTableRowElement {
    const key = `title-${plugin.id}`;
    const row = document.createElement('tr');
    cell(row, 'tool-on muted-cell', '—');
    const name = cell(row, 'tool-name', this.titleName(plugin));
    if (plugin.origin === 'external') chip(name, 'PLUGIN', 'tool-chip plugin');
    if (plugin.id === this.saved?.titleTool) chip(name, 'TITLES', 'tool-chip titles');
    if (this.installed && !this.installed[plugin.id]) chip(name, 'NOT FOUND', 'tool-chip missing');
    if (plugin.origin === 'external') pluginID(name, plugin.id);
    cell(row, 'tool-command-cell').append(code(plugin.program));
    const actions = cell(row, 'tool-actions');
    if (plugin.origin === 'external') {
      actionButton(actions, `tool-edit-${key}`, 'Edit', `Edit ${plugin.name}`, () => this.openManifest(plugin.id), locked);
      actionButton(actions, `tool-remove-${key}`, 'Remove', `Remove ${plugin.name}`, () => this.confirmRemovePlugin(plugin.id), locked);
    }
    this.titleButton(actions, key, plugin, locked);
    return row;
  }

  // titleButton adds Use for titles to the row of a plugin that makes titles, unless the
  // list of Automatic titles shows it.
  private titleButton(actions: HTMLElement, key: string, plugin: PluginDescriptor, locked: boolean): void {
    if (plugin.id === this.saved?.titleTool || plugin.id === this.titleTool.value) return;
    actionButton(actions, `tool-titles-${key}`, 'Use for titles', `Use ${this.titleName(plugin)} for automatic titles`, () => this.useForTitles(plugin.id), locked || this.busy, true);
  }

  // titleName is the name of a plugin in the list of Automatic titles.
  private titleName(plugin: PluginDescriptor): string {
    return this.titleTools.find(tool => tool.id === plugin.id)?.name ?? plugin.name;
  }

  // useForTitles selects a plugin in Automatic titles, as a selection in the list does,
  // and shows the title controls.
  private useForTitles(id: string): void {
    if (this.busy) return;
    this.titleTool.value = id;
    this.selectTitleTool(id);
    revealCard(this.defaultsCard, this.defaultsHeading);
    const target = !this.titleModelSave.hidden ? this.titleModelSave : this.titleTool;
    if (!target.disabled) target.focus({ preventScroll: true });
  }

  // A removal has no undo, so a dialog asks first. It also tells when the removal changes
  // the default tool.
  private confirmRemove(tool: Tool): void {
    if (!this.saved || this.toolBusy) return;
    this.removing = tool;
    this.removingPlugin = null;
    this.toolError.hidden = true;
    this.removeTitle.textContent = 'Remove this tool?';
    this.removeSubmit.textContent = 'Remove tool';
    this.removeSummary.textContent = `“${tool.name}” leaves the tool list. Drafts and sessions that use it keep their own copy of the command. A removal has no undo.`;
    this.showRemovedDefault(tool);
    this.removeTitles.hidden = true;
    this.removeDialog.showModal();
  }

  // showRemovedDefault tells in the Remove dialog when the removal changes the default
  // tool.
  private showRemovedDefault(tool: Tool | undefined): void {
    if (!this.saved || !tool || this.saved.defaultTool !== tool.id) {
      this.removeDefault.hidden = true;
      return;
    }
    const fallback = fallbackTool(this.saved, tool.id);
    const next = fallback === '' ? 'Shell' : this.saved.tools.find(candidate => candidate.id === fallback)?.name;
    this.removeDefault.textContent = next
      ? `“${tool.name}” is the default tool. After the removal, ${next} is the default tool.`
      : `“${tool.name}” is the default tool and the only tool that is on. Turn on another tool before the removal.`;
    this.removeDefault.hidden = false;
  }

  // confirmRemovePlugin asks before the removal of an external plugin. The removal also
  // removes its tool and turns automatic titles off when the plugin makes them.
  private confirmRemovePlugin(id: string): void {
    if (!this.saved || this.toolBusy) return;
    const manifest = this.saved.plugins?.find(candidate => candidate.id === id);
    if (!manifest) return;
    if (this.editorOpen()) this.discardEditor();
    const plugin = getPlugin(id);
    this.removing = null;
    this.removingPlugin = { id, name: manifest.name };
    this.toolError.hidden = true;
    this.removeTitle.textContent = 'Remove this plugin?';
    this.removeSubmit.textContent = 'Remove plugin';
    const drafts = manifest.session ? ' A draft that uses it cannot start until you choose another tool or add the plugin again.' : '';
    this.removeSummary.textContent = `bbflow removes the plugin “${manifest.name}” (${id}) and its settings.${drafts} A removal has no undo.`;
    this.showRemovedDefault(this.saved.tools.find(tool => tool.origin === 'external' && tool.type === id));
    this.removeTitles.textContent = `“${plugin ? this.titleName(plugin) : manifest.name}” makes the automatic titles. After the removal, automatic titles are off.`;
    this.removeTitles.hidden = this.saved.titleTool !== id;
    this.removeDialog.showModal();
  }

  // The close of the dialog returns focus to Remove of the row. The change then moves
  // focus to the nearest row. Another view or the CLI can make the tool the default tool
  // while the dialog is open. Then the removal does not save, and the dialog opens again
  // with the warning about the default tool.
  private removeTool(): void {
    const tool = this.removing;
    const plugin = this.removingPlugin;
    const warned = !this.removeDefault.hidden;
    this.removing = this.removingPlugin = null;
    this.removeDialog.close();
    if (plugin) void this.removePlugin(plugin);
    if (!tool) return;
    const removal = toolRemoval(tool.id, warned);
    void this.changeTool(removal.change, `The removal of “${tool.name}” did not save.`).then(() => {
      const latest = this.saved?.tools.find(current => current.id === tool.id);
      if (removal.reconfirm() && latest && !this.panel.hidden) this.confirmRemove(latest);
    });
  }

  private editorOpen(): boolean { return this.adding || !!this.editing || !!this.manifestOf; }

  // openEditor shows the editor with a saved tool. Without a tool, it shows Add tool,
  // with a tab for a custom tool and a tab for a CLI plugin.
  private openEditor(original: Tool | null): void {
    if (!this.saved || this.editorOpen() || this.toolBusy) return;
    this.resetEditor();
    this.editing = original;
    this.adding = !original;
    this.editorTitle.textContent = original ? `Edit of ${original.name}` : 'Add tool';
    this.toolSubmit.textContent = original ? 'Save' : 'Add tool';
    this.toolTabs.hidden = !!original;
    this.toolPluginActions.hidden = original?.origin !== 'external';
    this.selectTab(false, false);
    this.toolName.value = original?.name ?? '';
    this.toolCommand.value = original?.command ?? '';
    const type = this.editorType();
    const pluginTool = !!original && isPluginTool(original);
    const plugin = pluginTool ? getPlugin(type) : undefined;
    this.toolPathField.hidden = !pluginTool;
    this.toolIdentity.hidden = this.toolCommandField.hidden = pluginTool;
    this.toolBuiltinNote.hidden = !pluginTool;
    this.toolBuiltinNote.textContent = original?.origin === 'external'
      ? 'bbflow keeps the name and the command of this plugin tool. Update its manifest or add a custom tool for other options.'
      : 'bbflow keeps the name and the command of this built-in tool. For other options, add a custom tool.';
    this.toolPath.value = original?.path ?? '';
    this.toolPath.placeholder = plugin?.program ?? type;
    this.toolPathHelp.textContent = plugin ? pathUsesDescription(plugin) : '';
    this.toolFirstField.hidden = !plugin?.firstMessage;
    this.toolFirst.value = original?.firstMessage ?? 'manual';
    this.toolPreview.textContent = original?.command || '(no startup command)';
    if (!this.editorDialog.open) this.editorDialog.showModal();
    this.renderTools();
    this.editorChanged();
    // A plugin tool shows no name field, so its first field is the CLI path.
    (pluginTool ? this.toolPath : this.toolName).focus({ preventScroll: true });
  }

  // editorType is the plugin ID of the tool in the editor, or 'custom' for a user tool.
  private editorType(): string {
    return this.editing && isPluginTool(this.editing) ? this.editing.type : 'custom';
  }

  // editorFirst tells what a session start does with the first message, for the tool in
  // the editor. Only plugins declaring firstMessage accept argument delivery.
  private editorFirst(): Tool['firstMessage'] {
    return getPlugin(this.editorType())?.firstMessage && this.toolFirst.value === 'argument' ? 'argument' : 'manual';
  }

  // editorChanged shows the command that new sessions submit, and the status. Plugin
  // tools ask the server's tool-preview RPC so Go builds every command. The command has
  // the choices of the default profile of the tool, as a new draft does.
  private editorChanged(debounceMs = 0): void {
    const type = this.editorType();
    const pluginTool = !!this.editing && isPluginTool(this.editing);
    this.toolCommandHelp.textContent = 'bbflow submits this command unchanged. Put all options of the tool in it.';
    if (!pluginTool) {
      this.toolPreviewReq.cancel();
      this.toolPreview.textContent = this.toolCommand.value || '(no startup command)';
      this.showStatus();
      return;
    }
    const latest = this.saved?.tools.find(tool => tool.id === this.editing?.id) ?? this.editing ?? undefined;
    this.toolPreviewReq.request(
      this.server(),
      { toolType: type, path: this.toolPath.value.trim(), ...defaultProfileChoices(latest) },
      preview => {
        if (preview.command) this.toolPreview.textContent = preview.command;
        if (preview.error) {
          this.editorError.textContent = preview.error;
          this.editorError.hidden = false;
        } else if (!this.toolBusy) {
          this.editorError.hidden = true;
        }
      },
      debounceMs,
    );
    this.showStatus();
  }

  // discardEditor hides the editor and forgets its entry.
  private discardEditor(): void {
    this.resetEditor();
    if (this.editorDialog.open) this.editorDialog.close();
    this.renderTools();
  }

  // resetEditor forgets the entry of the editor, and it keeps the dialog open.
  private resetEditor(): void {
    this.toolPreviewReq.cancel();
    this.editing = null;
    this.adding = false;
    this.newToolId = '';
    this.editorError.hidden = true;
    this.manifestOf = null;
    this.pluginText = this.pluginJSON.value = '';
    this.pluginReset.checked = false;
    this.pluginEnable.checked = true;
    this.checkManifest(0);
  }

  // closeEditor hides the editor and moves focus to Edit of the row, or to Add tool.
  private closeEditor(key = this.editorKey()): void {
    this.discardEditor();
    this.showStatus();
    const edit = key ? document.getElementById(`tool-edit-${key}`) : null;
    (edit ?? this.toolAdd).focus({ preventScroll: true });
  }

  // editorKey names the row of the entry of the editor.
  private editorKey(): string | undefined {
    return this.editing?.id ?? (this.manifestOf ? this.pluginKey(this.manifestOf.id) : undefined);
  }

  // pluginKey names the row of a plugin: the row of its tool, or its title-only row.
  private pluginKey(id: string): string {
    return this.saved?.tools.find(tool => tool.origin === 'external' && tool.type === id)?.id ?? `title-${id}`;
  }

  // selectTab shows the custom tool form or the manifest form of Add tool.
  private selectTab(plugin: boolean, focus = true): void {
    this.tabCustom.setAttribute('aria-selected', String(!plugin));
    this.tabPlugin.setAttribute('aria-selected', String(plugin));
    this.editor.hidden = plugin;
    this.pluginEditor.hidden = !plugin;
    if (plugin) this.showPluginCheck();
    if (focus) (plugin ? this.pluginJSON : this.toolName).focus({ preventScroll: true });
    this.showStatus();
  }

  // openManifest shows the saved manifest of an external plugin in the editor. An update
  // of the manifest keeps the settings of the plugin.
  private openManifest(id: string): void {
    const manifest = this.saved?.plugins?.find(candidate => candidate.id === id);
    if (!manifest || this.toolBusy) return;
    this.resetEditor();
    this.manifestOf = { id, name: manifest.name };
    this.editorTitle.textContent = `Manifest of ${manifest.name}`;
    this.toolTabs.hidden = true;
    this.editor.hidden = true;
    this.pluginEditor.hidden = false;
    this.pluginText = this.pluginJSON.value = JSON.stringify(manifest, null, 2);
    if (!this.editorDialog.open) this.editorDialog.showModal();
    this.renderTools();
    this.checkManifest(0);
    this.pluginJSON.focus({ preventScroll: true });
  }

  // readManifestFile puts the text of the chosen file in the manifest field.
  private async readManifestFile(): Promise<void> {
    const file = this.pluginFile.files?.[0];
    this.pluginFile.value = '';
    if (!file) return;
    if (file.size > maxManifestBytes) {
      this.pluginError.textContent = 'A manifest has at most 128 KiB.';
      this.pluginError.hidden = false;
      return;
    }
    this.pluginJSON.value = await file.text();
    this.checkManifest(0);
  }

  // checkManifest asks the server to check the text of the manifest field after delay
  // milliseconds. The server parses it as plugin-add does, and it builds the commands of
  // the preview. A newer text discards the reply of an older one.
  private checkManifest(delay: number): void {
    const token = ++this.checkToken;
    clearTimeout(this.checkTimer);
    this.pluginCheck = null;
    this.pluginError.hidden = true;
    this.showPluginCheck();
    this.showStatus();
    const text = this.pluginJSON.value.trim();
    if (!text) return;
    const run = () => {
      let manifest: unknown;
      try {
        manifest = JSON.parse(text);
      } catch (error) {
        this.pluginError.textContent = `The manifest is not valid JSON: ${errorMessage(error)}`;
        this.pluginError.hidden = false;
        return;
      }
      const server = this.server();
      if (!server) return;
      this.send(server, { operation: 'plugin-check', plugin: manifest }).then(check => {
        if (token !== this.checkToken) return;
        this.pluginCheck = check;
        this.pluginManifest = manifest;
        this.showPluginCheck();
      }, (error: unknown) => {
        if (token !== this.checkToken) return;
        this.pluginError.textContent = errorMessage(error);
        this.pluginError.hidden = false;
      });
    };
    if (delay > 0) this.checkTimer = setTimeout(run, delay);
    else run();
  }

  // showPluginCheck shows what the server found in the manifest: the plugin, what it
  // supports, and the commands that bbflow runs for it. An update that makes saved
  // defaults invalid waits for Reset invalid defaults.
  private showPluginCheck(): void {
    const check = this.pluginCheck;
    const rows: HTMLElement[] = [];
    const entry = (term: string, value: string, command = false) => {
      const dt = document.createElement('dt');
      dt.textContent = term;
      const dd = document.createElement('dd');
      if (command) dd.append(code(value));
      else dd.textContent = value;
      rows.push(dt, dd);
    };
    if (check) {
      entry('Plugin', `${check.plugin.name} (${check.plugin.id})`);
      entry('Supports', supported(check.plugin));
      if (check.session) entry('Session command', check.session, true);
      if (check.title) entry('Title command', check.title, true);
      if (check.models) entry('Model list command', check.models, true);
      if (check.usage) entry('Usage command', check.usage, true);
    }
    this.pluginPreview.replaceChildren(...rows);
    this.pluginPreview.hidden = !check;
    const reset = check?.reset ?? '';
    // A selection applies only to the reason that the user read.
    if (reset !== this.pluginResetFor) {
      this.pluginReset.checked = false;
      this.pluginResetFor = reset;
    }
    this.pluginResetReason.textContent = reset ? `${reset.charAt(0).toUpperCase()}${reset.slice(1)}.` : '';
    this.pluginResetReason.hidden = this.pluginResetField.hidden = !reset;
    this.pluginEnableField.hidden = !check || !!check.update || !check.plugin.hasSession;
    this.pluginSubmit.textContent = check?.update ? 'Update plugin' : 'Install plugin';
    this.pluginSubmit.disabled = this.toolBusy || !check || (!!reset && !this.pluginReset.checked);
  }

  // addPlugin installs or updates the plugin of the checked manifest.
  private async addPlugin(): Promise<void> {
    const server = this.server();
    const check = this.pluginCheck;
    if (!server || !check || this.toolBusy || this.pluginSubmit.disabled) return;
    const visit = this.visits;
    const plugin = check.plugin;
    const saved = await this.savePlugin(server, () => this.send(server, {
      operation: 'plugin-add',
      plugin: this.pluginManifest,
      enable: !check.update && !!plugin.hasSession && this.pluginEnable.checked,
      resetInvalidDefaults: !!check.reset && this.pluginReset.checked,
    }), `The plugin “${plugin.name}” did not save.`, this.pluginError);
    if (saved && visit === this.visits && this.editorOpen()) this.closeEditor(this.pluginKey(plugin.id));
  }

  // removePlugin removes an external plugin. The server also removes its tool, and it
  // turns automatic titles off when the plugin makes them.
  private async removePlugin(plugin: PluginRef): Promise<void> {
    const server = this.server();
    if (!server || this.toolBusy) return;
    const visit = this.visits;
    await this.savePlugin(server, () => this.send(server, { operation: 'plugin-remove', pluginId: plugin.id }),
      `The removal of “${plugin.name}” did not save.`, this.toolError);
    if (visit === this.visits && !this.panel.hidden && document.activeElement === document.body) this.toolAdd.focus({ preventScroll: true });
  }

  // savePlugin runs a plugin change in the queue of the settings saves, and it applies the
  // plugin revision of its reply. failure names the change in the toast that shows when the
  // user left Settings before the reply. Otherwise the error shows in error. The result
  // tells if the change saved.
  private async savePlugin(server: ServerInfo, change: () => Promise<{ settings: Settings; pluginsRevision: number }>, failure: string, error: HTMLElement): Promise<boolean> {
    const visit = this.visits;
    this.setToolBusy(true);
    error.hidden = true;
    this.renderTools();
    let revision = -1;
    try {
      await this.saves.enqueue(async () => {
        const result = await change();
        // The descriptors of the new revision load first. Then the views that the saved
        // settings update, such as the Usage button, see the new plugin.
        await applyPluginsRevision(server, result.pluginsRevision, this.send);
        this.saves.update(result.settings);
        revision = result.pluginsRevision;
      });
    } catch (cause) {
      if (visit !== this.visits) this.report(failure, errorMessage(cause));
      else {
        error.textContent = errorMessage(cause);
        error.hidden = false;
      }
    } finally {
      this.setToolBusy(false);
      this.renderTools();
    }
    if (revision < 0) return false;
    await this.pluginsChanged(server, revision);
    return true;
  }

  // pluginsChanged applies a plugin change of this view at once. The status watch tells
  // the other views.
  private async pluginsChanged(server: ServerInfo, revision: number): Promise<void> {
    await applyPluginsRevision(server, revision, this.send);
    await this.refreshTitleTools(server);
    this.renderTools();
    void this.checkInstalled(server);
  }

  private saveTool(): void {
    if (!this.saved || this.toolBusy || !this.editorOpen()) return;
    const original = this.editing;
    const pluginTool = !!original && isPluginTool(original);
    // The server keeps the name and rebuilds the command of a plugin tool from its path.
    const name = pluginTool ? original.name : this.toolName.value.trim();
    const command = pluginTool ? original.command : this.toolCommand.value;
    if (!name || !command.trim()) {
      this.editorError.textContent = 'Enter a name and a command.';
      this.editorError.hidden = false;
      (!name ? this.toolName : this.toolCommand).focus();
      return;
    }
    const id = original?.id ?? (this.newToolId ||= crypto.randomUUID());
    // An edit that keeps its name can save, also when an earlier save made a duplicate.
    // This check gives the error without a request. The change checks the name again
    // against the latest settings, which can have a tool from another view or the CLI.
    if (name !== original?.name && duplicateName(this.saved.tools, name, id)) {
      this.editorError.textContent = duplicateNameError;
      this.editorError.hidden = false;
      this.toolName.focus();
      return;
    }
    const failure = original ? `The edit of “${original.name}” did not save.` : `The new tool “${name}” did not save.`;
    const type = this.editorType();
    const path = pluginTool ? this.toolPath.value.trim() : '';
    const origin = original?.origin ?? 'custom';
    const profiles = original?.profiles ?? [], defaultProfile = original?.defaultProfile ?? '';
    void this.changeTool(toolEdit({ id, name, command, type, origin, profiles, defaultProfile, enabled: original?.enabled ?? true, path, firstMessage: this.editorFirst() }, original ?? undefined), failure, this.editorError, () => {
      this.closeEditor(id);
      // The CLI path of a plugin tool is the program of its model list, the check for its
      // CLI, and (where enabled) its title tool.
      const server = this.server();
      if (pluginTool && path !== original.path && server) {
        forgetModelLists();
        this.renderedTitle = '';
        void this.checkInstalled(server);
        void this.refreshTitleTools(server);
      }
    });
  }

  // switchTool turns a tool on or off. The empty ID is Shell. Turning off the default
  // tool selects Shell, or the first other tool that is on.
  private switchTool(id: string, name: string, enabled: boolean): void {
    const failure = enabled ? `Turning off “${name}” did not save.` : `Turning on “${name}” did not save.`;
    void this.changeTool(toolSwitch(id, !enabled), failure);
  }

  private moveTool(id: string, offset: number): void {
    const name = this.saved?.tools.find(tool => tool.id === id)?.name ?? '';
    void this.changeTool(settings => {
      const tools = [...settings.tools];
      const index = tools.findIndex(tool => tool.id === id);
      if (index < 0) throw new Error('This tool was removed in another view.');
      // A tool of the user moves only among the tools of the user.
      const destination = index + offset;
      if (destination < 0 || destination >= tools.length || isPluginTool(tools[destination]!)) return settings;
      const tool = tools[index]!;
      tools.splice(index, 1);
      tools.splice(destination, 0, tool);
      return { ...settings, tools };
    }, `The move of “${name}” did not save.`);
  }

  private setToolBusy(busy: boolean): void {
    this.toolBusy = busy;
    this.toolName.disabled = this.toolCommand.disabled = this.toolPath.disabled = this.toolSubmit.disabled = this.toolCancel.disabled = this.toolClose.disabled = busy;
    this.toolFirst.disabled = busy;
    this.tabCustom.disabled = this.tabPlugin.disabled = this.toolManifest.disabled = this.toolPluginRemove.disabled = busy;
    this.pluginJSON.disabled = this.pluginOpen.disabled = this.pluginReset.disabled = this.pluginEnable.disabled = this.pluginCancel.disabled = busy;
    this.showPluginCheck();
  }

  // Save a change of the tools. failure names the action for the error toast. The toast
  // shows when the user left Settings before the reply, because the close discarded the
  // entry of the row. Otherwise the error shows in error.
  private async changeTool(change: SettingsChange, failure: string, error = this.toolError, done?: () => void): Promise<void> {
    if (this.toolBusy) return;
    const visit = this.visits;
    const focused = document.activeElement;
    const toolId = focused?.closest<HTMLElement>('[data-tool-id]')?.dataset.toolId;
    const index = this.saved?.tools.findIndex(tool => tool.id === toolId) ?? -1;
    this.setToolBusy(true);
    error.hidden = true;
    this.renderTools();
    let saved = false;
    try {
      await this.saves.enqueue(() => this.saves.save(change));
      saved = true;
    } catch (cause) {
      if (visit !== this.visits) this.report(failure, errorMessage(cause));
      else {
        error.textContent = errorMessage(cause);
        error.hidden = false;
      }
    } finally {
      this.setToolBusy(false);
      this.renderTools();
      // After a close, the rows have no entry of this change to reset.
      if (saved && done && visit === this.visits) done();
      else if (focused instanceof HTMLButtonElement && toolId && index >= 0 &&
          document.activeElement === document.body && !this.panel.hidden) {
        this.restoreToolFocus(focused.id, toolId, index);
      }
    }
  }

  private restoreToolFocus(buttonId: string, toolId: string, index: number): void {
    const button = document.getElementById(buttonId);
    if (button instanceof HTMLButtonElement && !button.disabled) {
      button.focus();
      return;
    }
    const tools = this.saved?.tools ?? [];
    const tool = tools.find(tool => tool.id === toolId) ?? tools[Math.min(index, tools.length - 1)];
    const edit = tool ? document.getElementById(`tool-edit-${tool.id}`) : null;
    (edit ?? this.toolAdd).focus();
  }

  // Show the controls of the tool in the list. A built-in tool shows its exact command.
  // Custom shows its command field. None has no command and no test. A running test or
  // change keeps the controls disabled and shows the spinner, also across a render.
  private showTitleTool(): void {
    // Another view or a reload can change the saved tool. Hide a result of another tool.
    if (this.titleTool.value !== this.testedTool) this.testResult.hidden = true;
    const edited = this.customCommand.value !== this.renderedCustom;
    const modelEdited = this.titleModelEdited();
    const controls = titleControls(this.titleTools, this.titleTool.value, this.saved?.titleTool ?? 'none', this.busy, edited);
    // The model controls show for the saved tool and for a pending tool of an agent CLI.
    const shown = this.titleTools.find(tool => tool.id === this.titleTool.value);
    const modelsShown = !!shown?.type && (shown.id === this.saved?.titleTool || shown.id === this.titlePending);
    this.titleModels.disabled = this.busy;
    // Hidden controls forget their values. The next render shows the saved model again.
    if (!modelsShown && this.renderedTitle) {
      this.titleModels.set('', '', '');
      this.renderedTitle = '';
    }
    this.titleModelSave.hidden = !modelEdited && !(this.titlePending && this.titleTool.value === this.titlePending);
    this.titleModelSave.disabled = this.busy;
    const { model, effort } = this.titleModels;
    if (shown?.type && modelsShown && (model !== (shown.model ?? '') || effort !== (shown.effort ?? ''))) {
      this.titlePreviewReq.request(
        this.server(),
        { titleTool: shown.id, model, effort },
        preview => {
          if (preview.command) this.titleCommand.textContent = preview.command;
          // A model or an effort that the plugin rejects cannot save.
          this.titlePreviewError.textContent = preview.error ?? '';
          this.titlePreviewError.hidden = !preview.error;
          this.titleModelSave.disabled = this.busy || !!preview.error;
        },
      );
    } else {
      this.titlePreviewReq.cancel();
      this.titleCommand.textContent = controls.command;
      this.titlePreviewError.hidden = true;
    }
    this.titleBuiltin.hidden = !controls.command;
    this.customForm.hidden = this.customSave.hidden = !controls.custom;
    this.customCommand.disabled = this.customSave.disabled = !controls.select;
    // Test runs the saved model, so it waits while the model has an edit. A pending tool
    // has nothing saved to test.
    this.titleTest.disabled = !controls.test || modelEdited;
    this.titleTest.hidden = !controls.testShown || !!this.titlePending;
    this.titleTool.disabled = !controls.select;
    this.titleSpinner.hidden = !this.busy;
    this.titleCancel.hidden = !this.titlePending && !this.customOpen && !edited && !modelEdited;
    this.titleCancel.disabled = this.busy;
    // A note tells what the shown tool needs, or what bbflow cannot check about it. A
    // built-in tool has a note with its ID.
    const origin = this.titleTool.value === 'custom' ? 'custom' : shown?.origin;
    const note = origin === 'custom' || origin === 'external' ? origin : shown?.id;
    for (const child of Array.from(this.titleNotes.children)) (child as HTMLElement).hidden = child.id !== `title-note-${note}`;
    this.titleNoteArguments.hidden = origin !== 'external' || !getPlugin(shown?.id ?? '')?.titleInArguments;
    // The panel shows the controls of the shown tool, and the result of a change to None.
    this.titlePanel.hidden = this.titleTool.value === 'none' && this.testResult.hidden && !this.busy;
  }

  // cancelTitle discards a title tool selection, a model, or a custom command that is not
  // saved. The controls then show the saved title tool.
  private cancelTitle(): void {
    if (this.busy) return;
    this.titlePending = null;
    this.customOpen = false;
    this.customCommand.value = this.renderedCustom;
    this.renderedTitle = '';
    this.testResult.hidden = true;
    this.render();
    this.titleTool.focus({ preventScroll: true });
  }

  // Show the state of a test: the sample message, the outcome, and a note. state is
  // running, passed, or failed. A result without a test shows no sample. The command
  // shows only once, under the list or in the custom command field.
  private showTest(state: 'running' | 'passed' | 'failed', outcome: string, detail = '', sample = true): void {
    this.testResult.className = state;
    this.testSample.textContent = `Sample message: ${this.titleSample}`;
    this.testSample.hidden = !sample;
    this.testOutcome.textContent = outcome;
    this.testDetail.textContent = detail;
    this.testDetail.hidden = !detail;
    this.testResult.hidden = false;
  }

  // titleType returns the agent type of a title tool, or empty for a title tool without
  // a model choice.
  private titleType(tool: string): string {
    return this.titleTools.find(candidate => candidate.id === tool)?.type ?? '';
  }

  // titleModelEdited reports a model or an effort of the saved title tool that is not
  // saved.
  // It compares the controls with the saved values that they showed last, not with the
  // newest settings. Thus a newer model from another view is no edit of this view.
  private titleModelEdited(): boolean {
    if (!this.renderedTitle) return false;
    const [tool = '', model = '', effort = ''] = this.renderedTitle.split('\n');
    if (!this.titleType(tool) || this.titleTool.value !== tool) return false;
    return this.titleModels.model !== model || this.titleModels.effort !== effort;
  }

  // The name of a title tool for a message.
  private titleToolName(tool: string): string {
    if (tool === 'custom') return 'Custom';
    return this.titleTools.find(candidate => candidate.id === tool)?.name ?? 'None';
  }

  // A selection in the list starts a title tool change. None saves at once. Each other
  // tool waits for Save and test, so that the user reads its note before its command
  // runs. A tool with a model choice shows its default model and effort. Custom opens its
  // command field with the saved command, if there is one. A selection of the saved tool
  // shows it again, with nothing to save. The view sends the custom command that it
  // shows, so the test runs that command, also after another view saves another one.
  private selectTitleTool(tool: string): void {
    if (tool !== 'custom') {
      this.customOpen = false;
      this.customCommand.value = this.renderedCustom;
      const defaults = this.titleTools.find(candidate => candidate.id === tool);
      if (tool !== 'none' && tool !== this.saved?.titleTool) {
        this.titlePending = tool;
        this.renderedTitle = '';
        this.titleModels.set(defaults?.type ?? '', defaults?.model ?? '', defaults?.effort ?? '');
        this.testResult.hidden = true;
        this.render();
        return;
      }
      this.titlePending = null;
      if (tool === this.saved?.titleTool) {
        this.render();
        return;
      }
      void this.setTitleTool(tool, '', defaults?.model ?? '', defaults?.effort ?? '');
      return;
    }
    this.titlePending = null;
    if (this.saved?.titleTool === 'custom') {
      this.customOpen = false;
      this.render();
      return;
    }
    this.renderedTitle = '';
    this.customOpen = true;
    this.testResult.hidden = true;
    this.render();
    this.customCommand.focus({ preventScroll: true });
  }

  // Save and test the command in the custom command field.
  private saveCustom(): void {
    const command = this.customCommand.value.trim();
    if (command) {
      void this.setTitleTool('custom', command);
      return;
    }
    this.testedTool = 'custom';
    this.showTest('failed', '✕ Enter a command for the custom title tool.', '', false);
    this.customCommand.focus({ preventScroll: true });
  }

  // Save a title tool. The server first tests each tool except None with the sample
  // message. A failed test saves nothing. Then the list shows the saved tool again, with
  // the error below it. A custom command that failed stays in its field, so that the
  // user can fix it. The list keeps Custom only when Custom is not saved.
  private async setTitleTool(tool: string, command = '', model = '', effort = ''): Promise<void> {
    const server = this.server();
    if (!server || !this.saved || this.busy) {
      this.render();
      return;
    }
    const name = this.titleToolName(tool);
    const before = { titleTool: this.saved.titleTool, titleCommand: this.saved.titleCommand };
    const visit = this.visits;
    this.busy = true;
    this.settingTool = this.testedTool = tool;
    this.render();
    if (tool !== 'none') this.showTest('running', `Testing ${name}. This can take up to 90 seconds.`);
    else this.testResult.hidden = true;
    try {
      const result = await this.send(server, { operation: 'title-tool-set', settings: { titleTool: tool, titleCommand: command, titleModel: model, titleEffort: effort } });
      this.renderedTitle = '';
      this.titlePending = null;
      if (tool === 'custom') this.customCommand.value = this.renderedCustom = result.settings.titleCommand;
      this.customOpen = false;
      this.saves.update(result.settings);
      if (tool !== 'none') this.showTest('passed', `✓ ${name} is configured. Its test made the title “${result.title}” from the sample message.`);
    } catch (error) {
      // Another change can save during the test. Read the settings, so that the list
      // shows the saved tool.
      const latest = await this.send(server, { operation: 'settings-get' }).catch(() => null);
      if (latest) this.saves.update(latest);
      const failed = failedTitleChange(tool, before, latest);
      this.customOpen = failed.customOpen;
      this.showTest('failed', `✕ ${errorMessage(error)}`, failed.detail, tool !== 'none');
      // The user left Settings during the test. The view keeps no entry of the change,
      // so a toast tells about the failure.
      if (visit !== this.visits) {
        this.discardCustom();
        this.report(titleToolNotSaved, errorMessage(error));
      }
    } finally {
      this.busy = false;
      this.settingTool = null;
      // The result stays below the tool that the list shows after the change. A pending
      // tool or a model edit that failed its test stays for another try, but only while
      // Settings is open. After a close, the controls show the saved values again.
      if (visit !== this.visits) {
        this.titlePending = null;
        this.renderedTitle = '';
      }
      this.testedTool = this.customOpen ? 'custom' : this.titlePending ?? this.saved?.titleTool ?? 'none';
      this.render();
      this.focusTitle(this.customOpen ? this.customCommand : this.titleTool);
    }
  }

  // Move focus to a title control at the end of a test, only when focus is not in
  // another field. A test can run for 90 seconds, and the user can type in another field
  // meanwhile. A blur there would save a partial value.
  private focusTitle(control: HTMLElement): void {
    const active = document.activeElement;
    if (!active || active === document.body || active === this.titleTool || this.titlePanel.contains(active)) control.focus({ preventScroll: true });
  }

  // Run the saved title tool once with the sample message. The test saves nothing. For
  // Custom, the view sends the saved command that the field shows.
  private async testTitleTool(): Promise<void> {
    const server = this.server();
    const tool = this.titleTool.value;
    if (!server || tool === 'none' || this.busy) return;
    const name = this.titleToolName(tool);
    const runNumber = ++this.titleRun;
    this.busy = true;
    this.testedTool = tool;
    this.showTitleTool();
    this.showTest('running', `Testing ${name}. This can take up to 90 seconds.`);
    try {
      const titleCommand = tool === 'custom' ? this.customCommand.value : '';
      // Test runs the saved model and effort. A changed model tests with Save and test.
      const titleModel = this.saved?.titleModel ?? '', titleEffort = this.saved?.titleEffort ?? '';
      const result = await this.send(server, { operation: 'title-test', settings: { titleTool: tool, titleCommand, titleModel, titleEffort } });
      if (runNumber === this.titleRun && tool === this.titleTool.value) {
        this.showTest('passed', `✓ Test passed. ${name} made the title “${result.title}” from the sample message.`);
      }
    } catch (error) {
      if (runNumber === this.titleRun && tool === this.titleTool.value) {
        this.showTest('failed', `✕ Test failed: ${errorMessage(error)}`, 'Sessions keep their current title when the tool fails.');
      }
    } finally {
      if (runNumber === this.titleRun) {
        this.busy = false;
        this.showTitleTool();
        this.focusTitle(this.titleTest);
      }
    }
  }

  private saveBase(): void {
    this.renderedBase = this.base.value;
    this.saveDefault('base', this.base.value || 'HEAD');
  }

  // An empty Port field selects the automatic port. Other text must be a whole number.
  // The port saves alone. Its error shows below the field.
  private savePort(): void {
    const port = parsePort(this.port.value);
    if (port === null) {
      this.portError.textContent = portRange;
      this.portError.hidden = false;
      return;
    }
    if (!this.saved) return;
    const visit = this.visits;
    const token = this.portField.begin();
    void this.saves.savePort(port).then(() => {
      if (this.portField.done(token, true)) this.portError.hidden = true;
      this.render();
    }, (error: unknown) => {
      if (!this.portField.done(token, false)) {
        if (visit !== this.visits) this.report(portNotSaved, errorMessage(error));
        return;
      }
      this.portError.textContent = errorMessage(error);
      this.portError.hidden = false;
    });
  }

  // A field of remote access saves alone, as Port does. The server checks the value and
  // saves the host name in lower case. A failed save keeps the text, with the error below
  // the field. Only a current save changes the error of its field. See FieldEdit. The
  // result tells if the field has no edit that failed to save.
  private saveRemoteField(field: RemoteField): Promise<boolean> {
    const text = field.input.value.trim();
    if (!this.saved || !field.edit.edited) return Promise.resolve(true);
    if (field.sending?.text === text) return field.sending.saved;
    const visit = this.visits;
    const token = field.edit.begin();
    const finish = (error?: unknown): boolean => {
      if (field.sending === sending) field.sending = null;
      if (!field.edit.done(token, error === undefined)) {
        if (error !== undefined && visit !== this.visits) this.report(remoteNotSaved, errorMessage(error));
      } else if (error === undefined) {
        field.error.hidden = true;
      } else {
        field.error.textContent = errorMessage(error);
        field.error.hidden = false;
      }
      this.render();
      return error === undefined;
    };
    const sending = { text, saved: this.saves.saveRemoteValue(field.key, text).then(() => finish(), (error: unknown) => finish(error ?? new Error('Unknown error'))) };
    field.sending = sending;
    return sending.saved;
  }

  // The switch of remote access saves at once and alone. It keeps the saved host name and
  // login. The press keeps the focus in a field, so a field with an edit did not save yet.
  // Turning the switch off saves first, so that no change of a value comes before it.
  //
  // Turning it on uses the values that the card shows at the click: the text of a field
  // with an edit, else the saved value. It first saves each field with an edit, and it
  // waits for a running save of a field. When a field keeps an edit that did not save,
  // the switch stays off, and the error of the field stays in view. When the saved values
  // then differ from the values at the click, also after a change in another view, the
  // switch stays off too. The fields then show the new values, and the error names them.
  // A second click turns remote access on for them.
  private async switchRemote(): Promise<void> {
    if (!this.saved || this.switchBusy) return;
    const visit = this.visits;
    const on = !this.saved.remoteOn;
    const shown = Object.fromEntries(this.remoteFields.map(field => [field.key, field.edit.edited ? remoteValue(field.key, field.input.value) : this.saved![field.key]])) as RemoteValues;
    this.switchBusy = true;
    this.remoteError.hidden = true;
    this.render();
    let error: unknown;
    let fieldNotSaved = false;
    if (on) {
      const saved = await Promise.all(this.remoteFields.map(field => this.saveRemoteField(field)));
      fieldNotSaved = saved.includes(false) || (visit === this.visits && this.remoteFields.some(field => field.edit.edited));
      if (fieldNotSaved) error = new Error(remoteFieldNotSaved);
    }
    if (error === undefined) {
      error = await this.saves.saveRemoteSwitch(on, shown).then(() => undefined, (cause: unknown) => cause ?? new Error('Unknown error'));
    }
    this.switchBusy = false;
    if (error !== undefined && visit !== this.visits) {
      this.report(remoteNotSaved, errorMessage(error));
    } else if (error !== undefined && !(fieldNotSaved && this.remoteFields.some(field => !field.error.hidden))) {
      // The error of a field that did not save explains why the switch stays off.
      this.remoteError.textContent = errorMessage(error);
      this.remoteError.hidden = false;
    }
    this.render();
  }

  private saveDefault<K extends keyof Defaults>(key: K, value: Defaults[K]): void {
    if (!this.saved) return;
    const visit = this.visits;
    void this.saves.saveDefault(key, value).then(() => {
      this.error.hidden = true;
      this.render();
    }, (error: unknown) => {
      // The user left Settings before the reply. The rejected default does not stay
      // pending, so a toast tells about it.
      if (visit !== this.visits) {
        this.saves.discardRejected();
        this.report(defaultNotSaved, errorMessage(error));
        this.render();
        return;
      }
      this.error.textContent = errorMessage(error);
      this.error.hidden = false;
    });
  }
}
