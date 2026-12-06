import { element } from './dom.js';
import { ModelPicker } from './model-choice.js';
import { getPlugin, hasFirstMessage, hasModels, hasPermissions, hasSession, loadPlugins, onPluginsChanged, PreviewRequester } from './plugins.js';
import { call, errorMessage } from './protocol.js';
import { fillToolMenu } from './tool-menu.js';
import type { PreparedSession, ServerInfo, Tool } from './protocol.js';

export class PreparationEditor {
  private readonly panel = element('preparation', HTMLElement);
  private readonly form = element('launch-form', HTMLFormElement);
  // The name is a field in the toolbar, in the place of the session title.
  private readonly name = element('launch-name', HTMLInputElement);
  private readonly tool = element('launch-tool', HTMLSelectElement);
  private readonly worktree = element('launch-worktree', HTMLInputElement);
  private readonly worktreeOption = element('launch-worktree-option', HTMLElement);
  // A sub-session draft chooses the workspace of its parent or a new worktree. The draft
  // of a fork chooses the workspace of its source or a new worktree. Both choices set
  // the worktree checkbox, which the save reads.
  private readonly place = element('launch-place', HTMLElement);
  private readonly placeTitle = element('launch-place-title', HTMLElement);
  private readonly placeParent = element('launch-place-parent', HTMLInputElement);
  private readonly placeParentLabel = element('launch-place-parent-label', HTMLElement);
  private readonly placeHelp = element('launch-place-help', HTMLElement);
  private readonly placeWorktree = element('launch-place-worktree', HTMLInputElement);
  private readonly parentPath = element('launch-parent-path', HTMLElement);
  private readonly base = element('launch-base', HTMLInputElement);
  private readonly branch = element('launch-branch', HTMLInputElement);
  private readonly options = element('worktree-options', HTMLElement);
  private readonly repository = element('launch-repository', HTMLElement);
  private readonly error = element('launch-error', HTMLElement);
  private readonly command = element('launch-command', HTMLElement);
  private readonly models: ModelPicker;
  private readonly previewReq = new PreviewRequester();
  // The tools of Settings that are on, when the draft opened.
  private tools: Tool[] = [];
  // All tools of Settings then, also a tool that is off. A draft keeps such a tool.
  private settingsTools: Tool[] = [];
  private session: PreparedSession | null = null;
  private edits = 0;
  private saved = 0;
  private saving: Promise<void> | undefined;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private inspecting = 0;
  private inspection: Promise<void> | undefined;
  private checking = false;
  private available = false;
  private blocked = false;
  private archived = false;
  // previewProblem blocks Start when a plugin is missing or options fail validation.
  private previewProblem = '';
  // needsReview blocks Start when an updated plugin changed permission/option args on
  // an existing draft, until the user reviews and accepts the new command.
  private needsReview = false;
  // A sub-session can start in the parent workspace only after the first terminal of the
  // parent started. Before that, the parent has no launch workspace.
  private parentReady = true;
  // The number of opens, closes, and stops of the editor. An open ends without a change
  // of the form when a later one came during its wait.
  private turns = 0;

  constructor(private readonly host: {
    server(): ServerInfo | null;
    changed(session: PreparedSession): void;
    // The user asked for the start from the form, with Enter in a field.
    start(): void;
    // The form can start now, or cannot.
    controls(): void;
  }) {
    // The draft shows no notes about the model list. Settings shows them.
    this.models = new ModelPicker('launch', { server: () => this.host.server(), changed: () => this.changed(), quiet: true, launch: true });
    this.form.oninput = this.name.oninput = () => this.changed();
    // Enter in the name completes the edit. It does not start the session.
    this.name.onkeydown = event => { if (event.key === 'Enter' && !event.isComposing) this.name.blur(); };
    this.worktree.onchange = () => { this.options.hidden = !this.worktree.checked; this.changed(); };
    this.placeParent.onchange = this.placeWorktree.onchange = () => {
      this.worktree.checked = this.placeWorktree.checked;
      this.options.hidden = !this.worktree.checked;
      this.changed();
      this.controls();
    };
    // Enter in a text field of the form starts the session. The form has no button of
    // its own, because the button of the message editor starts the session.
    this.form.onsubmit = event => event.preventDefault();
    this.form.onkeydown = event => {
      if (event.key !== 'Enter' || event.isComposing || !(event.target instanceof HTMLInputElement) || event.target.type !== 'text') return;
      event.preventDefault();
      this.host.start();
    };
    window.addEventListener('beforeunload', event => { if (this.unsaved) event.preventDefault(); });
    onPluginsChanged(() => {
      if (this.visible && this.session?.preparation) this.preview();
    });
  }

