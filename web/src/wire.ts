// Do not acknowledge a revision that JavaScript cannot represent exactly.
export function integer(value: bigint): number {
  const n = Number(value);
  if (!Number.isSafeInteger(n)) throw new Error('The server returned an unsafe integer.');
  return n;
}

export function required<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('Missing field in the server reply.');
  return value;
}

export function choice<T extends string>(value: string, ...choices: T[]): T {
  const match = choices.find(item => item === value);
  if (match === undefined) throw new Error('Invalid value in the server reply.');
  return match;
}

export function encodeBytes(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.length; i += 8192) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
  }
  return btoa(binary);
}
