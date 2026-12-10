const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const source=fs.readFileSync(path.join(__dirname,'../internal/api/web/browse.js'),'utf8');
test('mixed results select the correct player and release the previous media',()=>{
  const element=tag=>({tagName:tag.toUpperCase(),children:[],attributes:{},listeners:{},hidden:false,open:false,
    append(...children){this.children.push(...children)},replaceChildren(...children){this.children=children},
    setAttribute(k,v){this.attributes[k]=v},addEventListener(type,cb){this.listeners[type]=cb}});
  const player=()=>({...element('media'),hidden:true,play(){this.playing=true;return Promise.resolve()},pause(){this.playing=false},removeAttribute(k){delete this[k]},load(){this.loaded=true},scrollIntoView(){},after(node){this.nextElementSibling=node}});
  const audio=player(),video=player(),label={};
  const link=(type)=>({dataset:{player:type+'-player',play:'/browse/'+(type==='audio'?'audio':'media')+'/file?grant=test',title:type},addEventListener(_,cb){this.click=()=>cb({preventDefault(){}})}});
  const al=link('audio'),vl=link('video');
  const els={'audio-player':audio,'video-player':video,'now-playing':label};
  let fetchCalls=0;
  vm.runInNewContext(source,{document:{getElementById:id=>els[id],querySelectorAll:s=>s==='a[data-play]'?[al,vl]:[],createElement:element},URL,location:{origin:'https://directfin.example'},fetch(){fetchCalls++;throw Error('Unexpected lyrics request')}});
  const panel=audio.nextElementSibling;
  assert.equal(panel.tagName,'DETAILS');assert.equal(panel.hidden,true);
  assert.equal(panel.children[0].textContent,'Lyrics');
  al.click();assert.equal(audio.hidden,false);assert.equal(audio.playing,true);assert.equal(video.hidden,true);assert.equal(label.textContent,'audio');
  assert.equal(panel.hidden,false);assert.equal(panel.children[1].textContent,'Open to load lyrics.');
  vl.click();assert.equal(audio.hidden,true);assert.equal(audio.playing,false);assert.equal(audio.src,undefined);assert.equal(audio.loaded,true);assert.equal(video.playing,true);assert.equal(label.textContent,'video');
  assert.equal(panel.hidden,true);assert.equal(panel.children[2].children.length,0);
  al.click();assert.equal(video.hidden,true);assert.equal(video.src,undefined);assert.equal(audio.playing,true);
  assert.equal(panel.hidden,false);assert.equal(fetchCalls,0);
});
