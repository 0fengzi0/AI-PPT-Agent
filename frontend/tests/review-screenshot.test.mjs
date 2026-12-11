import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {runInNewContext} from 'node:vm';
import {createHash,webcrypto} from 'node:crypto';
import {build} from 'esbuild';

const src=fileURLToPath(new URL('../src/renderer/screenshot.ts',import.meta.url));
const {outputFiles}=await build({entryPoints:[src],bundle:true,platform:'node',format:'cjs',write:false,plugins:[{name:'mock-native-canvas',setup(build){
 build.onResolve({filter:/^html2canvas$/},()=>({path:'html2canvas',namespace:'review-screenshot-test'}));
 build.onLoad({filter:/.*/,namespace:'review-screenshot-test'},()=>({contents:'export default (...args)=>globalThis.testCanvas(...args)'}));
}}]});
const deck=JSON.parse(await readFile(new URL('../../examples/decks/minimal.deck.json',import.meta.url),'utf8'));
const pngData='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADUlEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC';
const bytes=Buffer.from(pngData,'base64');

function renderer({encodingFailure=false,decodeFailure=false,canvasFailure=false}={}){
 const hosts=[],calls=[],live=new Set();
 const document={fonts:{ready:Promise.resolve()},body:{append:host=>live.add(host)},createElement(tag){
  assert.equal(tag,'div');
  const host={style:{cssText:''},innerHTML:'',firstElementChild:{trustedScene:true},querySelectorAll:()=>[{decode:async()=>{if(decodeFailure)throw Error('image decode failed')}}],remove(){live.delete(host)}};
  hosts.push(host);return host;
 }};
 const module={exports:{}};
 runInNewContext(outputFiles[0].text,{module,exports:module.exports,document,crypto:webcrypto,btoa:value=>Buffer.from(value,'binary').toString('base64'),testCanvas:async(element,options)=>{
  calls.push({element,options});if(canvasFailure)throw Error('canvas rendering failed');
  return {toBlob(callback,mime){assert.equal(mime,'image/png');callback(encodingFailure?null:new Blob([bytes],{type:'image/png'}))}};
 }});
 return {api:module.exports,hosts,calls,live};
}

test('trusted Scene screenshot returns the exact PNG bytes and matching SHA-256; annotation hash keeps its string result',async()=>{
 const h=renderer(),slide=deck.slides[0],before=JSON.stringify(deck);
 const screenshot=await h.api.slideScreenshot(slide,deck,{},0),expected=createHash('sha256').update(bytes).digest('hex');
 assert.equal(screenshot.data,pngData);assert.equal(screenshot.sha256,expected);assert.equal(h.live.size,0);
 const legacy=await h.api.slideScreenshotHash(slide,deck,{},0);
 assert.equal(typeof legacy,'string');assert.equal(legacy,expected);assert.equal(h.live.size,0);assert.equal(JSON.stringify(deck),before);
 assert.match(h.hosts[0].innerHTML,/class="deck-slide"/);
 assert.deepEqual(JSON.parse(JSON.stringify(h.calls[0].options)),{scale:1,logging:false,foreignObjectRendering:false,allowTaint:false,backgroundColor:null,width:deck.canvas.widthPx,height:deck.canvas.heightPx});
 assert.equal(h.calls[0].element,h.hosts[0].firstElementChild);
});

test('failed image decoding, canvas rendering or PNG encoding always removes the offscreen renderer',async()=>{
 for(const options of [{encodingFailure:true},{decodeFailure:true},{canvasFailure:true}]){
  const h=renderer(options);
  await assert.rejects(()=>h.api.slideScreenshot(deck.slides[0],deck,{}),/截图编码失败|image decode failed|canvas rendering failed/);
  assert.equal(h.live.size,0);assert.equal(h.hosts.length,1);
 }
});
