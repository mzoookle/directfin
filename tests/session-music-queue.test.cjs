'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, '../internal/api/web/browse.js'), 'utf8');
const sandbox = {URL, document: {getElementById: () => null, querySelectorAll: () => []}};
vm.runInNewContext(source, sandbox);
const origin = 'https://directfin.example.test';
const allowed = (value, session) => sandbox.validQueueAudioURL(new URL(value, origin), origin, session);
test('session queue accepts clean local and remote audio URLs', () => {
  assert.equal(allowed('/browse/audio/sample', true), true);
  assert.equal(allowed('/browse/audio/yt:abcdefghijk', true), true);
  assert.equal(allowed('/browse/audio/sample?grant=old', true), false);
});
test('legacy queue still requires a signed URL', () => {
  assert.equal(allowed('/browse/audio/sample?grant=legacy', false), true);
  assert.equal(allowed('/browse/audio/sample', false), false);
});
test('both queue modes reject off-origin, non-audio and userinfo URLs', () => {
  for (const session of [true, false]) {
    const q = session ? '' : '?grant=legacy';
    for (const url of ['https://other.example.test/browse/audio/sample'+q, '/browse/media/sample'+q, 'https://user@directfin.example.test/browse/audio/sample'+q, '/browse/audio/sample'+q+'#fragment']) {
      assert.equal(allowed(url, session), false);
    }
  }
});
