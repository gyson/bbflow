interface Actions {
  prefix: string;
  id: string;
  name: string;
  index: number;
  count: number;
  locked: boolean;
  edit(): void;
  move(offset: number): void;
  remove(): void;
  rename?: boolean;
}

// Prompts, groups and profiles have the same actions and order limits.
export function SettingsActions({ prefix, id, name, index, count, locked, edit, move, remove, rename }: Actions) {
  const label = rename ? 'Rename' : 'Edit';
  return (
    <div class="prompt-actions">
      <button type="button" id={`${prefix}-${rename ? 'rename' : 'edit'}-${id}`} aria-label={`${label} ${name}`}
        disabled={locked} onClick={edit}>{label}</button>
      <button type="button" id={`${prefix}-move-up-${id}`} aria-label={`Move up ${name}`}
        disabled={locked || index === 0} onClick={() => move(-1)}>↑</button>
      <button type="button" id={`${prefix}-move-down-${id}`} aria-label={`Move down ${name}`}
        disabled={locked || index === count - 1} onClick={() => move(1)}>↓</button>
      <button type="button" id={`${prefix}-remove-${id}`} aria-label={`Remove ${name}`}
        disabled={locked} onClick={remove}>Remove</button>
    </div>
  );
}
