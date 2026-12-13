// Run with node scripts/test-youtube-sponsorblock.cjs (no npm dependencies).
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, '../internal/api/web/youtube_assets/sponsorblock.js'), 'utf8');
function element() {
  return { children: [], events: {}, checked: false, hidden: true,
    append(...nodes) { this.children.push(...nodes); }, setAttribute() {},
    addEventListener(name, fn) { (this.events[name] ||= []).push(fn); },
    fire(name) { for (const fn of this.events[name] || []) fn(); }
  };
}
async function fixture(saved = null) {
  const v = Object.assign(element(), {duration:100,currentTime:0,paused:true,ended:false,seeking:false,buffered:{length:0},volume:1,muted:false,playbackRate:1,controls:true,dataset:{videoId:'abcdefghijk'}});
  const enabled = element(), settings = element(), status = element();
  const marks = [];
  const extra = Object.fromEntries(['controls','seek','play','time','mute','volume','native','speed','pip'].map(k=>['youtube-sponsor-'+k,element()]));
  const frame = Object.assign(element(), {classList:{add(){},remove(){}}});
  const seek=extra['youtube-sponsor-seek'], native=extra['youtube-sponsor-native'];
  const canvas = Object.assign(element(), {clientWidth:100, getContext:()=>({fillRect(...a){marks.push(a);}})});
  const doc = Object.assign(element(), {getElementById(id){return ({...extra,'youtube-player-frame':frame,'youtube-video':v,'youtube-sponsor-enabled':enabled,'youtube-sponsor-categories':settings,'youtube-sponsor-status':status,'youtube-sponsor-markers':canvas})[id];},createElement:element,createTextNode:s=>s});
  let storage, requests=0;
  const context = {document:doc,window:element(),localStorage:{getItem:()=>saved,setItem:(_,s)=>storage=s},fetch:async url=>{requests++;assert.equal(url,'/browse/youtube/sponsorblock?v=abcdefghijk');return {ok:true,json:async()=>[
    {start:10,end:15,category:'sponsor'}, {start:14,end:20,category:'sponsor'},
    {start:30,end:40,category:'music_offtopic'}, {start:50,end:60,category:'sponsor',duration:75},
    {start:80,end:90,category:'intro'}]};}};
  vm.runInNewContext(source,context);
  await new Promise(resolve=>setImmediate(resolve));
  return {v, enabled, settings, marks, extra, seek, native, get storage(){return storage;}, get requests(){return requests;}};
}
async function main() {
  const f = await fixture();
  const {v, enabled, settings, marks, extra, seek, native} = f;
  const checked = x => x.settings.children.map(row => row.children[0].checked);
  assert.deepEqual(checked(f), [true,true,true,false,false,false,true,false,false]);
  for (const saved of [{enabled:false,categories:['intro']},{enabled:true,categories:[]},{enabled:true,categories:['sponsor']}]) {
    const existing = await fixture(JSON.stringify(saved));
    assert.equal(existing.enabled.checked, saved.enabled);
    assert.deepEqual(checked(existing), ['sponsor','selfpromo','interaction','intro','outro','preview','music_offtopic','filler','hook'].map(c=>saved.categories.includes(c)));
    assert.equal(existing.requests, saved.enabled ? 1 : 0);
    assert.equal(existing.storage, undefined); // no overwrite on initialization
  }
  assert.equal(f.requests,1); assert.equal(enabled.checked,true); assert.equal(extra["youtube-sponsor-controls"].hidden,false); assert.equal(v.controls,false);
  assert.ok(marks.some(m=>m[0]===30 && m[2]===10)); // colored segment on track
  assert.ok(!marks.some(m=>m[0]===50 && m[2]===10)); // stale-duration segment is excluded
  v.currentTime=12;v.fire('timeupdate');assert.equal(v.currentTime,12); // paused
  v.paused=false;v.fire('playing');assert.equal(v.currentTime,20); // overlapping segments
  v.currentTime=12;v.fire('timeupdate');assert.equal(v.currentTime,12); // replay once skipped
  v.currentTime=85;v.fire('timeupdate');assert.equal(v.currentTime,85); // intro remains opt-in
  const music=settings.children[6].children[0]; music.checked=false;music.fire('change');
  assert.ok(!JSON.parse(f.storage).categories.includes('music_offtopic'));
  v.currentTime=35;v.fire('timeupdate');assert.equal(v.currentTime,35);
  music.checked=true;music.fire('change');
  assert.ok(JSON.parse(f.storage).categories.includes('music_offtopic'));
  v.fire('timeupdate');assert.equal(v.currentTime,40);
  v.currentTime=55;v.fire('timeupdate');assert.equal(v.currentTime,55); // stale duration
  enabled.checked=false;enabled.fire('change');assert.equal(extra["youtube-sponsor-controls"].hidden,false);
  v.fire('ended');v.currentTime=12;v.fire('timeupdate');assert.equal(v.currentTime,12);
  enabled.checked=true;enabled.fire('change');v.seeking=true;v.fire('timeupdate');assert.equal(v.currentTime,12);
  v.seeking=false;v.fire('timeupdate');assert.equal(v.currentTime,20);assert.equal(f.requests,1);
  seek.value='44';seek.fire('input');assert.equal(v.currentTime,20);seek.fire('change');assert.equal(v.currentTime,44);
  native.checked=true;native.fire('change');assert.equal(v.controls,true);assert.equal(extra['youtube-sponsor-controls'].hidden,true);
  native.checked=false;native.fire('change');assert.equal(v.controls,false);assert.equal(extra['youtube-sponsor-controls'].hidden,false);
  console.log('SponsorBlock event, category, overlap, stale-duration, marker and replay checks passed');
}
main().catch(e=>{console.error(e);process.exitCode=1;});
