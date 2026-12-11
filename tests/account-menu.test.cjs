'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, '../internal/api/web/browse.js'), 'utf8');
function fixture(present = true) {
  const handlers = {};
  const inside = {};
  let focused = false;
  const menu = {open: true, contains: target => target === inside, querySelector: () => ({focus: () => { focused = true; }})};
  const document = {getElementById: id => id === 'session-account' && present ? menu : null,
    querySelectorAll: () => [], addEventListener: (type, fn) => { handlers[type] = fn; }};
  vm.runInNewContext(source, {URL, document});
  return {menu, handlers, inside, focused: () => focused};
}
test('profile menu closes outside but stays open inside', () => {
  const {menu, handlers, inside} = fixture();
  handlers.click({target: inside});
  assert.equal(menu.open, true);
  handlers.click({target: {}});
  assert.equal(menu.open, false);
});
test('Escape closes the profile menu and returns focus', () => {
  const {menu, handlers, focused} = fixture();
  handlers.keydown({key: 'Enter'});
  assert.equal(menu.open, true);
  handlers.keydown({key: 'Escape'});
  assert.equal(menu.open, false);
  assert.equal(focused(), true);
});
test('single-user page needs no account menu handlers', () => {
  const {handlers} = fixture(false);
  assert.equal(handlers.click, undefined);
  assert.equal(handlers.keydown, undefined);
});
