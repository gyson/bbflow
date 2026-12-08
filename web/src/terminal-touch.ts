import type { IDisposable, Terminal } from '@xterm/xterm';

// xterm.js scrolls on a wheel event and on a drag of its scroll bar. It does not scroll
// on a finger drag. touchScroll makes a vertical finger drag scroll the terminal with the
// finger, and continue with a glide after a fast release.

// A finger must move this distance before its drag has a direction, in CSS pixels.
const slop = 8;

// Return the direction of a drag from its movement since the touch started: 'y' for a
// vertical drag and 'x' for a horizontal drag. A movement shorter than the slop has no
// direction yet. A drag keeps its first direction.
export function dragAxis(dx: number, dy: number): 'x' | 'y' | undefined {
  if (Math.max(Math.abs(dx), Math.abs(dy)) < slop) return undefined;
  return Math.abs(dy) > Math.abs(dx) ? 'y' : 'x';
}

// A view can be lower than its terminal and show a part of the rows. Return the scroll
// position of such a view after a finger movement, and the distance that the view did
// not use. top is the position now, and max is the last position. A finger that moves
// down shows earlier rows. At the end of the view in that direction, the position stays
// and the drag scrolls the history with the distance that is left.
export function clipDrag(top: number, max: number, distance: number): { top: number; distance: number } {
  const next = Math.max(0, Math.min(max, top - distance));
  // The browser can round the position that the page reads.
  if (Math.abs(next - top) < 1) return { top, distance };
  return { top: next, distance: distance - (top - next) };
}

// A sample of a finger position: the time in milliseconds and the vertical position in
// CSS pixels.
export interface Sample { time: number; y: number; }

// The speed of a glide becomes this part of its value in each millisecond. This is the
// rate of a regular scroll view on iOS.
const decay = 0.998;
// A glide starts and continues above this speed, in pixels for each millisecond.
const minSpeed = 0.05;
// The release speed uses the samples of this time before the release, in milliseconds.
const sampleTime = 100;
// A finger that rested for this time before the release starts no glide.
const restTime = 60;

// Return the samples that the release speed can use, with the new sample last.
export function addSample(samples: Sample[], sample: Sample): Sample[] {
  return [...samples.filter(item => sample.time - item.time <= sampleTime), sample];
}

// Return the speed of the finger at its release, in pixels for each millisecond. A
// positive speed moves down. A slow or rested finger gives 0.
export function releaseSpeed(samples: Sample[], time: number): number {
  const recent = samples.filter(item => time - item.time <= sampleTime);
  const first = recent[0], last = recent.at(-1);
  if (!first || !last || last.time === first.time || time - last.time > restTime) return 0;
  const speed = (last.y - first.y) / (last.time - first.time);
  return Math.abs(speed) < minSpeed ? 0 : speed;
}

// Return the distance of a glide in the elapsed milliseconds, and its speed after
// them. The speed is 0 when the glide ends.
export function glide(speed: number, elapsed: number): { distance: number; speed: number } {
  const factor = Math.pow(decay, elapsed);
  const next = speed * factor;
  return { distance: speed * (factor - 1) / Math.log(decay), speed: Math.abs(next) < minSpeed ? 0 : next };
}

// Return the whole rows in a drag distance, and the rest of the distance for the next
// movement. rest is the rest of the earlier movements. All distances are in CSS pixels.
// A positive distance moves down.
export function rowSteps(rest: number, distance: number, cell: number): { rows: number; rest: number } {
  if (!(cell > 0)) return { rows: 0, rest: 0 };
  const total = rest + distance;
  // Give 0 and not -0 for a small upward movement.
  const rows = Math.trunc(total / cell) || 0;
  return { rows, rest: total - rows * cell };
}

// Limit the rows of a drag to the rows that the history has. rows and rest are the
// result of rowSteps. earlier is the count of history rows above the view, and later is
// the count of rows below it. At the end of the history in the direction of the drag,
// the rest is 0, because no row can show in the shift.
export function limitSteps(rows: number, rest: number, earlier: number, later: number): { rows: number; rest: number } {
  if (rows >= earlier && (rows > 0 || rest > 0)) return { rows: earlier, rest: 0 };
  if (-rows >= later && (rows < 0 || rest < 0)) return { rows: -later || 0, rest: 0 };
  return { rows, rest };
}

// The time of the movement to a whole row after a drag, in milliseconds.
const settleTime = 120;

// RowShift moves the rows of a terminal by a part of a row. xterm.js shows only whole
// rows, so a drag between two rows shows its rest as this shift. Thus the rows follow
// the finger.
//
// xterm.js draws the rows of a scroll in an animation frame. The shift of a scroll waits
// for that render, so that the rows and the shift change in the same frame. A scroll in
// an animation frame, as in a glide, draws its rows in the next frame. Thus each shift of
// a glide waits for the next frame.
class RowShift {
  private terminal: Terminal | null = null;
  private screen: HTMLElement | null = null;
  private listener: IDisposable | null = null;
  // A scroll waits for its render.
  private rendering = false;
  // The shift to show next. settle is true for the movement to a whole row.
  private next: { distance: number; settle: boolean } | null = null;
  private animation: Animation | null = null;
  // The shift in CSS pixels. A positive shift moves the rows down.
  private distance = 0;