  // True when the server has not saved the latest edit.
  get unsaved(): boolean { return this.edits !== this.saved; }

  get visible(): boolean { return !this.panel.hidden; }

  // True when the choices of the form allow a start. An action of the view does not
  // count, because the start is such an action.
  private get startable(): boolean {
    return !this.archived && !this.checking && !this.previewProblem && !this.needsReview && !!this.session &&
      !(this.worktree.checked && !this.available) &&
      !(!!this.session.parentId && !this.worktree.checked && !this.parentReady);
  }

  // True when the draft can start now. The button of the message editor starts it.
  get canStart(): boolean { return this.visible && this.startable; }

  // The text of that button. An archived draft cannot start.
  get startLabel(): string { return this.archived ? 'Restore before starting' : 'Start session'; }

  // What the start does with the message of the editor. Settings has this choice for
  // each plugin tool that supports firstMessage: pass it in the startup command, or keep
  // it in the editor. A custom tool, Shell, and plugins without firstMessage stay manual.
  get delivery(): 'argument' | 'manual' {
    if (!this.tool.value) return 'manual';
    const tool = this.settingsTools.find(tool => tool.id === this.tool.value);
    if (tool) return tool.firstMessage;
    return hasFirstMessage(getPlugin(this.session?.preparation?.toolType ?? '')) ? 'argument' : 'manual';
  }

  // Save the form and return its draft for a start.
  async starting(): Promise<PreparedSession> {
    await this.flush();
    if (!this.session || !this.canStart) throw new Error('This draft cannot start now.');
    return this.session;
  }

  // Stop an open that still waits. The form stays as it is. The view calls it when it
  // leaves, because an open of another view can replace the open of a draft.
  stopOpen(): void { this.turns++; }

  // Hide the form unless it shows the draft of this session. The view calls it when it
  // selects a session. The form and its Start session button thus never show for
  // another session than the selected one, also when the open of that session fails.
  // The form keeps its draft, so that a save that still waits completes.
  showOnly(session: string): void {
    if (this.session?.id === session) return;
    this.show(false);
    this.inspecting++;
  }

  // The form and the name field show together.
  private show(visible: boolean): void {
    this.panel.hidden = this.name.hidden = !visible;
  }

