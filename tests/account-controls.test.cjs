'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, '../internal/api/webauth/profile.go'), 'utf8').match(/const profileScript = `([\s\S]*?)`/)[1];
function fixture({clipboard = true, confirm = true} = {}) {
  const handlers = new Map();
  const input = {type:'password', value:'test-only-password', focus(){this.focused=true}, select(){this.selected=true}};
  const status = {textContent:''};
  const reveal = {dataset:{reveal:'password'}, setAttribute(k,v){this[k]=v}, addEventListener(_,fn){handlers.set('reveal',fn)}};
  const copy = {dataset:{copy:'password'}, hasAttribute(k){return k==='data-secret'}, addEventListener(_,fn){handlers.set('copy',fn)}};
  const form = {dataset:{confirm:'Confirm action?'}, addEventListener(_,fn){handlers.set('submit',fn)}};
  const written = [], prompts = [];
  vm.runInNewContext(source, {document:{getElementById(id){return id==='copy-status'?status:id==='password'?input:null},querySelectorAll(selector){return {'[data-reveal]':[reveal],'[data-copy]':[copy],form:[form]}[selector]||[]}},navigator:clipboard?{clipboard:{async writeText(value){written.push(value)}}}:{},window:{confirm(message){prompts.push(message);return confirm}}});
  return {input,status,reveal,copy,form,handlers,written,prompts};
}
test('password visibility updates accessible state and does not change the value', () => {
  const f=fixture(); f.handlers.get('reveal')(); assert.equal(f.input.type,'text'); assert.equal(f.reveal['aria-pressed'],'true');
  f.handlers.get('reveal')(); assert.equal(f.input.type,'password'); assert.equal(f.reveal['aria-pressed'],'false'); assert.equal(f.input.value,'test-only-password');
});
test('copy is explicit and does not display the secret in status messages', async () => {
  const f=fixture(); assert.deepEqual(f.written,[]); await f.handlers.get('copy')(); assert.deepEqual(f.written,['test-only-password']); assert.ok(!f.status.textContent.includes(f.input.value));
  f.input.value=''; await f.handlers.get('copy')(); assert.equal(f.written.length,1); assert.equal(f.status.textContent,'Nothing to copy yet.');
});
test('manual copy fallback selects the field without exposing its value in a message', async () => {
  const f=fixture({clipboard:false}); await f.handlers.get('copy')(); assert.equal(f.input.selected,true); assert.equal(f.input.focused,true); assert.ok(!f.status.textContent.includes(f.input.value));
});
test('cancel prevents submission; button confirmation takes precedence over form confirmation', () => {
  const f=fixture({confirm:false}); let prevented=false; f.handlers.get('submit')({submitter:{dataset:{confirm:'Disable member?'}},preventDefault(){prevented=true}}); assert.equal(prevented,true); assert.deepEqual(f.prompts,['Disable member?']);
});
test('keyboard submission uses the form confirmation and acceptance permits submit', () => {
  const f=fixture(); let prevented=false; f.handlers.get('submit')({submitter:null,preventDefault(){prevented=true}}); assert.equal(prevented,false); assert.deepEqual(f.prompts,['Confirm action?']);
});
