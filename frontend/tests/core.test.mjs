import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {snapBox,alignBoxes} from '../../.local/test-modules/snapping.cjs';
import {compilePPTX} from '../../.local/test-modules/compiler.cjs';

test('snapping converts a six screen pixel tolerance to logical coordinates',()=>{
 const exact=snapBox({x:106,y:40,w:100,h:50},[{x:100,y:200,w:50,h:50}],{w:1920,h:1080},.5,true);
 assert.equal(exact.box.x,100);assert.deepEqual(exact.guides,[{axis:'x',position:100}]);
 const disabled=snapBox({x:106,y:40,w:100,h:50},[],{w:1920,h:1080},.5,false);
 assert.equal(disabled.box.x,106);assert.equal(disabled.guides.length,0);
});
test('equal spacing preserves object order and equalizes gaps',()=>{
 const out=alignBoxes([{x:0,y:0,w:100,h:40},{x:180,y:0,w:80,h:40},{x:400,y:0,w:100,h:40}],'space-x');
 assert.equal(out[0].x,0);assert.equal(out[2].x,400);assert.equal(out[1].x,210);
});
test('native PPTX compiler emits an editable deck with table, chart and cropped image',async()=>{
 const deck=JSON.parse(await readFile(new URL('../../examples/decks/minimal.deck.json',import.meta.url),'utf8'));
 const slide=deck.slides[0];slide.nodes.push(
  {id:'probe-table',type:'table',role:'test-table',box:{x:250,y:740,w:1000,h:220},z:20,columns:[500,500],rows:[['项目','结果'],['原生表格','可编辑']],style:{fontFamily:'Microsoft YaHei',fontSizePt:18,textColor:'#123047',headerFill:'#DFF2F3',bodyFill:'#FFFFFF',borderColor:'#C5D9E2',cellPaddingPx:12}},
  {id:'probe-chart',type:'chart',role:'test-chart',box:{x:1280,y:520,w:500,h:320},z:21,chartType:'column',categories:['甲','乙'],series:[{name:'示例',values:[3,7],color:'#19A7AE'}],style:{fontFamily:'Microsoft YaHei',fontSizePt:14,showLegend:true}},
  {id:'probe-image',type:'image',role:'test-image',box:{x:1280,y:150,w:320,h:220},z:22,assetId:'probe-asset',fit:'cover',alt:'probe',crop:{x:.1,y:.1,w:.8,h:.8}}
 );deck.assets.push({id:'probe-asset',path:'assets/sha256/'+('a'.repeat(64))+'.png',mime:'image/png',sha256:'a'.repeat(64),widthPx:1,heightPx:1});
 const pixel='data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADUlEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC';
 const bytes=await compilePPTX(deck,{'probe-asset':pixel});assert.equal(String.fromCharCode(...bytes.slice(0,2)),'PK');assert.ok(bytes.length>5000);
});