  // The open reads all of its data before it changes the form. A stopped or failed open
  // thus leaves the form of an earlier draft complete. The open ends when the form
  // shows. The check of the workspace continues, and Start session is off until it ends.
  async open(session: PreparedSession): Promise<void> {
    const turn = ++this.turns;
    await this.flush();
    const server = this.host.server(); if (turn !== this.turns || !server || !session.preparation) return;
    const sub = !!session.parentId;
    // The session whose workspace the draft can use: the parent of a sub-session, or the
    // source of a fork.
    const origin = session.parentId || session.forkSource;
    const [settings, parent] = await Promise.all([
      call(server, { operation: 'settings-get' }),
      origin ? call(server, { operation: 'session-config', session: origin }) : undefined,
      loadPlugins(server),
    ]);
    if (turn !== this.turns) return;
    this.session = session; this.edits = this.saved = 0;
    this.previewProblem = '';
    this.needsReview = false;
    this.error.hidden = true;
    const p = session.preparation;
    this.name.value = session.title;
    // A tool that is off is not a choice. A draft that chose it before keeps its copy. The
    // plugin tools come first, then a line, then the custom tools.
    const tools = settings.tools.filter(tool => tool.enabled);
    fillToolMenu(this.tool, settings.tools, !settings.shellOff);
    if (p.toolId && !tools.some(tool => tool.id === p.toolId)) {
      const saved = new Option(`${p.toolName} (saved command)`, p.toolId);
      saved.disabled = true;
      this.tool.add(saved);
    } else if (!p.toolId && settings.shellOff) {
      const shell = new Option('Shell (off)', '');
      shell.disabled = true;
      this.tool.add(shell);
    }
    this.tool.value = p.toolId;
    this.tools = tools;
    this.settingsTools = settings.tools;
    this.models.set(p.toolType, p.model, p.effort, p.permission);
    // A newly selected tool brings its default model, effort, and permission mode.
    this.tool.onchange = () => {
      const tool = this.selectedTool();
      this.models.set(tool?.type ?? '', tool?.model ?? '', tool?.effort ?? '', tool?.permission ?? '');
      this.changed();
    };
    this.worktree.checked = p.worktree;
    // A sub-session and a fork have the two workspace choices in place of the worktree
    // checkbox.
    this.worktreeOption.hidden = !!origin;
    this.place.hidden = this.placeTitle.hidden = !origin;
    const shared = sub ? 'parent' : 'source';
    this.placeParentLabel.textContent = sub ? 'Parent workspace' : 'Source workspace';
    this.placeHelp.textContent = `In the ${shared} workspace, both sessions change the same files.`;
    this.placeParent.checked = !p.worktree;
    this.placeWorktree.checked = p.worktree;
    this.parentReady = true;
    this.parentPath.textContent = '';
    if (parent) {
      this.parentReady = !!parent.run;
      this.parentPath.textContent = !this.parentReady ? 'Start the parent session first. Its workspace is not set yet.'
        : parent.worktree ? `⑂ ${parent.worktree.branch} · ${parent.workspace}` : parent.workspace;
    }
    this.base.value = p.base;
    this.branch.value = p.branch;
    this.options.hidden = !p.worktree;
    this.show(true);
    this.preview();
    void this.inspect();
  }

  async close(): Promise<void> {
    this.turns++;
    this.previewReq.cancel();
    await this.flush(); this.show(false); this.session = null; this.inspecting++;
  }

  controls(blocked = this.blocked, archived = this.archived): void {
    this.blocked = blocked;
    this.archived = archived;
    for (const field of this.form.querySelectorAll<HTMLInputElement | HTMLSelectElement>('input,select')) field.disabled = blocked;
    this.models.disabled = this.name.disabled = blocked;
    this.worktree.disabled = this.placeWorktree.disabled = blocked || !this.available;
    this.placeParent.disabled = blocked || !this.parentReady;
    this.host.controls();
  }

  private inspect(): Promise<void> {
    return this.inspection = this.inspectWorkspace();
  }

  private async inspectWorkspace(): Promise<void> {
    const token = ++this.inspecting, server = this.host.server();
    if (!server) return;
    this.checking = true; this.available = false; this.controls(); this.repository.textContent = 'Checking workspace…';
    try {
      const info = await call(server, { operation: 'workspace-inspect', workspace: this.session?.workspace ?? '' });
      if (token !== this.inspecting) return;
      this.available = info.available;
      this.repository.textContent = info.available ?
        `${info.branch || 'Detached HEAD'} · ${info.head.slice(0, 8)}. A worktree gets only committed files.` : info.reason;
    } catch (error) { if (token === this.inspecting) this.repository.textContent = errorMessage(error); }
    if (token === this.inspecting) { this.checking = false; this.controls(); }
  }

  // The tool of the tool menu. A removed tool has only the snapshot of the draft.
  private selectedTool(): Tool | undefined {
    return this.tools.find(tool => tool.id === this.tool.value);
  }

