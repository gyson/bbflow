import { ConnectionError, Peer, retryLimit } from './protocol.js';
import type { ServerInfo, ServerMessage, Size, StreamRequest } from './protocol.js';
import { TerminalStream } from './terminal-stream.js';
import type { Display } from './terminal-stream.js';

// A view asks the server for a new size after its size stayed the same for this time, in
// milliseconds. A drag of a window edge or of a pane divider gives many sizes. Each size
// that reaches the PTY makes the application draw its screen again.
export const settleTime = 500;

const rejoins = (request: StreamRequest) => request.operation === 'session-resume' || request.operation === 'side-terminal-resume';

// After the ID is known, retries can only rejoin that session. A view of an earlier
// terminal keeps showing that terminal. A side terminal retry never starts a new shell.
// It rejoins only the shell that it showed, not a later shell of the session.
function rejoin(request: StreamRequest, message: { session: string; shell?: string }, size: Size): StreamRequest {
  const session = message.session;
  if (request.operation === 'side-terminal-open' || request.operation === 'side-terminal-resume') {
    const shell = message.shell ?? (request.operation === 'side-terminal-resume' ? request.shell : undefined);
    return { operation: 'side-terminal-resume', session, size, ...(shell ? { shell } : {}) };
  }
  const run = request.operation === 'session-resume' ? request.run : undefined;
  return { operation: 'session-resume', session, size, ...(run ? { run } : {}) };
}

// One selected session owns its connection, frame baseline, and reconnect timer. When
// it closes, it cancels retries and ignores callbacks from the old view.
export class SessionConnection {
  peer: Peer | null = null;
  ready = false;
  private stream: TerminalStream | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private attempt = 0;
  private closed = false;
  // The size that this connection asked for last: the size of its request, then the size
  // of each resize. The frames of that size arrive later.
  private asked: Size | undefined;
  // The size that waits for settleTime, and its timer.
  private wanted: Size | undefined;
  private settle: ReturnType<typeof setTimeout> | undefined;
  // Rejects the promise of the connect that still waits for its session message.
  private abandon: ((error: Error) => void) | undefined;

  constructor(
    private readonly server: ServerInfo,
    private readonly view: Display,
    private request: StreamRequest,
    private readonly host: {
      size(): Size;
      message(message: ServerMessage): void;
      ready(): void;
      disconnected(error: Error, retrying: boolean): void;
    },
  ) {}

  get resizing(): boolean { return this.stream?.resizing ?? false; }

  connect(): Promise<void> {
    if (this.closed) return Promise.reject(new Error('Session view is closed.'));
    clearTimeout(this.timer);
    this.stream?.stop();
    this.peer?.close();
    this.ready = false;
    this.forget();
    if (rejoins(this.request)) this.request = { ...this.request, size: this.host.size() };
    this.asked = this.request.size;
    return new Promise<void>((resolve, reject) => {
      this.abandon = reject;
      const stream = this.stream = new TerminalStream(this.view, {
        current: () => !this.closed && this.peer === peer,
        acknowledge: revision => peer.acknowledgeFrame(revision),
        ready: () => {
          this.ready = true;
          this.attempt = 0;
          this.host.ready();
        },
        fail: message => peer.fail(message),
      });
      const peer = this.peer = new Peer(this.server, this.request, {
        // The PTY gets a size that still waits before the input of the user.
        userInput: () => { if (this.peer === peer) this.flush(); },
        message: message => {
          if (this.closed || this.peer !== peer) return;
          if (message.type === 'session') {
            this.request = rejoin(this.request, message, this.host.size());
            resolve();
          }
          stream.push(message);
          this.host.message(message);
        },
        error: error => {
          reject(error);
          if (this.closed || this.peer !== peer) return;
          stream.stop();
          this.ready = false;
          const retrying = error instanceof ConnectionError && error.retryable && rejoins(this.request);
          if (retrying) {
            const delay = Math.min(retryLimit, 500 * 2 ** Math.min(this.attempt++, 6));
            this.timer = setTimeout(() => { this.connect().catch(() => {}); }, delay);
          }
          this.host.disconnected(error, retrying);
        },
      });
    });
  }

  // Ask the server for this view size, after the size stayed the same for settleTime.
  // Until the frame of a size arrives, other fits can give the same size again. The
  // connection sends each size only once. Return true when the size waits to be sent.
  resize(size: Size): boolean {
    // Each frame fits the view again. The same size does not start the wait again, or
    // continuous output would keep the size from the server.
    if (size.cols === this.wanted?.cols && size.rows === this.wanted.rows) return true;
    this.forget();
    if (size.cols === this.asked?.cols && size.rows === this.asked.rows) return false;
    this.wanted = size;
    this.settle = setTimeout(() => this.flush(), settleTime);
    return true;
  }

  // Ask the server for this size now. A session view calls it for Fit to this view.
  fit(size: Size): void {
    this.forget();
    this.wanted = size;
    this.flush();
  }

  // Send the size that waits now. The peer calls it before each input of the user, so
  // that the PTY has the size of the view before it gets the input.
  private flush(): void {
    const size = this.wanted;
    this.forget();
    if (size && this.peer?.send({ type: 'resize', size })) this.asked = size;
  }

  private forget(): void {
    clearTimeout(this.settle);
    this.settle = this.wanted = undefined;
  }

  // A connect that still waits for its session message fails. Its caller thus does not
  // wait for a closed view.
  close(): void {
    this.closed = true;
    this.ready = false;
    this.forget();
    clearTimeout(this.timer);
    this.stream?.stop();
    this.peer?.close();
    this.abandon?.(new Error('Session view is closed.'));
    this.abandon = undefined;
  }
}
