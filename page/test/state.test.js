import test from 'node:test';
import assert from 'node:assert/strict';
import { canApply, guards } from '../src/state.js';

const plain = { applied: 0, chosen: 0, guards: [[]] };
const active = { applied: 1, chosen: 1, guards: [[]] };

test('nothing to do when the switch matches the system', () => {
  assert.equal(canApply(plain, false, false), false);
  assert.equal(canApply(active, true, false), false);
});

test('on and off', () => {
  assert.equal(canApply(plain, true, false), true);
  assert.equal(canApply(active, false, false), true);
});

test('another MOS release or the off file: cannot be switched on', () => {
  assert.equal(canApply({ ...plain, unfit: 'made for another release' }, true, false), false);
  assert.equal(canApply({ ...plain, off_file: '/boot/feature-preview.off' }, true, false), false);
});

test('a refusing sentence stops going back, another one asks for the tick', () => {
  const refused = { ...active, guards: [[{ text: 'x', refused: true }]] };
  assert.equal(canApply(refused, false, true), false);
  const told = { ...active, guards: [[{ text: 'x' }]] };
  assert.equal(canApply(told, false, false), false);
  assert.equal(canApply(told, false, true), true);
  assert.deepEqual(guards(told, true), []);
});

test('blocked after a failed start: switching on again is possible', () => {
  assert.equal(canApply({ ...plain, chosen: 1, blocked: 'failed' }, true, false), true);
  assert.equal(canApply({ ...plain, chosen: 1, blocked: 'failed' }, false, false), true);
});
