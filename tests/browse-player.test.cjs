const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const source=fs.readFileSync(path.join(__dirname,'../internal/api/web/browse.js'),'utf8');
test('mixed results select the correct player and release the previous media',()=>{
  const player=()=>({hidden:true,play(){this.playing=true;return Promise.resolve()},pause(){this.playing=false},removeAttribute(k){delete this[k]},load(){this.loaded=true},scrollIntoView(){}});
  const audio=player(),video=player(),label={};
  const link=(type)=>({dataset:{player:type+'-player',play:'/browse/'+type+'/file?grant=test',title:type},addEventListener(_,cb){this.click=()=>cb({preventDefault(){}})}});
  const al=link('audio'),vl=link('video');
  const els={'audio-player':audio,'video-player':video,'now-playing':label};
  vm.runInNewContext(source,{document:{getElementById:id=>els[id],querySelectorAll:s=>s==='a[data-play]'?[al,vl]:[]},URL});
  al.click();assert.equal(audio.hidden,false);assert.equal(audio.playing,true);assert.equal(video.hidden,true);assert.equal(label.textContent,'audio');
  vl.click();assert.equal(audio.hidden,true);assert.equal(audio.playing,false);assert.equal(audio.src,undefined);assert.equal(audio.loaded,true);assert.equal(video.playing,true);assert.equal(label.textContent,'video');
  al.click();assert.equal(video.hidden,true);assert.equal(video.src,undefined);assert.equal(audio.playing,true);
});
