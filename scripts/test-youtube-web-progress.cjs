const vm = require('node:vm'), fs = require('node:fs'), assert = require('node:assert/strict');
const source = fs.readFileSync('internal/api/web/youtube_assets/history.js', 'utf8');
const lease = '0123456789abcdef0123456789abcdef';
const wait = () => new Promise(resolve => setImmediate(resolve));
class Events { constructor() { this.listeners = {}; } addEventListener(n, f) { (this.listeners[n] ||= []).push(f); } fire(n, e={}) { for(const f of this.listeners[n] || []) f(e); } }
async function make(ready=true) {
 const video=Object.assign(new Events(), {readyState: 1, duration:1200, currentTime:0, seeking:false, ended:false, played:{length:1,start:()=>0,end:()=>6}});
 const document=Object.assign(new Events(), {querySelector:()=>video, getElementById:id=>id==='youtube-history'?{dataset:{csrf:'csrf',video:'abcdefghijk',progressReady:String(ready),positionMs:'522000'}}:{textContent:''}});
 const window=new Events(), requests=[]; let conflict=false;
 vm.runInNewContext(source,{document,window,URLSearchParams,AbortSignal,queueMicrotask,Date,fetch:async(url,options)=>{const form=Object.fromEntries(options.body);requests.push({form,options});return {status:form.op==='progress-start'?200:(conflict&&form.op==='progress-put'?409:204),json:async()=>({lease})};}});
 await wait(); return {video,document,window,requests,conflict:()=>{conflict=true;}};
}
(async()=>{
 let t=await make(); assert.equal(t.video.currentTime,522); assert.equal(t.requests.length,0); t.video.fire('playing'); t.video.currentTime=528;t.video.fire('timeupdate');await wait();await wait(); assert.equal(t.requests[0].form.op,'progress-start'); assert.equal(t.requests[1].form.positionMs,'528000');
 t.video.currentTime=600;t.video.fire('seeked');await wait();assert.equal(t.requests.at(-1).form.positionMs,'600000');
 t.video.currentTime=601;t.video.fire('pause');await wait();assert.equal(t.requests.at(-1).form.positionMs,'601000');
 t.window.fire('pagehide');await wait();assert.equal(t.requests.at(-1).options.keepalive,true);
 t=await make(); t.video.fire('playing');t.video.fire('timeupdate');await wait();await wait();t.conflict();t.video.currentTime=700;t.video.fire('seeked');await wait();const n=t.requests.length;t.video.currentTime=701;t.video.fire('pause');t.window.fire('pagehide');await wait();assert.equal(t.requests.length,n);
 t=await make(false);assert.equal(t.video.currentTime,0);t.video.fire('playing');t.video.fire('timeupdate');await wait();assert.equal(t.requests[0].form.op,'add');assert.equal(t.requests.length,1);
 console.log('PASS: resume, start/checkpoint, seek/pause, pagehide, conflict, failed-read legacy history');
})().catch(e=>{console.error(e);process.exitCode=1;});