  // Return the shift of the terminal. A shift of another terminal does not apply.
  of(terminal: Terminal | null): number {
    return terminal && terminal === this.terminal ? this.distance : 0;
  }

  // Set the shift after a movement. scrolled is true when the movement scrolled rows.
  // A shift in a glide waits for the next frame, where flush shows it.
  set(terminal: Terminal, screen: HTMLElement, distance: number, scrolled: boolean, gliding: boolean): void {
    this.attach(terminal, screen);
    this.animation?.cancel();
    this.animation = null;
    this.distance = distance;
    if (scrolled) this.rendering = true;
    this.next = { distance, settle: false };
    if (!gliding) this.flush();
  }

  // Show the next shift, unless it waits for the render of a scroll.
  flush(): void {
    if (this.rendering || !this.next) return;
    const next = this.next;
    this.next = null;
    if (next.settle) this.ease(next.distance);
    else this.draw(next.distance);
  }

  // Move the rows to the nearest whole row, and remove the shift with a short
  // animation.
  settle(): void {
    const terminal = this.terminal, screen = this.screen;
    if (!terminal || !screen || !this.distance) return;
    const cell = screen.clientHeight / terminal.rows;
    const buffer = terminal.buffer.active;
    const near = cell > 0 ? Math.round(this.distance / cell) || 0 : 0;
    const step = limitSteps(near, 0, buffer.viewportY, buffer.baseY - buffer.viewportY);
    this.next = { distance: this.distance - step.rows * cell, settle: true };
    this.distance = 0;
    if (step.rows) {
      terminal.scrollLines(-step.rows);
      this.rendering = true;
    }
    this.flush();
  }

  // Remove the shift at once.
  clear(): void {
    this.listener?.dispose();
    this.animation?.cancel();
    this.draw(0);
    this.terminal = this.screen = this.listener = this.next = this.animation = null;
    this.rendering = false;
    this.distance = 0;
  }

  private attach(terminal: Terminal, screen: HTMLElement): void {
    if (terminal === this.terminal && screen === this.screen) return;
    this.clear();
    this.terminal = terminal;
    this.screen = screen;
    this.listener = terminal.onRender(() => {
      this.rendering = false;
      this.flush();
    });
  }

