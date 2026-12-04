import type { Terminal } from '@xterm/xterm';

// The on-screen keyboard of a phone has no Esc, Tab, Ctrl, or arrow keys. A terminal
// application needs them, for example to move in a list of choices. The key bar below
// a terminal has a button for each of these keys. The style sheet shows the bar only
// on a device whose main pointer is a finger.

export type Key = 'escape' | 'tab' | 'back-tab' | 'left' | 'up' | 'down' | 'right' | 'enter';

const arrows: Partial<Record<Key, string>> = { up: 'A', down: 'B', right: 'C', left: 'D' };
const plain: Partial<Record<Key, string>> = { escape: '\x1b', tab: '\t', 'back-tab': '\x1b[Z', enter: '\r' };

// Return the input of a key, as xterm.js sends it for the same key of a keyboard.
// applicationCursor is the cursor key mode of the terminal application (DECCKM).
export function keyData(key: Key, applicationCursor: boolean): string {
  const arrow = arrows[key];
  if (arrow) return (applicationCursor ? '\x1bO' : '\x1b[') + arrow;
  return plain[key] ?? '';
}

// Return the control character of one typed character: Ctrl with `c` gives 0x03. Other
// data stays as it is, for example a digit, a letter outside ASCII, a paste, or composed
// text.
export function controlData(data: string): string {
  if (data.length !== 1) return data;
  if (data === ' ') return '\x00';
  if (data === '?') return '\x7f';
  let code = data.charCodeAt(0);
  // A lowercase ASCII letter gives the control character of its capital letter. The
  // capital form of another letter can start with an ASCII letter, as for `ß`.
  if (code >= 0x61 && code <= 0x7a) code -= 0x20;
  // The characters from `@` to `_`, with the capital letters.
  return code >= 0x40 && code <= 0x5f ? String.fromCharCode(code & 0x1f) : data;
}

const keys: readonly { key: Key | 'control'; text: string; label: string }[] = [
  { key: 'escape', text: 'Esc', label: 'Escape' },
  { key: 'tab', text: 'Tab', label: 'Tab' },
  { key: 'back-tab', text: '⇧Tab', label: 'Shift+Tab' },
  { key: 'control', text: 'Ctrl', label: 'Control' },
  { key: 'left', text: '←', label: 'Left' },
  { key: 'up', text: '↑', label: 'Up' },
  { key: 'down', text: '↓', label: 'Down' },
  { key: 'right', text: '→', label: 'Right' },
  { key: 'enter', text: '⏎', label: 'Enter' },
];

// A held arrow key starts to repeat after repeatDelay, then repeats at each
// repeatInterval. Both times are in milliseconds.
const repeatDelay = 400;
const repeatInterval = 80;

// KeyBar fills bar with the key buttons of one terminal. view returns the terminal that
// gets the keys. The keys go through the input of xterm.js, so they have the path of
// typed keys. xterm.js sends no input while the input of the terminal is off.
//
// A tap sends its key when the finger goes up. A tap does not move the focus. Thus the
// on-screen keyboard stays as it is, shown or hidden, and the focus can stay in the
// message editor.
//
// Ctrl applies to the next typed character. It gives the focus to the terminal, so that
// the on-screen keyboard shows and the character goes to the terminal. Another tap on
// Ctrl, or a tap on another button of the bar, turns Ctrl off.
export class KeyBar {
  private readonly buttons: HTMLButtonElement[] = [];
  private readonly control: HTMLButtonElement;
  private armed = false;
  private timer: ReturnType<typeof setTimeout> | undefined;
  // The key whose hold repeated. The click at the end of that hold sends no other key.
  // A hold that ends without a click clears it, so the next tap sends its key.
  private repeated: HTMLButtonElement | undefined;

  constructor(private readonly bar: HTMLElement, private readonly view: () => Terminal | null) {
    let control: HTMLButtonElement | undefined;
    for (const { key, text, label } of keys) {
      const button = document.createElement('button');
      button.type = 'button';
      button.textContent = text;
      button.setAttribute('aria-label', label);
      bar.append(button);
      this.buttons.push(button);
      if (key === 'control') {
        control = button;
        button.setAttribute('aria-pressed', 'false');
        button.onclick = () => this.arm(!this.armed);
        continue;
      }
      button.onclick = () => {
        if (this.repeated !== button) this.send(key);
        this.repeated = undefined;
      };
      if (!arrows[key]) continue;
      // True from the release of the finger on the key. The browser then sends a click.
      let released = false;
      button.onpointerdown = () => {
        this.stop();
        this.repeated = undefined;
        released = false;
        const repeat = () => {
          this.repeated = button;
          this.send(key);
          this.timer = setTimeout(repeat, repeatInterval);
        };
        this.timer = setTimeout(repeat, repeatDelay);
      };
      button.addEventListener('pointerup', () => {
        this.stop();
        released = true;
      });
      // The browser canceled the touch, or the pointer left the key before its release.
      // No click comes for this hold.
      const leave = (): void => {
        this.stop();
        if (!released && this.repeated === button) this.repeated = undefined;
      };
      button.addEventListener('pointercancel', () => {
        released = false;
        leave();
      });
      button.addEventListener('pointerleave', leave);
    }
    if (!control) throw new Error('The key bar has no Ctrl key.');
    this.control = control;
    // The default action of mousedown moves the focus to the button. The browser sends
    // this event for a touch too.
    bar.addEventListener('mousedown', event => event.preventDefault());
    // A long touch must not open the menu of the browser while a key repeats.
    bar.addEventListener('contextmenu', event => event.preventDefault());
    this.setEnabled(false);
  }

  // The keys are on while the terminal takes input.
  setEnabled(enabled: boolean): void {
    for (const button of this.buttons) button.disabled = !enabled;
    if (!enabled) {
      this.stop();
      this.arm(false);
    }
  }

  // Put one more button at the end of the bar, and return it. The button is not a key
  // of the terminal, so setEnabled does not change it. As a key does, its tap turns
  // Ctrl off and does not move the focus. run can move the focus.
  add(text: string, label: string, run: () => void): HTMLButtonElement {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = text;
    button.setAttribute('aria-label', label);
    button.onclick = () => {
      this.arm(false);
      run();
    };
    this.bar.append(button);
    return button;
  }

  // Return the data to send for typed data of the terminal. Ctrl applies to one
  // character and goes off with each typed data.
  typed(data: string): string {
    if (!this.armed) return data;
    this.arm(false);
    return controlData(data);
  }

  private arm(armed: boolean): void {
    this.armed = armed;
    this.control.setAttribute('aria-pressed', String(armed));
    if (armed) this.view()?.focus();
  }

  private send(key: Key): void {
    this.arm(false);
    const view = this.view();
    view?.input(keyData(key, view.modes.applicationCursorKeysMode));
  }

  private stop(): void {
    clearTimeout(this.timer);
    this.timer = undefined;
  }
}
