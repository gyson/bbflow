import { test } from 'node:test';
import assert from 'node:assert/strict';
import { InputFields } from './dist/launch-inputs.js';

// A small fake DOM with the parts that InputFields uses.
function fields(t) {
  class Node {
    hidden = false; disabled = false; value = ''; children = [];
    replaceChildren(...nodes) { this.children = nodes; }
  }
  const original = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'document', { value: { createElement: () => new Node(), createTextNode: text => ({ textContent: text }) }, configurable: true });
  t.after(() => {
    if (original) Object.defineProperty(globalThis, 'document', original);
    else delete globalThis.document;
  });
  const box = new Node();
  const inputs = new InputFields(box, 'test', () => {});
  return { box, inputs, field: i => box.children[i].children[1] };
}

test('a field gets only an own value of the map', t => {
  const { inputs, field } = fields(t);
  // "constructor" is a valid input ID. A map without it gives an empty field, not a
  // property of Object.
  inputs.set([{ id: 'constructor', label: 'Build' }, { id: 'issue', label: 'Issue' }], { issue: 'XYZABCD-1' });
  assert.equal(field(0).value, '');
  assert.equal(field(1).value, 'XYZABCD-1');
  assert.equal(inputs.missing, true);
  assert.deepEqual(inputs.values, { issue: 'XYZABCD-1' });
  inputs.set([{ id: 'constructor', label: 'Build' }], { constructor: 'release' });
  assert.equal(field(0).value, 'release');
});

test('a value of an input without a field stays for a save, and a field shows it again', t => {
  const { box, inputs, field } = fields(t);
  inputs.set(undefined, { issue: 'QA-177' });
  assert.equal(box.hidden, true);
  assert.deepEqual(inputs.values, {});
  assert.deepEqual(inputs.allValues, { issue: 'QA-177' });
  inputs.set([{ id: 'issue', label: 'Issue' }], inputs.allValues);
  assert.equal(field(0).value, 'QA-177');
  assert.deepEqual(inputs.values, { issue: 'QA-177' });
  // A change of the tool brings empty fields and drops the kept values.
  inputs.set([{ id: 'issue', label: 'Issue' }]);
  assert.deepEqual(inputs.allValues, {});
});
