// tsc checks these calls without running them or including them in the app.
import { call, type ServerInfo } from './protocol.js';

export async function checkCalls(server: ServerInfo) {
  const reply = await call(server, { operation: 'session-stop', session: 'a', members: [] });
  const stopped: boolean = reply.stopped;
  // @ts-expect-error A stop does not return session details.
  reply.preparation;
  // @ts-expect-error The session is required even though proto3 gives strings a default value.
  call(server, { operation: 'session-stop' });
  // @ts-expect-error A title is not an option of session-stop.
  call(server, { operation: 'session-stop', session: 'a', title: 'wrong' });
  // @ts-expect-error A draft revision is a number in the UI.
  call(server, { operation: 'composer-handoff', session: 'a', revision: '1' });
  return stopped;
}
