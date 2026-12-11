// Synthetic acceptance data, compiled through the application's existing exporter.
const fs=require('node:fs/promises');
const path=require('node:path');
const {compilePPTX}=require('../.local/test-modules/compiler.cjs');
const {portableHTML}=require('../.local/test-modules/render.cjs');

(async()=>{
 const out=path.resolve(process.argv[2]||'.local/acceptance/wps-native/fixture');
 const deck=JSON.parse(await fs.readFile('examples/decks/minimal.deck.json','utf8'));
 deck.id='deck-office-acceptance';deck.title='WPS 原生对象验收';deck.schemaVersion='0.3.0';
 deck.frame.footerText='AI PPT Agent · 合成验收数据';
 const text=(id,value,box,size=28)=>({id,type:'text',role:'body',box,z:10,text:value,style:{fontFamily:'Microsoft YaHei',fontSizePt:size,color:'#123047',align:'left',verticalAlign:'top',paddingPx:[0,0,0,0],lineHeight:1.2}});
 const slide=(id,title,nodes)=>({id,revision:1,title,background:'#FFFFFF',notes:['仅用于本机 WPS 验收，所有数值均为合成数据。'],nodes:[text(id+'-title',title,{x:120,y:90,w:1680,h:150},32),...nodes]});
 const chart=(id,type)=>({id,type:'chart',role:'chart',box:{x:180,y:300,w:1560,h:570},z:10,chartType:type,categories:['甲','乙','丙'],series:[{name:'合成数据',values:[4,7,5],color:'#19A7AE'}],style:{fontFamily:'Microsoft YaHei',fontSizePt:18,showLegend:true}});
 deck.slides=[
  slide('native-text','中文文字与原生形状',[
   text('editable-text','准确文案：营收 123.45 万元；同比 +8.6%。',{x:150,y:360,w:1620,h:200},28),
   {id:'editable-shape',type:'shape',role:'accent',box:{x:150,y:680,w:650,h:140},z:1,shape:'roundRect',fill:'#DFF2F3',strokeColor:'#19A7AE',strokeWidthPt:1}
  ]),
  slide('native-table','表格单元格可编辑',[{id:'editable-table',type:'table',role:'table',box:{x:150,y:330,w:1620,h:450},z:10,columns:[540,540,540],rows:[['项目','第一期','第二期'],['合成指标 A','12','18'],['合成指标 B','20','25']],style:{fontFamily:'Microsoft YaHei',fontSizePt:24,textColor:'#123047',headerFill:'#DFF2F3',bodyFill:'#FFFFFF',borderColor:'#C5D9E2',cellPaddingPx:16}}]),
  slide('native-column','柱状图保留可编辑源数据',[chart('editable-column','column')]),
  slide('native-line','折线图保留可编辑源数据',[chart('editable-line','line')]),
  slide('native-animation','按顺序播放原生动画',[
   text('animated-first','第一步 · 淡入',{x:180,y:350,w:1500,h:170},38),
   text('animated-second','第二步 · 从左擦入',{x:180,y:610,w:1500,h:170},38)
  ])
 ];
 deck.slides[4].animations=[
  {id:'first-in',nodeId:'animated-first',effect:'fade-in',trigger:'on-click',durationMs:1200,delayMs:0},
  {id:'second-in',nodeId:'animated-second',effect:'wipe-in',direction:'left',trigger:'on-click',durationMs:1200,delayMs:0},
  {id:'first-out',nodeId:'animated-first',effect:'fade-out',trigger:'on-click',durationMs:1200,delayMs:0}
 ];
 await fs.mkdir(out,{recursive:true});
 await fs.writeFile(path.join(out,'native.deck.json'),JSON.stringify(deck,null,2));
 await fs.writeFile(path.join(out,'native.pptx'),await compilePPTX(deck,{}));
 await fs.writeFile(path.join(out,'native.html'),portableHTML(deck,{}));
 const animation={...deck,slides:[deck.slides[4]]};
 await fs.writeFile(path.join(out,'animation.deck.json'),JSON.stringify(animation,null,2));
 await fs.writeFile(path.join(out,'animation.pptx'),await compilePPTX(animation,{}));
 console.log(JSON.stringify({directory:out,pages:deck.slides.length}));
})().catch(error=>{console.error(error);process.exitCode=1});
