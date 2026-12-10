import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import JSZip from 'jszip';
import {compilePPTX} from '../../.local/test-modules/compiler.cjs';
import {portableHTML} from '../../.local/test-modules/render.cjs';

test('animated native PPTX retains named targets, unique IDs, triggers and durations',async()=>{
 const deck=JSON.parse(await readFile(new URL('../../examples/decks/minimal.deck.json',import.meta.url),'utf8'));
 const slide=deck.slides[0];
 slide.nodes.push(
  {id:'animation-table',type:'table',role:'table',box:{x:250,y:740,w:1000,h:220},z:20,columns:[500,500],rows:[['项目','结果'],['动画表格','可编辑']],style:{fontFamily:'Microsoft YaHei',fontSizePt:18,textColor:'#123047',headerFill:'#DFF2F3',bodyFill:'#FFFFFF',borderColor:'#C5D9E2',cellPaddingPx:12}},
  {id:'animation-chart',type:'chart',role:'chart',box:{x:1280,y:520,w:500,h:320},z:21,chartType:'column',categories:['甲','乙'],series:[{name:'示例',values:[3,7],color:'#19A7AE'}],style:{fontFamily:'Microsoft YaHei',fontSizePt:14,showLegend:true}},
  {id:'animation-image',type:'image',role:'illustration',box:{x:1280,y:150,w:320,h:220},z:22,assetId:'animation-asset',fit:'contain',alt:'图片动画'}
 );
 deck.assets.push({id:'animation-asset',path:'assets/sha256/'+('a'.repeat(64))+'.png',mime:'image/png',sha256:'a'.repeat(64),widthPx:1,heightPx:1});
 const assets={'animation-asset':'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADUlEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC'};
 slide.animations=slide.nodes.map((node,i)=>({id:'animation-'+i,nodeId:node.id,effect:i===1?'wipe-in':'fade-in',...(i===1?{direction:'right'}:{}),trigger:i===0?'after-previous':i===1?'with-previous':i===2?'after-previous':'on-click',durationMs:500,delayMs:100}));
 slide.animations.push({id:'spin',nodeId:slide.nodes[0].id,effect:'spin',trigger:'on-click',durationMs:700,delayMs:0},{id:'exit',nodeId:slide.nodes[0].id,effect:'fade-out',trigger:'after-previous',durationMs:400,delayMs:200});
 slide.transition={effect:'fade',durationMs:600};
 const bytes=await compilePPTX(deck,assets),zip=await JSZip.loadAsync(bytes),xml=await zip.file('ppt/slides/slide1.xml').async('string');
 assert.match(xml,/<p:timing>/);assert.match(xml,/<p:transition[^>]*p14:dur="600"/);assert.match(xml,/filter="wipe\(right\)"/);assert.match(xml,/nodeType="withEffect"/);assert.match(xml,/nodeType="afterEffect"/);assert.match(xml,/presetID="8" presetClass="emph"/);assert.match(xml,/<p:cond evt="onBegin" delay="100"><p:tn val="\d+"\/>/);assert.match(xml,/<p:cond evt="onEnd" delay="100"><p:tn val="\d+"\/>/);assert.doesNotMatch(xml,/\{\{|svg2ooxml|fill.opacity/);
 const ids=[...xml.matchAll(/<p:cTn\b[^>]*\bid="(\d+)"/g)].map(m=>m[1]);assert.equal(new Set(ids).size,ids.length);
 for(const match of xml.matchAll(/<p:tn val="(\d+)"/g))assert.ok(ids.includes(match[1]),'timing dependency must exist');
 const shapes=[...xml.matchAll(/<p:cNvPr\b[^>]*\bid="(\d+)"[^>]*\bname="([^"]*)"/g)].map(m=>({id:m[1],name:m[2]}));assert.equal(new Set(shapes.map(s=>s.id)).size,shapes.length);
 for(const animation of slide.animations){const target=shapes.find(s=>s.name===animation.nodeId);assert.ok(target,animation.nodeId);assert.ok(xml.includes('spid="'+target.id+'"'),animation.nodeId)}
 const out=new URL('../../.local/acceptance/animation/',import.meta.url);await mkdir(out,{recursive:true});await writeFile(new URL('animation-native.pptx',out),bytes);await writeFile(new URL('slide1.xml',out),xml);await writeFile(new URL('animation.deck.json',out),JSON.stringify(deck,null,2));await writeFile(new URL('animation.html',out),portableHTML(deck,assets));
 await assert.rejects(()=>compilePPTX({...deck,slides:[{...slide,animations:[{...slide.animations[0],nodeId:'missing-target'}]}]},assets),/ANIMATION_TARGET_MISSING/);
});
