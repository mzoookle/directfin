const {test} = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const source = fs.readFileSync(path.join(__dirname, '../internal/api/web/sender.js'), 'utf8');
function setup(secure = true, loadError = null, data = {}) {
  let click, loaded, warnings = [];
  const status = {}, button = {disabled: true, dataset: {url:'http://192.168.1.20:8096/browse/media/item/source?grant=private-grant', type:'video/mp4', title:'Test', ...data}, addEventListener(_, cb) {click=cb;}}, window = {isSecureContext: secure}, scripts = [];
  let state = 'NO_DEVICES_AVAILABLE', listener, timeout, violation;
  const session = {async loadMedia(req) {loaded=req; if(loadError) throw loadError;}};
  const ctx = {getCurrentSession:()=>session,getCastState: () => state, setOptions() {}, addEventListener(_, cb) {listener = cb;}};
  const states = Object.fromEntries(['NO_DEVICES_AVAILABLE','NOT_CONNECTED','CONNECTING','CONNECTED'].map(s => [s,s]));
  const document = {getElementById: () => status, querySelectorAll: s => s === 'button.cast' ? [button] : [], addEventListener(name, cb){if(name === "securitypolicyviolation") violation=cb;}, createElement: () => ({}), head: {appendChild(s) {scripts.push(s);}}};
  vm.runInNewContext(source, {window, document, cast: {framework:{CastState:states,CastContext:{getInstance:()=>ctx},CastContextEventType:{CAST_STATE_CHANGED:'caststatechanged'}}}, chrome:{cast:{media:{DEFAULT_MEDIA_RECEIVER_APP_ID:'CC1AD845', MediaInfo:class {constructor(id,type){this.contentId=id;this.contentType=type;}}, GenericMediaMetadata:class {}, MusicTrackMediaMetadata:class {constructor(){this.metadataType=3;}}, StreamType:{BUFFERED:'BUFFERED'}, LoadRequest:class {constructor(media){this.media=media;}}},Image:class {constructor(url){this.url=url;}}, AutoJoinPolicy:{ORIGIN_SCOPED:'origin_scoped'}}}, URL, console:{info(){},warn(...args){warnings.push(args);}}, setTimeout:cb=>{timeout=cb;return 1;}, clearTimeout:()=>{}});
  return {status, button, scripts, window, click:()=>click(), loaded:()=>loaded, warnings, change(s) {state=s; listener();}, expire(){timeout();}, block(){violation({effectiveDirective:"script-src-elem"});}};
}
test('insecure origin explains why no SDK loads',()=>{const a=setup(false);assert.equal(a.scripts.length,0);assert.equal(a.button.disabled,true);assert.match(a.status.textContent,/insecure HTTP/);});
test('SDK initialization and receiver state changes',()=>{const a=setup();assert.equal(a.scripts.length,1);a.window.__onGCastApiAvailable(true);assert.equal(a.button.disabled,true);assert.match(a.status.textContent,/no compatible receivers/);a.change('NOT_CONNECTED');assert.equal(a.button.disabled,false);a.change('CONNECTING');assert.equal(a.button.disabled,true);a.change('CONNECTED');assert.equal(a.button.disabled,false);a.change('NO_DEVICES_AVAILABLE');assert.equal(a.button.disabled,true);});
test('SDK unavailable, timeout and load error',()=>{const a=setup();a.window.__onGCastApiAvailable(false);assert.match(a.status.textContent,/API unavailable/);const b=setup();b.expire();assert.match(b.status.textContent,/did not initialize/);const c=setup();c.scripts[0].onerror();assert.match(c.status.textContent,/Could not load/);});

test("CSP diagnosis survives later SDK failure",()=>{const a=setup();a.block();a.window.__onGCastApiAvailable(false);a.scripts[0].onerror();assert.match(a.status.textContent,/content security policy \(script-src-elem\)/);});

test('Cast load uses exact signed LAN URL, MIME and autoplay', async()=>{const a=setup();a.window.__onGCastApiAvailable(true);await a.click();assert.equal(a.loaded().media.contentUrl,a.button.dataset.url);assert.equal(a.loaded().media.contentId,a.button.dataset.url);assert.equal(a.loaded().media.contentType,'video/mp4');assert.equal(a.loaded().autoplay,true);assert.match(a.status.textContent,/load accepted/);});
test('Cast load failure reports safe stage and code without signed URL', async()=>{const a=setup(true,{code:'load_media_failed',description:'private-grant'});a.window.__onGCastApiAvailable(true);await a.click();assert.match(a.status.textContent,/load media \(load_media_failed\)/);assert.doesNotMatch(JSON.stringify(a.warnings),/private-grant/);});

test('music cast sends music metadata and signed art', async()=>{const data={url:'http://192.168.1.20:8096/browse/audio/track?grant=private-grant',type:'audio/mpeg',title:'Song',artist:'Artist',album:'Album',albumArtist:'Album Artist',disc:'2',number:'3',art:'http://192.168.1.20:8096/browse/cast-art/album?grant=other-grant'};const a=setup(true,null,data);a.window.__onGCastApiAvailable(true);await a.click();const m=a.loaded().media;assert.equal(m.contentUrl,data.url);assert.equal(m.contentType,'audio/mpeg');assert.equal(m.metadata.metadataType,3);assert.equal(m.metadata.title,'Song');assert.equal(m.metadata.artist,'Artist');assert.equal(m.metadata.albumName,'Album');assert.equal(m.metadata.albumArtist,'Album Artist');assert.equal(m.metadata.discNumber,2);assert.equal(m.metadata.trackNumber,3);assert.equal(m.metadata.images[0].url,data.art);});
test('music cast ignores an unrelated artwork origin', async()=>{const a=setup(true,null,{url:'http://192.168.1.20:8096/browse/audio/track?grant=private-grant',type:'audio/flac',art:'https://other.example/browse/cast-art/album?grant=x'});a.window.__onGCastApiAvailable(true);await a.click();assert.equal(a.loaded().media.metadata.images,undefined);});