  // preview asks the server's tool-preview RPC for the exact command that the launch
  // submits, and blocks Start when the draft's plugin is missing or changed option args.
  private preview(): void {
    const p = this.session?.preparation;
    if (!p) return;
    let type = p.toolType;
    let base = p.command;
    if (this.tool.value !== p.toolId) {
      const tool = this.selectedTool();
      type = tool?.type ?? '';
      base = tool?.command ?? '';
    }
    if (!type || type === 'custom') {
      this.previewReq.cancel();
      this.previewProblem = '';
      this.needsReview = false;
      this.command.textContent = base || '(no startup command)';
      this.error.hidden = true;
      this.host.controls();
      return;
    }
    const plugin = getPlugin(type);
    if (!plugin || !hasSession(plugin)) {
      this.previewReq.cancel();
      this.needsReview = false;
      this.previewProblem = plugin
        ? `${plugin.name} does not support interactive sessions. Choose another tool before starting.`
        : `Plugin "${type}" is not installed. Choose another tool before starting.`;
      this.command.textContent = base || '(plugin unavailable)';
      this.showError(this.previewProblem);
      this.host.controls();
      return;
    }
    const model = hasModels(plugin) ? this.models.model : '';
    const effort = hasModels(plugin) ? this.models.effort : '';
    const permission = hasPermissions(plugin) ? this.models.permission : '';
    this.command.textContent = base || '(no startup command)';
    this.previewReq.request(
      this.host.server(),
      { toolType: type, base, model, effort, permission },
      reply => {
        if (!this.session?.preparation) return;
        const current = this.session.preparation;
        if (reply.command) this.command.textContent = reply.command;
        if (reply.error) {
          this.previewProblem = reply.error;
          this.needsReview = false;
          this.showError(reply.error);
          this.host.controls();
          return;
        }
        this.previewProblem = '';
        const sameChoice = this.tool.value === current.toolId &&
          model === current.model && effort === current.effort && permission === current.permission;
        if (sameChoice && current.resolvedOptions !== undefined) {
          const expected = current.resolvedOptions
            ? `${current.command.replace(/ +$/, '')} ${current.resolvedOptions}`
            : current.command;
          if (reply.command !== expected) {
            this.needsReview = true;
            this.showReviewPrompt();
            this.host.controls();
            return;
          }
        }
        this.needsReview = false;
        this.error.hidden = true;
        this.host.controls();
      },
      0,
    );
  }

  private showReviewPrompt(): void {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'link-button';
    button.textContent = 'Accept updated command';
    button.onclick = () => {
      this.needsReview = false;
      this.edits++;
      void this.flush().then(() => this.preview(), () => {});
    };
    this.error.replaceChildren(
      document.createTextNode('The plugin changed the command options for this draft. Review the command above before starting. '),
      button,
    );
    this.error.hidden = false;
  }

  private changed(): void {
    this.preview();
    this.edits++;
    clearTimeout(this.timer);
    this.timer = setTimeout(() => { void this.flush().catch(() => {}); }, 400);
  }

  // Show why the draft cannot save or start. The app also uses it after a start fails.
  showError(error: unknown, lead = ''): void { this.error.textContent = lead + errorMessage(error); this.error.hidden = false; }

  // A save waits for the check of the workspace. A draft without an edit has nothing to
  // save, so the view can leave it during the check.
  async flush(): Promise<void> {
    clearTimeout(this.timer);
    if (this.saving) { await this.saving; return this.flush(); }
    if (this.edits === this.saved) return;
    const inspection = this.inspection;
    await inspection;
    // A new check or another save can start during the wait.
    if (inspection !== this.inspection || this.saving) return this.flush();
    const session = this.session, server = this.host.server();
    if (!session?.preparation || !server) throw new Error('Cannot save launch settings while disconnected.');
    this.saving = (async () => {
      while (this.edits !== this.saved) {
        const version = this.edits;
        const preparation = { revision: session.preparation!.revision, toolId: this.tool.value,
          model: this.models.model, effort: this.models.effort, permission: this.models.permission,
          worktree: this.worktree.checked, base: this.base.value, branch: this.branch.value };
        const updated = await call(server, { operation: 'session-config', session: session.id,
          preparation, name: this.name.value });
        if (!updated.preparation) throw new Error("Session preparation is missing.");
        session.preparation = updated.preparation;
        session.title = updated.title; session.workspace = updated.workspace; session.projectId = updated.projectId;
        this.saved = version; this.host.changed(updated);
      }
      if (!this.previewProblem && !this.needsReview) this.error.hidden = true;
    })();
    try { await this.saving; }
    catch (error) { this.showError(error, 'Launch settings not saved. '); throw error; }
    finally { this.saving = undefined; }
  }
}