  // Remove a shift of distance with an animation. The shift is 0 after it.
  private ease(distance: number): void {
    this.draw(0);
    if (!this.screen || !distance || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    this.animation = this.screen.animate([{ transform: `translateY(${distance}px)` }, { transform: 'none' }], { duration: settleTime, easing: 'ease-out' });
  }

  private draw(distance: number): void {
    if (this.screen) this.screen.style.transform = distance ? `translateY(${distance}px)` : '';
  }
}

// touchScroll makes a one-finger vertical drag in container scroll the terminal in it.
// view returns the terminal that the container shows. The container keeps its place
// across terminals, so one call is sufficient. The style sheet stops the vertical pan of
// the browser in the terminal. A horizontal drag does not scroll here. The returned
// function stops a glide and removes the shift. Call it when typed input shows the
// cursor row, so that the glide does not move the view again.
//
// A container that is lower than its terminal shows a part of the rows. A drag first
// moves that part. At its end, the drag continues with the distance that is left, as
// follows.
//
// A drag scrolls the history rows of the view. The frames of the server draw an
// alternate screen on the screen rows of the normal buffer, so a view always has its
// history. The rows follow the finger: a part of a row shows as a shift of the rows. At
// the end of a drag or a glide, the rows move to the nearest whole row.
//
// When the terminal application asked for mouse reports, a drag has the effect of a
// mouse wheel in xterm.js. xterm.js then sends one wheel report for each row. Such a
// drag has no glide and no shift, so that the application gets reports only for the
// rows that the finger passes.
//
// A vertical drag and a touch that stops a glide are not taps. The browser follows a
// touch that it takes as a tap with a click. Then xterm.js gives the focus to its
// input, and a phone shows its keyboard. Thus the end of such a touch is canceled,
// and the browser sends no click.
export function touchScroll(container: HTMLElement, view: () => Terminal | null): () => void {
  let drag: { id: number; target: Element; x: number; y: number; axis: 'x' | 'y' | undefined; stopped: boolean; rest: number; samples: Sample[] } | null = null;
  // The animation frame of a glide. It is 0 when no glide moves.
  let frame = 0;
  const shift = new RowShift();

  // The mouse wheel of a terminal scrolls its history when no mouse reports are on.
  const scrollsHistory = (terminal: Terminal) => terminal.modes.mouseTrackingMode === 'none';

  // Scroll by a finger movement, or by a frame of a glide when gliding is true. A finger
  // that moves down shows earlier rows. Return the rest of the distance.
  const scroll = (target: Element, x: number, y: number, rest: number, distance: number, gliding = false): number => {
    const terminal = view();
    const screen = container.querySelector<HTMLElement>('.xterm-screen');
    if (!terminal || !screen) return 0;
    const shown = clipDrag(container.scrollTop, container.scrollHeight - container.clientHeight, distance);
    if (shown.top !== container.scrollTop) container.scrollTop = shown.top;
    const step = rowSteps(rest, shown.distance, screen.clientHeight / terminal.rows);
    if (scrollsHistory(terminal)) {
      const buffer = terminal.buffer.active;
      const limited = limitSteps(step.rows, step.rest, buffer.viewportY, buffer.baseY - buffer.viewportY);
      if (limited.rows) terminal.scrollLines(-limited.rows);
      shift.set(terminal, screen, limited.rest, limited.rows !== 0, gliding);
      return limited.rest;
    }
    // A report scrolls no row of the view, so the view has no shift.
    shift.clear();
    // xterm.js handles each wheel event of one line as one row.
    const deltaY = step.rows > 0 ? -1 : 1;
    for (let row = 0; row < Math.abs(step.rows); row++) {
      target.dispatchEvent(new WheelEvent('wheel', { deltaY, deltaMode: WheelEvent.DOM_DELTA_LINE, clientX: x, clientY: y, bubbles: true, cancelable: true }));
    }
    return step.rest;
  };
  const cancelGlide = () => {
    cancelAnimationFrame(frame);
    frame = 0;
  };
  const stopGlide = () => {
    cancelGlide();
    shift.clear();
  };
  const find = (touches: TouchList) => [...touches].find(touch => touch.identifier === drag?.id);

  container.addEventListener('touchstart', event => {
    // A touch during a glide stops the glide, as in a regular scroll view on iOS.
    const stopped = frame !== 0;
    cancelGlide();
    shift.flush();
    const touch = event.touches[0];
    const target = event.target;
    // The scroll bar of xterm.js handles its own drag. A second finger is a pinch.
    if (event.touches.length !== 1 || !touch || !(target instanceof Element) || !target.closest('.xterm') || target.closest('.scrollbar')) {
      drag = null;
      shift.settle();
      return;
    }
    // The drag continues from the shift of a stopped glide.
    drag = { id: touch.identifier, target, x: touch.clientX, y: touch.clientY, axis: undefined, stopped, rest: shift.of(view()), samples: [{ time: event.timeStamp, y: touch.clientY }] };
  }, { passive: true });

  container.addEventListener('touchmove', event => {
    const touch = find(event.touches);
    if (!drag || !touch || event.touches.length !== 1 || drag.axis === 'x') return;
    if (!drag.axis) {
      // The first movement of the drag follows when the drag has its direction. A
      // horizontal drag keeps its browser behavior. When its touch stopped a glide, the
      // end of the touch is still canceled.
      drag.axis = dragAxis(touch.clientX - drag.x, touch.clientY - drag.y);
      if (drag.axis !== 'y') return;
    }
    drag.rest = scroll(drag.target, drag.x, touch.clientY, drag.rest, touch.clientY - drag.y);
    drag.y = touch.clientY;
    drag.samples = addSample(drag.samples, { time: event.timeStamp, y: touch.clientY });
  }, { passive: true });

  const end = (event: TouchEvent) => {
    const current = drag;
    if (!current || find(event.touches)) return;
    drag = null;
    const vertical = current.axis === 'y';
    if ((vertical || current.stopped) && event.type === 'touchend' && event.cancelable) event.preventDefault();
    const terminal = view();
    let speed = vertical && event.type === 'touchend' ? releaseSpeed(current.samples, event.timeStamp) : 0;
    // A drag with mouse reports has no glide.
    if (!speed || !terminal || !scrollsHistory(terminal)) {
      shift.settle();
      return;
    }
    let time = performance.now();
    let rest = current.rest;
    const step = (now: number) => {
      // The terminal can go away during a glide, when the page shows another session.
      const terminal = view();
      if (!terminal || !scrollsHistory(terminal) || !current.target.isConnected) { stopGlide(); return; }
      // Show the shift of the last frame, with the rows that xterm.js drew for it.
      shift.flush();
      const next = glide(speed, now - time);
      rest = scroll(current.target, current.x, current.y, rest, next.distance, true);
      speed = next.speed;
      time = now;
      // The frame that ends the glide asks for no other frame. A touch after it is a tap.
      frame = speed ? requestAnimationFrame(step) : 0;
      if (!speed) shift.settle();
    };
    frame = requestAnimationFrame(step);
  };
  // The end of a touch can be canceled. A scroll does not wait for this event.
  container.addEventListener('touchend', end, { passive: false });
  container.addEventListener('touchcancel', end, { passive: true });
  return stopGlide;
}
