import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile,mkdir,writeFile} from 'node:fs/promises';
import JSZip from 'jszip';
import {marqueeSelection,expandSelection,selectionUnits,resizeSelection} from '../../.local/test-modules/selection.cjs';
import {compilePPTX} from '../../.local/test-modules/compiler.cjs';

const text=(id,x,y)=>({id,type:'text',role:'body',box:{x,y,w:200,h:100},z:1,text:'中文组合',style:{fontFamily:'Microsoft YaHei',fontSizePt:24,color:'#172033',align:'left',verticalAlign:'top',paddingPx:[0,0,0,0]}});
const slide={id:'test-slide',nodes:[text('first',100,100),text('second',500,100),text('third',900,100)],groups:[{id:'pair',nodeIds:['first','second']}]};

test('marquee requires complete group bounds and expansion stays inside the page',()=>{
 assert.deepEqual([...marqueeSelection(slide,{x:90,y:90,w:220,h:120})],[]);
 assert.deepEqual([...marqueeSelection(slide,{x:90,y:90,w:620,h:120})],['first','second']);
 assert.deepEqual([...expandSelection(slide,['first','missing'])],['first','second']);
 assert.equal(selectionUnits(slide,['first','third']).length,2);
});

test('group resize transforms geometry, font and table columns without mutating source',()=>{
 const table={id:'table',type:'table',box:{x:500,y:100,w:200,h:100},columns:[80,120],style:{fontFamily:'Microsoft YaHei',fontSizePt:20,cellPaddingPx:10}};
 const nodes=[text('first',100,100),table],out=resizeSelection(nodes,{x:100,y:100,w:1200,h:200});
 assert.deepEqual(out[0].box,{x:100,y:100,w:400,h:200});
 assert.deepEqual(out[1].box,{x:900,y:100,w:400,h:200});
 assert.deepEqual(out[1].columns,[160,240]);assert.equal(out[0].style.fontSizePt,48);assert.equal(out[1].style.cellPaddingPx,20);
 assert.equal(nodes[0].style.fontSizePt,24);assert.deepEqual(table.columns,[80,120]);
});

test('native PPTX exports groups with editable children, geometry and animation targets',async()=>{
 const deck=JSON.parse(await readFile(new URL('../../examples/decks/minimal.deck.json',import.meta.url),'utf8'));
 deck.schemaVersion='0.3.0';deck.slides=deck.slides.slice(0,1);const page=deck.slides[0];
 page.nodes=[text('group-title',180,200),{id:'group-table',type:'table',role:'table',box:{x:500,y:200,w:500,h:200},z:2,columns:[250,250],rows:[['项目','说明'],['组合','原生对象']],style:{fontFamily:'Microsoft YaHei',fontSizePt:18,textColor:'#172033',headerFill:'#DDE8FC',bodyFill:'#FFFFFF',borderColor:'#9EAFC9'}},{id:'group-chart',type:'chart',role:'chart',box:{x:1050,y:200,w:500,h:400},z:3,chartType:'column',categories:['甲','乙'],series:[{name:'数据',values:[3,7],color:'#245FE5'}],style:{fontFamily:'Microsoft YaHei',fontSizePt:18}}];
 page.groups=[{id:'native-group',nodeIds:page.nodes.map(n=>n.id)}];
 page.animations=[{id:'group-animation',nodeId:'group-title',effect:'fade-in',trigger:'on-click',durationMs:500,delayMs:0}];
 const bytes=await compilePPTX(deck),zip=await JSZip.loadAsync(bytes),xml=await zip.file('ppt/slides/slide1.xml').async('string');
 const group=xml.match(/<p:grpSp>[\s\S]*?<\/p:grpSp>/)?.[0];assert.ok(group,'missing native group');
 for(const node of page.nodes)assert.ok(group.includes('name="'+node.id+'"'));
 assert.match(group,/<a:tbl>/);assert.match(group,/<c:chart/);assert.match(group,/<a:chOff x="1143000" y="1270000"/);
 const ids=[...xml.matchAll(/<p:cNvPr\b[^>]*\bid="(\d+)"/g)].map(m=>m[1]);assert.equal(ids.length,new Set(ids).size);
 const textID=group.match(/<p:cNvPr[^>]*id="(\d+)"[^>]*name="group-title"/)?.[1];assert.ok(xml.includes('spid="'+textID+'"'));
 const out=new URL('../../.local/acceptance/selection-groups/',import.meta.url);await mkdir(out,{recursive:true});await writeFile(new URL('group-native.pptx',out),bytes);await writeFile(new URL('group-native.deck.json',out),JSON.stringify(deck,null,2));
 await assert.rejects(()=>compilePPTX({...deck,slides:[{...page,groups:[{id:'bad-group',nodeIds:['group-title','missing']}]}]}),/GROUP_TARGET_MISSING/);
});
