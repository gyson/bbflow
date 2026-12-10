import { getPlugin } from './plugins.js';
import type { Tool } from './protocol.js';

// A choice of a tool menu. The empty ID is Shell.
export interface ToolChoice { id: string; name: string }

// compareNames orders names without regard to case.
export const compareNames = (a: string, b: string) => a.localeCompare(b, undefined, { sensitivity: 'base' });
const byName = (a: ToolChoice, b: ToolChoice) => compareNames(a.name, b.name);

// toolChoices returns the choices of a tool menu: the tools that are on, with Shell
// when it is on, sorted by name.
export function toolChoices(tools: readonly Tool[], shellOn: boolean): ToolChoice[] {
  const choices: ToolChoice[] = tools.filter(tool => tool.enabled).map(tool => ({ id: tool.id, name: tool.name }));
  if (shellOn) choices.push({ id: '', name: 'Shell' });
  return choices.sort(byName);
}

// modeTools returns the tools of a session mode. A chat offers only the tools whose
// plugin has chat.
export function modeTools(tools: readonly Tool[], chat: boolean): Tool[] {
  return chat ? tools.filter(tool => !!getPlugin(tool.type)?.chat) : [...tools];
}

// fillToolMenu shows the choices in a menu.
export function fillToolMenu(menu: HTMLSelectElement, tools: readonly Tool[], shellOn: boolean): void {
  menu.replaceChildren(...toolChoices(tools, shellOn).map(choice => new Option(choice.name, choice.id)));
}

// sortedBuiltins returns the plugin tools (and Shell) sorted by name, for Settings.
export function sortedBuiltins<T extends ToolChoice>(tools: readonly T[]): T[] {
  return [...tools].sort(byName);
}
