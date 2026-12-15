const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");
const script = fs.readFileSync(path.join(__dirname, "../internal/api/web/youtube_assets/watch-later.js"), "utf8");
(async () => {
  let submit, calls = [], code = 204, resolve;
  const op = {value:"add"}, button = {disabled:false,textContent:"Save to Watch Later"}, status = {textContent:""};
  const form = {querySelector: selector => selector.includes("input") ? op : button, addEventListener: (_,fn) => {submit=fn;}};
  const document = {getElementById: id => id === "youtube-watch-later" ? form : status};
  const fetch = async (url, opts) => {calls.push([url,opts]); if (resolve) await new Promise(r => {resolve=r;}); return {status:code};};
  function FormData() {return [["csrf","nonce"],["op",op.value],["video","abcdefghijk"],["return","watch"]];}
  vm.runInNewContext(script,{document,window:{fetch},fetch,FormData,URLSearchParams});
  const event = {preventDefault(){}};
  await submit(event);
  assert.equal(op.value,"remove"); assert.equal(button.disabled,false); assert.equal(calls[0][1].body.get("op"),"add");
  assert.equal(calls[0][1].credentials,"same-origin"); assert.equal(calls[0][1].redirect,"error");
  assert.equal(calls[0][0],"/browse/youtube/watch_later");
  code=503; await submit(event); assert.equal(op.value,"remove"); assert.equal(button.disabled,false); assert.match(status.textContent,/could not/);
  code=204; resolve=()=>{}; const first=submit(event); await submit(event); assert.equal(calls.length,3); resolve(); resolve=null; await first;
  assert.equal(op.value,"add"); assert.equal(button.textContent,"Save to Watch Later");
  console.log("Watch Later browser tests passed (save, failed remove, single-flight retry, successful remove).");
})().catch(e=>{console.error(e);process.exitCode=1;});
