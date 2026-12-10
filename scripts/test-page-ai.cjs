// Local mock responses verify page targeting and persistence, not model quality.
const {chromium}=require('playwright');
const http=require('node:http');
const fs=require('node:fs/promises');
const path=require('node:path');
const assert=require('node:assert/strict');

(async()=>{
 const out=path.resolve(process.argv[3]||'.local/acceptance/page-ai');
 await fs.mkdir(out,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REVIEW_BROWSER_PATH?{executablePath:process.env.REVIEW_BROWSER_PATH}:{})});
 const context=await browser.newContext({viewport:{width:1440,height:900},deviceScaleFactor:2});
 const page=await context.newPage(),checks=[],errors=[],requests=[];
 page.on('pageerror',error=>errors.push(String(error)));
 const text=(id,value,y=300)=>({id,type:'text',role:'body',box:{x:120,y,w:1300,h:120},z:2,text:value,style:{fontFamily:'Microsoft YaHei',fontSizePt:28,color:'#172033',align:'left',verticalAlign:'top',paddingPx:[0,0,0,0],lineHeight:1.2}});
 const mock=http.createServer(async(req,res)=>{
  try{
   const chunks=[];for await(const chunk of req)chunks.push(chunk);
   const body=JSON.parse(Buffer.concat(chunks).toString()),parts=(body.messages||[]).flatMap(m=>typeof m.content==='string'?[{type:'text',text:m.content}]:m.content);
   const prompt=parts.filter(p=>p.type==='text').map(p=>p.text).join('\n');let answer;
   if(prompt.includes('只输出此字符串'))answer=prompt.match(/OK-[a-f0-9]+/)[0];
   else if(prompt.includes('左上角方块')){
    const source=parts.find(p=>p.type==='image_url').image_url.url;
    answer=await page.evaluate(async data=>{const img=new Image();img.src=data;await img.decode();const c=document.createElement('canvas');c.width=c.height=20;const ctx=c.getContext('2d');ctx.drawImage(img,0,0);const [r,g,b]=ctx.getImageData(10,10,1,1).data;return r>200?(g>150?'yellow':'red'):b>150?'blue':'green'},source);
   }else if(prompt.includes('准确文案：')){
    const plan=JSON.parse(prompt.split('准确文案：')[1].split('\n')[0]);
    requests.push({kind:'reconstruct',pageId:plan.id,design:plan.design,images:parts.filter(p=>p.type==='image_url').length});
    const slide={id:plan.id,revision:1,title:plan.title,background:'#F4F0E5',referenceImageAssetId:prompt.match(/referenceImageAssetId=([A-Za-z0-9_-]+)/)[1],notes:plan.notes||[],nodes:[text('mock-title',plan.title,130),...plan.points.map((p,i)=>text('mock-body-'+i,p,340+i*140))]};
    answer=JSON.stringify(slide);
   }else if(prompt.includes('基础页面：')){
    const deck=JSON.parse(prompt.split('基础页面：')[1].split('\n允许范围：')[0]),scope=JSON.parse(prompt.split('允许范围：')[1].split('\n标注：')[0]);
    assert.equal(deck.slides.length,1);const slide=deck.slides[0];requests.push({kind:'edit',pageId:slide.id,scope});
    const target=scope.nodeIds?.length?scope.nodeIds[0]:slide.nodes[0]?.id;
    answer=JSON.stringify({commands:target?[{type:'SetText',slideId:slide.id,nodeId:target,text:'AI 修改后的本页内容'}]:[{type:'InsertNode',slideId:slide.id,node:text('mock-created','AI 制作的空白页内容')}],explanation:'本地模拟：只修改目标页面'});
   }else throw Error('Unexpected mock input');
   res.writeHead(200,{'Content-Type':'application/json'});res.end(JSON.stringify({choices:[{message:{content:answer}}]}));
  }catch(error){errors.push(String(error));res.writeHead(500);res.end('Mock rejected input')}
 });
 await new Promise(resolve=>mock.listen(0,'127.0.0.1',resolve));
 const rpc=(method,params={})=>page.evaluate(async({method,params})=>{const r=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method,params})}).then(r=>r.json());if(r.error)throw Error(r.error.message);return r.result},{method,params});
 const check=name=>checks.push({name,status:'passed'});
 let project;
 try{
  await page.goto(process.argv[2]||'http://127.0.0.1:18801/');
  project=await rpc('Project.Create',{title:'当前页 AI 流程验收 · '+Date.now()});
  let deck=await rpc('Project.Snapshot',{projectId:project.id});const firstId=deck.slides[0].id,secondId='page-ai-second',thirdId='page-ai-empty';
  deck=await rpc('Scene.Apply',{projectId:project.id,baseRevision:deck.revision,commands:[{type:'InsertNode',slideId:firstId,node:text('first-protected','第一页必须保持的内容')},{type:'InsertSlide',slide:{id:secondId,revision:1,title:'本页内容',background:'#FFFFFF',nodes:[text('second-before','本页原有正文')]}},{type:'InsertSlide',slide:{id:thirdId,revision:1,title:'空白页',background:'#FFFFFF',nodes:[]}}]});
  const reopen=async(index=1)=>{await page.reload();await page.locator('[data-project="'+project.id+'"]').click();await page.locator('#stage').waitFor();await page.locator('[data-page="'+index+'"]').click()};
  await reopen();
  assert.equal(await page.locator('[data-action="make-page"]').count(),0);assert.equal(await page.locator('[data-action="page-ai"]').isEnabled(),true);
  check('page-ai-entry-without-reference');
  const data=await page.evaluate(()=>{const c=document.createElement('canvas');c.width=960;c.height=540;const x=c.getContext('2d');x.fillStyle='#f4f0e5';x.fillRect(0,0,960,540);x.fillStyle='#385268';x.fillRect(590,0,370,540);x.font='bold 54px Microsoft YaHei';x.fillText('山水之间',70,180);x.font='24px Microsoft YaHei';x.fillText('准确文案与版式参考',70,250);return c.toDataURL('image/png').split(',')[1]});
  await page.locator('[data-action="reference-source"]').click();await page.locator('#reference-file').setInputFiles({name:'本页参考.png',mimeType:'image/png',buffer:Buffer.from(data,'base64')});
  await page.waitForFunction(()=>!document.querySelector('#reference-upload-make')?.disabled);await page.locator('#reference-upload-make').click();await page.locator('#reconstruct-title').waitFor();
  deck=await rpc('Project.Snapshot',{projectId:project.id});const uploaded=structuredClone(deck.slides[1]);assert.ok(uploaded.referenceImageAssetId);assert.equal((await rpc('Run.List',{projectId:project.id})).length,0);
  await page.locator('#reconstruct-preview').evaluate(img=>img.decode());assert.equal(await page.locator('#reconstruct-reference').inputValue(),uploaded.referenceImageAssetId);assert.match(await page.locator('dialog h2').textContent(),/制作本页/);assert.match(await page.locator('#reconstruct-disclosure').textContent(),/本次发送1张参考图/);assert.doesNotMatch(await page.locator('#reconstruct-disclosure').textContent(),/多图视觉/);
  await page.locator('#reconstruct-title').fill('山水之间');await page.locator('#reconstruct-points').fill('');await page.locator('#reconstruct-start').click();assert.match(await page.locator('#reconstruct-status').textContent(),/至少一条/);check('upload-continues-to-page-making-with-local-validation');
  await page.locator('#reconstruct-points').fill('准确正文第一条。\n准确正文第二条。');await page.locator('#reconstruct-design').fill('保留左文右图，文字可编辑。');
  await page.screenshot({path:path.join(out,'make-page-1440.png')});await page.setViewportSize({width:1024,height:720});
  const startBox=await page.locator('#reconstruct-start').boundingBox();assert.ok(startBox.y>=0&&startBox.y+startBox.height<=720);await page.screenshot({path:path.join(out,'make-page-1024.png')});check('page-making-form-and-action-at-two-sizes');
  await page.getByRole('button',{name:'关闭',exact:true}).click();
  for(const [id,capability] of [['vision','vision'],['llm','text']]){await rpc('Provider.Save',{config:{id,name:'LOCAL MOCK ONLY',baseURL:'http://127.0.0.1:'+mock.address().port+'/v1',model:'page-ai-mock',apiMode:'chat-completions',timeoutSeconds:10},apiKey:''});const test=await rpc('Provider.Test',{id,kind:capability});assert.equal(test.status,'passed',test.message)}
  await page.locator('[data-action="make-page"]').click();await page.locator('#reconstruct-title').fill('山水之间');await page.locator('#reconstruct-points').fill('准确正文第一条。\n准确正文第二条。');await page.locator('#reconstruct-design').fill('保留左文右图，文字可编辑。');await page.locator('#reconstruct-start').click();
  await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();
  const result=async kind=>{await page.waitForFunction(async({projectId,kind})=>{const r=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method:'Run.List',params:{projectId}})}).then(r=>r.json());return r.result?.some(t=>t.kind===kind&&t.status==='succeeded')},{projectId:project.id,kind});await page.locator('[data-action="refresh"]').click();const tasks=await rpc('Run.List',{projectId:project.id});const task=tasks.find(t=>t.kind===kind&&t.status==='succeeded');await page.locator('[data-action="result:'+task.id+'"]').click();await page.locator('#apply-candidate').waitFor();return task};
  const task=await result('reconstruct');assert.equal(task.requests,1);assert.equal(task.images,0);assert.equal(task.input.plan.pages[0].id,secondId);assert.equal(task.input.plan.pages[0].design,'保留左文右图，文字可编辑。');assert.equal(requests.find(r=>r.kind==='reconstruct').images,1);assert.equal((await rpc('Project.Snapshot',{projectId:project.id})).revision,deck.revision);
  assert.match(await page.locator('#candidate-counter').textContent(),/第 2 页/);assert.equal(await page.locator('#candidate-next').isDisabled(),true);await page.frameLocator('iframe[title="候选预览"]').getByText('准确正文第一条。',{exact:true}).waitFor();await page.screenshot({path:path.join(out,'candidate-page-2-1024.png')});check('image-only-reconstruction-candidate-targets-second-page-before-apply');
  await page.locator('#apply-candidate').click();await page.locator('#stage').waitFor();assert.equal(await page.locator('.slide-thumb.active').getAttribute('data-page'),'1');let current=await rpc('Project.Snapshot',{projectId:project.id});assert.deepEqual(current.slides[0],deck.slides[0]);assert.deepEqual(current.slides[2],deck.slides[2]);assert.equal(current.slides[1].title,'山水之间');assert.ok(current.slides[1].nodes.every(n=>n.type==='text'));check('apply-changes-only-target-and-returns-to-second-page');
  await page.locator('[data-action="undo"]').click();await page.waitForFunction(()=>!!document.querySelector('[data-hit="second-before"]'));current=await rpc('Project.Snapshot',{projectId:project.id});assert.equal(current.slides[1].referenceImageAssetId,uploaded.referenceImageAssetId);check('one-undo-restores-page-and-retains-reference');
  await page.locator('[data-action="redo"]').click();await page.waitForFunction(()=>!!document.querySelector('[data-hit="mock-title"]'));
  await page.locator('[data-action="page-ai"]').click();assert.equal(await page.locator('#inspector').isVisible(),true);await page.locator('#ai-prompt').fill('修改本页正文，其他页面保持原文。');await page.locator('#ai-edit-scope').selectOption('page');const editBox=await page.locator('[data-action="ai-edit"]').boundingBox();assert.ok(editBox.y>=0&&editBox.y+editBox.height<=695);await page.screenshot({path:path.join(out,'page-ai-1024.png')});
  await page.setViewportSize({width:1440,height:900});await page.locator('[data-action="tab:properties"]').click();await page.locator('[data-action="tab:ai"]').click();assert.equal(await page.locator('#ai-prompt').inputValue(),'修改本页正文，其他页面保持原文。');await page.screenshot({path:path.join(out,'page-ai-1440.png')});check('page-ai-drawer-opens-and-prompt-survives-panel-switch');
  await page.locator('[data-action="ai-edit"]').click();await page.locator('#start-ai-edit').click();await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();const edit=await result('edit');assert.deepEqual(edit.input.scope,{slideIds:[secondId],nodeIds:[],wholeDeck:false});await page.locator('#apply-candidate').click();await page.locator('#stage').waitFor();assert.equal(await page.locator('.slide-thumb.active').getAttribute('data-page'),'1');check('text-edit-task-scope-and-return-to-current-page');
  await page.locator('[data-action="tab:layers"]').click();await page.locator('[data-layer="mock-body-0"]').click();await page.locator('[data-action="page-ai"]').click();assert.equal(await page.locator('#ai-edit-scope').inputValue(),'selection');await page.locator('#ai-prompt').fill('只改这个正文对象');await page.locator('[data-action="ai-edit"]').click();await page.locator('#start-ai-edit').click();await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();await page.waitForFunction(async projectId=>{const r=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method:'Run.List',params:{projectId}})}).then(r=>r.json());return r.result?.filter(t=>t.kind==='edit'&&t.status==='succeeded').length===2},project.id);const selectedTask=await result('edit');assert.deepEqual(selectedTask.input.scope.nodeIds,['mock-body-0']);
  current=await rpc('Project.Snapshot',{projectId:project.id});await rpc('Scene.Apply',{projectId:project.id,baseRevision:current.revision,commands:[{type:'SetSlideTitle',slideId:secondId,text:'后续人工修改'}]});await page.locator('#apply-candidate').click();await page.waitForFunction(()=>document.querySelector('#candidate-status')?.textContent.includes('REVISION_CONFLICT'));assert.equal(await page.locator('#apply-candidate').isDisabled(),true);assert.match(await page.locator('#candidate-summary').textContent(),/页面已变化/);check('selected-object-scope-and-late-candidate-conflict');
  await page.screenshot({path:path.join(out,'late-candidate-1440.png')});await page.getByRole('button',{name:'关闭',exact:true}).click();await reopen(2);await page.locator('[data-action="page-ai"]').click();await page.locator('#ai-prompt').fill('制作一页课程目标，给出可编辑文字。');await page.locator('[data-action="ai-edit"]').click();await page.locator('#start-ai-edit').click();await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();await page.waitForFunction(async projectId=>{const r=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method:'Run.List',params:{projectId}})}).then(r=>r.json());return r.result?.filter(t=>t.kind==='edit'&&t.status==='succeeded').length===3},project.id);const emptyEdit=await result('edit');assert.deepEqual(emptyEdit.input.scope.slideIds,[thirdId]);assert.match(await page.locator('#candidate-counter').textContent(),/第 3 页/);await page.locator('#apply-candidate').click();await page.locator('#stage').waitFor();assert.equal(await page.locator('.slide-thumb.active').getAttribute('data-page'),'2');current=await rpc('Project.Snapshot',{projectId:project.id});assert.equal(current.slides[2].nodes[0].text,'AI 制作的空白页内容');assert.equal(current.slides[1].title,'后续人工修改');check('blank-current-page-can-be-made-with-text-request');
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);assert.deepEqual(errors,[]);check('no-browser-errors-or-page-overflow');
 }catch(error){checks.push({name:'execution',status:'failed',error:String(error)});await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});process.exitCode=1}
 finally{await fs.writeFile(path.join(out,'report.json'),JSON.stringify({project,checks,errors,requests,fixture:'local synthetic provider, no external model calls',visualQuality:'unchecked',officeEditing:'unchecked'},null,2));await browser.close();await new Promise(resolve=>mock.close(resolve))}
 console.log(JSON.stringify({checks,errors}));
})().catch(error=>{console.error(error);process.exitCode=1});
