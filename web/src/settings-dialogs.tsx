import type { ComponentChildren } from 'preact';

interface EditorProps {
  kind: 'profile' | 'prompt' | 'prompt-group';
  title: string;
  submit: string;
  busy: boolean;
  error: string;
  save(): void;
  close(): void;
  children: ComponentChildren;
}

export function SettingsEditor({ kind, title, submit, busy, error, save, close, children }: EditorProps) {
  const group = kind === 'prompt-group';
  const prefix = group ? kind : `${kind}-editor`;
  return (
    <form id={group ? 'prompt-group-form' : prefix} class="tool-editor" noValidate onSubmit={event => { event.preventDefault(); save(); }}>
      <div class="dialog-heading">
        <h2 id={`${prefix}-title`}>{title}</h2>
        <button type="button" id={`${kind}-close`} class="text-button" aria-label={`Close the ${group ? 'group' : kind} editor`}
          disabled={busy} onClick={close}>✕</button>
      </div>
      {children}
      <p id={`${prefix}-error`} class="form-error" role="alert" hidden={!error}>{error}</p>
      <div class="tool-editor-actions">
        <button id={`${kind}-cancel`} type="button" disabled={busy} onClick={close}>Cancel</button>
        <button id={`${kind}-submit`} type="submit" class="primary" disabled={busy}>{submit}</button>
      </div>
    </form>
  );
}

interface RemovalProps {
  kind: 'profile' | 'prompt' | 'prompt-group';
  title?: string;
  danger?: boolean;
  close(): void;
  remove(): void;
  children: ComponentChildren;
}

export function ConfirmRemoval({ kind, title, danger, close, remove, children }: RemovalProps) {
  const name = kind === 'prompt-group' ? 'group' : kind;
  const prefix = `${kind}-remove`;
  return (
    <form id={`${prefix}-form`} onSubmit={event => { event.preventDefault(); remove(); }}>
      <div class="dialog-heading">
        <h2 id={`${prefix}-title`}>{title ?? `Remove this ${name}?`}</h2>
        <button type="button" id={`cancel-${prefix}`} class="text-button" aria-label={`Close remove ${name}`} onClick={close}>✕</button>
      </div>
      {children}
      <button id={`${prefix}-submit`} type="submit" class={danger ? 'primary danger-action' : 'primary'}>Remove {name}</button>
    </form>
  );
}

// ModelPicker owns the menus and their values after the first render.
export function ModelFields({ prefix }: { prefix: 'profile' | 'title' }) {
  const profile = prefix === 'profile';
  return (
    <div id={`${prefix}-models`} class="model-fields" hidden>
      <div class="model-field">
        <label for={`${prefix}-model`}>Model</label>
        <select id={`${prefix}-model`} />
        <input id={`${prefix}-model-other`} maxLength={200} spellcheck={false} autoComplete="off"
          placeholder="Type the full model name" aria-label={profile ? 'Model name' : 'Title model name'} hidden />
        <p class="model-help">
          <span id={`${prefix}-model-help`} /> <button type="button" id={`${prefix}-model-refresh`} class="link-button">Refresh list</button>
        </p>
      </div>
      <div class="model-field">
        <label for={`${prefix}-effort`}>Thinking effort</label>
        <select id={`${prefix}-effort`} />
        <p id={`${prefix}-effort-help`} class="model-help" />
      </div>
      {profile && <div class="model-field">
        <label for="profile-permission">Permissions</label>
        <select id="profile-permission" />
      </div>}
    </div>
  );
}
