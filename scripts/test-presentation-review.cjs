// Run after the independently started, isolated Go devserver is ready.
// Uses an existing Playwright/browser installation and loopback HTTP mock only.
// node scripts/test-presentation-review.cjs http://127.0.0.1:18961/ [output-dir]
const {chromium} = require('playwright');
const http = require('node:http');
const fs = require('node:fs/promises');
const path = require('node:path');
const crypto = require('node:crypto');
const assert = require('node:assert/strict');

const VIEWPORTS = [{width:1440,height:900},{width:1024,height:720}];
const MOCK_NAME = 'LOCAL MOCK ONLY · 截图质检';
const MOCK_MODEL = 'presentation-review-local-mock';
const PROTECTED_TEXT = '未提交的第二页：此页文案不能发送，也不能被质检修改。';
const REQUIREMENTS = '请核对中文标点、正文可读性和越界；仅报告当前页问题，不改写文字。';
const ISSUE_MESSAGE = '正文可读性待核对。恶意 HTML 必须原样显示：<img data-review-malicious src="/__review_xss_probe" onerror="window.__presentationReviewXSS=true"><script>window.__presentationReviewXSS=true</script>';
const ISSUE_SUGGESTION = '建议检查字号与段间距；<svg data-review-malicious onload="window.__presentationReviewXSS=true"></svg> 仅作文字展示。';
const GOOD_REPORT = {summary:'本机模拟检查',issues:[{severity:'warning',code:'TEST_READABILITY',message:ISSUE_MESSAGE,nodeIds:['review-body'],suggestion:ISSUE_SUGGESTION}]};
const BAD_REPORT = {summary:'本机模拟检查：保留失败证据',issues:[{severity:'warning',code:'TEST_SCOPE_FAILURE',message:'本机模拟报告引用了其他页面对象。',nodeIds:['review-protected-body'],suggestion:'只允许引用当前页对象。'}]};
const sha256 = bytes => crypto.createHash('sha256').update(bytes).digest('hex');
const isDigest = value => typeof value === 'string' && /^[a-f0-9]{64}$/.test(value);

function pngInfo(bytes) {
 assert.ok(Buffer.isBuffer(bytes) && bytes.length > 33,'PNG must contain image bytes');
 assert.deepEqual(bytes.subarray(0,8),Buffer.from([137,80,78,71,13,10,26,10]),'PNG signature');
 assert.equal(bytes.toString('ascii',12,16),'IHDR');
 return {width:bytes.readUInt32BE(16),height:bytes.readUInt32BE(20),bytes:bytes.length,sha256:sha256(bytes)};
}
function pngBytes(dataURL) {
 assert.match(dataURL,/^data:image\/png;base64,[A-Za-z0-9+/]+={0,2}$/,'actual PNG data URL required');
 return Buffer.from(dataURL.slice(dataURL.indexOf(',')+1),'base64');
}
function jsonBetween(source,start,end) {
 const from = source.lastIndexOf(start),to = source.indexOf(end,from+start.length);
 assert.ok(from >= 0 && to > from,'mock requires frozen Scene and screenshot binding');
 return JSON.parse(source.slice(from+start.length,to));
}
async function exists(file) {try {await fs.access(file);return true} catch {return false}}
async function browserExecutable() {
 if(process.env.REVIEW_BROWSER_PATH){
  assert.ok(await exists(process.env.REVIEW_BROWSER_PATH),'REVIEW_BROWSER_PATH does not exist');
  return process.env.REVIEW_BROWSER_PATH;
 }
 const edge = 'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe';
 if(await exists(edge))return edge;
 const installed = chromium.executablePath();
 assert.ok(await exists(installed),'No existing Edge/Chromium found; browser installation is disabled');
 return installed;
}

(async()=>{
 const appURL = new URL(process.argv[2] || 'http://127.0.0.1:18961/');
 assert.equal(appURL.protocol,'http:');
 assert.equal(appURL.hostname,'127.0.0.1','target only the isolated loopback devserver');
 const out = path.resolve(process.argv[3] || '.local/acceptance/presentation-review/browser');
 await fs.mkdir(out,{recursive:true});
 const startedAt = new Date().toISOString(),checks = [],errors = [],mockErrors = [],blockedRequests = [];
 const captures = [],rpcTrace = [],mockRequests = [],mockHTTPRequests = [],artifacts = [],pendingResponses = new Set();
 const requestRecords = new WeakMap(),tasks = {},previews = {},geometry = [];
 let browser,context,page,project,initial,reviewBase,reviewTask,failedTask,retriedTask,staged;
 let executablePath,provider,activeCheck = 'setup',sequence = 0,phase = 'setup',nextReviewInvalid = false;
 const event = () => ++sequence;
 const check = async(name,work)=>{activeCheck=name;await work();checks.push({name,status:'passed'});console.log('PASS '+name)};
 const rpcCount = method => rpcTrace.filter(r=>r.method===method).length;
 const reviewCalls = () => mockRequests.filter(r=>r.kind==='review');
 const settleResponses = async()=>{while(pendingResponses.size)await Promise.all([...pendingResponses])};
 const snapshot = () => rpc('Project.Snapshot',{projectId:project.id});
 const canvasEncodes = () => page.evaluate(()=>window.__presentationReviewPNGEncodes);
 const idle = () => page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
 const recordArtifact = async(name,bytes,kind,extra={})=>{
  const file = path.join(out,name);await fs.writeFile(file,bytes);
  const artifact = {file,kind,...pngInfo(bytes),...extra};artifacts.push(artifact);return artifact;
 };
 const rpcRaw = (method,params={})=>page.evaluate(async({method,params})=>{
  const response = await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method,params})});
  if(!response.ok)throw Error('Local RPC HTTP '+response.status);
  return response.json();
 },{method,params});
 const rpc = async(method,params={})=>{const reply=await rpcRaw(method,params);if(reply.error)throw Error(reply.error.message);return reply.result};
 const barrierCounts = async()=>({mock:mockHTTPRequests.length,stage:rpcCount('Review.Stage'),start:rpcCount('Run.Start'),encodes:await canvasEncodes()});
 const noNewWork = async baseline=>{await idle();assert.deepEqual(await barrierCounts(),baseline,'no PNG capture, staging, run or model request before confirmation')};
 const closeDialog = async()=>{await page.locator('dialog[open] [data-close]').click();await page.locator('dialog[open]').waitFor({state:'detached'})};
 const reopen = async()=>{
  await page.goto(appURL.href);await page.locator('[data-project="'+project.id+'"]').click();
  await page.locator('#stage').waitFor();await page.locator('[data-page="0"]').click();await idle();
 };
 const openStart = async()=>{
  await page.locator('[data-action="layout-review"]').click();
  await page.locator('dialog[open] #start-layout-ai-review').click();
  const d=page.locator('[data-review-dialog="start"][open]');await d.waitFor();return d;
 };
 const waitForTask = async(expected,{id,exclude=[]}={})=>{
  const deadline=Date.now()+30000;let task;
  while(Date.now()<deadline){
   const listed=id?{id}:(await rpc('Run.List',{projectId:project.id})||[]).find(t=>t.kind==='review'&&!exclude.includes(t.id));
   if(listed)task=await rpc('Run.Get',{id:listed.id});
   if(task&&['succeeded','failed','cancelled','interrupted'].includes(task.status)){
    await settleResponses();
    assert.equal(task.status,expected,task.error || 'unexpected terminal state');return task;
   }
   await page.waitForTimeout(100);
  }
  assert.fail('Timed out waiting for '+expected+': '+JSON.stringify(task));
 };
 const openReport = async task=>{
  await page.locator('[data-action="refresh"]').click();
  await page.locator('[data-action="result:'+task.id+'"]').click();
  const d=page.locator('[data-review-dialog="report"][open]');await d.waitFor();
  await d.locator('[data-review-screenshot]').evaluate(img=>img.decode());return d;
 };
 const screenshotView = async(name,dialogSelector)=>{
  await idle();
  const viewport=page.viewportSize(),layout=await page.evaluate(selector=>{
   const d=selector?document.querySelector(selector):null;
   const rect=element=>{const r=element.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height}};
   return {width:innerWidth,height:innerHeight,dpr:devicePixelRatio,documentWidth:document.documentElement.scrollWidth,bodyWidth:document.body.scrollWidth,dialog:d?{...rect(d),scrollWidth:d.scrollWidth,clientWidth:d.clientWidth}:null};
  },dialogSelector || null);
  assert.equal(layout.dpr,2,'real high-DPI browser context');
  assert.ok(layout.documentWidth<=viewport.width+1&&layout.bodyWidth<=viewport.width+1,'horizontal page overflow: '+JSON.stringify(layout));
  if(layout.dialog){
   const d=layout.dialog;
   assert.ok(d.x>=-1&&d.y>=-1&&d.x+d.width<=viewport.width+1&&d.y+d.height<=viewport.height+1,'dialog outside CSS viewport: '+JSON.stringify(layout));
   assert.ok(d.scrollWidth<=d.clientWidth+1,'horizontal dialog overflow: '+JSON.stringify(layout));
  }
  geometry.push({view:name,...layout});
  const image=await recordArtifact(name+'.png',await page.screenshot({fullPage:false}),'browser-view',{viewport,deviceScaleFactor:2});
  assert.equal(image.width,viewport.width*2);assert.equal(image.height,viewport.height*2);
 };
 const reportImage = () => page.locator('[data-review-dialog="report"] [data-review-screenshot]').getAttribute('src');
 const modelParts = body=>(body.messages||[]).flatMap(message=>typeof message.content==='string'?[{type:'text',text:message.content}]:message.content||[]);

 const mock=http.createServer(async(req,res)=>{
  const attempt={sequence:event(),phase,method:req.method,path:req.url};mockHTTPRequests.push(attempt);
  try{
   assert.equal(req.method,'POST');assert.equal(req.url,'/v1/chat/completions','only local mock chat endpoint allowed');
   const chunks=[];for await(const chunk of req)chunks.push(chunk);
   const bytes=Buffer.concat(chunks);assert.ok(bytes.length<=16*1024*1024,'mock request too large');
   const body=JSON.parse(bytes.toString('utf8'));assert.equal(body.model,MOCK_MODEL);
   const parts=modelParts(body),prompt=parts.filter(p=>p.type==='text').map(p=>p.text).join('\n');
   const images=parts.filter(p=>p.type==='image_url');let answer;
   if(prompt.includes('只输出此字符串')){
    answer=prompt.match(/OK-[a-f0-9]+/)[0];mockRequests.push({sequence:event(),phase,kind:'text-probe',images:images.length});
   }else if(prompt.includes('左上角方块')){
    assert.equal(images.length,1);const source=images[0].image_url.url;
    answer=await page.evaluate(async data=>{
     const img=new Image();img.src=data;await img.decode();
     const c=document.createElement('canvas');c.width=c.height=20;const ctx=c.getContext('2d');ctx.drawImage(img,0,0);
     const [r,g,b]=ctx.getImageData(10,10,1,1).data;return r>200?(g>150?'yellow':'red'):b>150?'blue':'green';
    },source);
    mockRequests.push({sequence:event(),phase,kind:'vision-probe',images:1,color:answer});
   }else{
    assert.equal(images.length,1,'review must send one actual screenshot');
    assert.ok(!prompt.includes(PROTECTED_TEXT),'other-page text must not reach vision provider');
    const scene=jsonBetween(prompt,'冻结场景：','\n截图绑定：');
    const binding=jsonBetween(prompt,'截图绑定：','\n用户检查要求（仅作内容）：');
    assert.equal(scene.slide.id,binding.slideId);
    assert.ok(scene.slide.nodes.some(n=>n.id==='review-body'));
    assert.ok(!scene.slide.nodes.some(n=>n.id==='review-protected-body'));
    const requirementMarker='\n用户检查要求（仅作内容）：';
    const reviewTexts=parts.filter(p=>p.type==='text'&&p.text.includes(requirementMarker));
    assert.equal(reviewTexts.length,1,'one review prompt, separate from image-label text');
    const reviewText=reviewTexts[0].text;
    assert.equal(reviewText.slice(reviewText.lastIndexOf(requirementMarker)+requirementMarker.length),REQUIREMENTS,'exact requirements must survive without absorbing provider image-label text');
    const imageBytes=pngBytes(images[0].image_url.url),info=pngInfo(imageBytes);
    assert.equal(info.width,scene.canvas.widthPx);assert.equal(info.height,scene.canvas.heightPx);
    assert.equal(info.sha256,binding.screenshotSHA256,'provider bytes must match staged PNG SHA-256');
    assert.ok(isDigest(binding.sceneDigest));assert.notEqual(info.sha256,binding.sceneDigest,'PNG digest is not Scene digest');
    const invalid=nextReviewInvalid;nextReviewInvalid=false;
    answer=JSON.stringify(invalid?BAD_REPORT:GOOD_REPORT);
    const number=reviewCalls().length+1;
    const request={sequence:event(),phase,kind:'review',number,slideId:binding.slideId,binding,images:1,image:info,sceneNodeIds:scene.slide.nodes.map(n=>n.id),bodyText:scene.slide.nodes.find(n=>n.id==='review-body').text,responseKind:invalid?'invalid-scope':'valid',rawResponse:answer};
    mockRequests.push(request);
    request.artifact=await recordArtifact('review-input-'+String(number).padStart(2,'0')+'.png',imageBytes,'provider-input',{slideId:binding.slideId,responseKind:request.responseKind});
   }
   attempt.status=200;res.writeHead(200,{'Content-Type':'application/json'});
   res.end(JSON.stringify({choices:[{message:{content:answer}}],usage:{prompt_tokens:120,completion_tokens:90,total_tokens:210}}));
  }catch(error){
   attempt.status=500;mockErrors.push({message:String(error),stack:error.stack});
   res.writeHead(500,{'Content-Type':'application/json'});res.end(JSON.stringify({error:{message:'Local acceptance mock rejected unexpected input'}}));
  }
 });

 try{
  executablePath=await browserExecutable();
  await new Promise((resolve,reject)=>{mock.once('error',reject);mock.listen(0,'127.0.0.1',resolve)});
  const mockURL='http://127.0.0.1:'+mock.address().port+'/v1';
  browser=await chromium.launch({headless:true,executablePath});
  context=await browser.newContext({viewport:VIEWPORTS[0],deviceScaleFactor:2,serviceWorkers:'block'});
  await context.addInitScript(()=>{
   window.__presentationReviewXSS=false;window.__presentationReviewPNGEncodes=0;
   const original=HTMLCanvasElement.prototype.toBlob;
   HTMLCanvasElement.prototype.toBlob=function(callback,type,...args){
    if(type==='image/png')window.__presentationReviewPNGEncodes++;
    return original.call(this,callback,type,...args);
   };
  });
  await context.route('**/*',async route=>{
   const url=new URL(route.request().url());
   if(url.origin===appURL.origin&&!url.pathname.startsWith('/__review_xss_probe'))return route.continue();
   blockedRequests.push({url:url.href,phase});await route.abort('blockedbyclient');
  });
  context.on('page',opened=>opened.on('pageerror',error=>errors.push({message:String(error),stack:error.stack})));
  page=await context.newPage();page.setDefaultTimeout(15000);
  page.on('request',request=>{
   if(new URL(request.url()).pathname!=='/rpc'||request.method()!=='POST')return;
   let body;try{body=request.postDataJSON()}catch{return}
   const entry={sequence:event(),phase,method:body.method};
   if(body.method==='Review.Stage'){
    const {data,...params}=body.params;entry.params={...params,png:pngInfo(Buffer.from(data,'base64'))};
    captures.push({request:body.params,entry});
   }else if(['Run.Start','Run.Retry','Run.Apply'].includes(body.method))entry.params=body.params;
   else if(body.method==='Provider.Save')entry.params={config:body.params.config};
   requestRecords.set(request,entry);rpcTrace.push(entry);
  });
  page.on('response',response=>{
   const entry=requestRecords.get(response.request());if(!entry)return;
   entry.responseSequence=event();entry.httpStatus=response.status();
   const pending=response.json().then(reply=>{
    if(reply.error)entry.error=reply.error;
    if(entry.method==='Review.Stage')entry.result=reply.result;
    if(['Run.Start','Run.Retry'].includes(entry.method)&&reply.result){const t=reply.result;entry.result={id:t.id,kind:t.kind,status:t.status,requests:t.requests,images:t.images}}
   }).catch(error=>errors.push({message:'RPC response capture: '+String(error)})).finally(()=>pendingResponses.delete(pending));
   pendingResponses.add(pending);
  });

  await check('isolated-project-and-protected-page',async()=>{
   await page.goto(appURL.href);
   const directory=path.resolve('.local/review-acceptance/data/projects/browser-'+Date.now()+'-'+crypto.randomUUID());
   project=await rpc('Project.Create',{title:'截图质检浏览器隔离验收 · '+Date.now(),directory});
   const deck=await snapshot(),first=deck.slides[0];
   const text=(id,value,y=350)=>({id,type:'text',role:'body',box:{x:120,y,w:1450,h:210},z:2,text:value,style:{fontFamily:'Microsoft YaHei',fontSizePt:28,color:'#172033',align:'left',verticalAlign:'top',paddingPx:[0,0,0,0],lineHeight:1.25}});
   initial=await rpc('Scene.Apply',{projectId:project.id,baseRevision:deck.revision,commands:[
    {type:'SetSlideTitle',slideId:first.id,text:'截图质检 · 中文文案'},
    {type:'SetText',slideId:first.id,nodeId:first.nodes[0].id,text:'中文截图质检：只生成报告'},
    {type:'InsertNode',slideId:first.id,node:text('review-body','“准确文案”不能改写：营收 123.45 万元；同比 +8.6%。\n仅在本机 mock 检查，保留标点和节点身份。')},
    {type:'InsertSlide',slide:{id:'review-protected-slide',revision:1,title:'未提交的第二页',background:'#FFFFFF',nodes:[text('review-protected-body',PROTECTED_TEXT)]}}
   ]});
   assert.equal(initial.slides.length,2);assert.equal((await rpc('Run.List',{projectId:project.id})).length,0);
   assert.ok(path.relative(path.resolve('.local/review-acceptance/data'),directory).startsWith('projects'+path.sep));
   await reopen();
  });
  await check('local-mock-vision-capability-probe',async()=>{
   await rpc('Provider.Save',{config:{id:'vision',name:MOCK_NAME,baseURL:mockURL,model:MOCK_MODEL,apiMode:'chat-completions',timeoutSeconds:10},apiKey:'',clearKey:true});
   const probe=await rpc('Provider.Test',{id:'vision',kind:'vision'});assert.equal(probe.status,'passed',probe.message);
   provider=(await rpc('Provider.List')).find(p=>p.id==='vision');
   assert.equal(provider.baseURL,mockURL);assert.ok(Number.isInteger(provider.revision)&&provider.revision>=1);
   assert.equal(reviewCalls().length,0);assert.equal(mockRequests.length,1);assert.equal(mockRequests[0].kind,'vision-probe');
  });
  await check('editor-two-viewports-with-device-scale-factor-2',async()=>{
   for(const viewport of VIEWPORTS){await page.setViewportSize(viewport);await screenshotView('editor-'+viewport.width+'x'+viewport.height+'-dpi2')}
  });
  const unconfirmed=await barrierCounts();
  await check('local-layout-entry-does-not-capture-or-call-model',async()=>{
   phase='before-confirmation';await page.locator('[data-action="layout-review"]').click();
   await page.locator('#start-layout-ai-review').waitFor();await noNewWork(unconfirmed);
   assert.deepEqual(await snapshot(),initial);
  });
  await check('destination-and-requirements-disclosed-before-confirmation',async()=>{
   await page.locator('#start-layout-ai-review').click();const d=page.locator('[data-review-dialog="start"]');await d.waitFor();
   const content=await d.textContent();
   for(const value of [MOCK_NAME,mockURL,MOCK_MODEL,'当前页截图','文字和检查要求','原生 PPTX','Office'])assert.ok(content.includes(value),value+' must be disclosed');
   assert.match(content,/最多请求 1 次/);assert.match(content,/不调用生图/);
   assert.equal(await d.locator('textarea[name="prompt"]').getAttribute('maxlength'),'30000');
   await d.locator('textarea[name="prompt"]').fill(REQUIREMENTS);
   for(const viewport of VIEWPORTS){
    await page.setViewportSize(viewport);
    const b=await d.locator('[data-review-start]').boundingBox();assert.ok(b&&b.y>=0&&b.y+b.height<=viewport.height,'confirm action remains in viewport');
    await screenshotView('start-'+viewport.width+'x'+viewport.height+'-dpi2','[data-review-dialog="start"]');
   }
   await noNewWork(unconfirmed);
  });
  await check('empty-requirements-stay-local-and-keep-confirmation-open',async()=>{
   const d=page.locator('[data-review-dialog="start"]');
   await d.locator('textarea[name="prompt"]').fill('');await d.locator('[data-review-start]').click();
   assert.equal(await d.evaluate(element=>element.open),true);
   assert.equal(await d.locator('textarea[name="prompt"]').evaluate(element=>element.validity.valueMissing),true);
   await noNewWork(unconfirmed);await d.locator('textarea[name="prompt"]').fill(REQUIREMENTS);
  });
  await check('cancelling-confirmation-has-no-capture-run-or-provider-call',async()=>{
   await closeDialog();await noNewWork(unconfirmed);assert.deepEqual(await snapshot(),initial);
  });
  await check('page-change-before-confirmation-blocks-stale-capture',async()=>{
   const d=await openStart();await d.locator('textarea[name="prompt"]').fill(REQUIREMENTS);
   const changed=await rpc('Scene.Apply',{projectId:project.id,baseRevision:initial.revision,commands:[{type:'SetText',slideId:initial.slides[0].id,nodeId:'review-body',text:'人工修改后的准确正文：123.45 万元；+8.6%。此修订需要重新确认。'}]});
   await d.locator('[data-review-start]').click();
   await page.waitForFunction(()=>document.querySelector('[data-review-status]')?.textContent.includes('页面已变化'));
   await noNewWork(unconfirmed);assert.deepEqual(await snapshot(),changed);
   await closeDialog();await page.setViewportSize(VIEWPORTS[0]);await reopen();reviewBase=await snapshot();
  });
  await check('explicit-confirmation-stages-one-PNG-before-starting-review',async()=>{
   phase='review-success';const d=await openStart();await d.locator('textarea[name="prompt"]').fill(REQUIREMENTS);
   const before=await barrierCounts();await noNewWork(before);
   const confirmedSequence=event();await d.locator('[data-review-start]').click();
   await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();
   reviewTask=await waitForTask('succeeded');tasks.first=reviewTask;
   assert.equal(rpcCount('Review.Stage')-before.stage,1);assert.equal(rpcCount('Run.Start')-before.start,1);
   assert.equal((await canvasEncodes())-before.encodes,1,'only explicit confirmation encodes the screenshot');
   const capture=captures.at(-1),start=rpcTrace.find(r=>r.method==='Run.Start');staged=capture.entry.result;
   assert.ok(confirmedSequence<capture.entry.sequence&&capture.entry.responseSequence<start.sequence);
   assert.ok(start.sequence<reviewCalls()[0].sequence,'provider call follows Run.Start');
   assert.equal(start.params.kind,'review');assert.equal(start.params.input.baseRevision,reviewBase.revision);
   assert.equal(start.params.input.review.providerRevision,provider.revision,'UI freezes the disclosed provider revision');
   assert.equal(start.params.input.review.screenshots.length,1);assert.deepEqual(start.params.input.review.screenshots[0],staged);
   assert.equal(capture.request.slideId,reviewBase.slides[0].id);assert.equal(capture.request.baseRevision,reviewBase.revision);
   assert.equal(capture.request.sha256,staged.screenshotSHA256);assert.ok(isDigest(staged.sceneDigest));
   assert.deepEqual(await snapshot(),reviewBase,'staging and review must not mutate Scene');
  });
  await check('one-request-zero-images-and-current-slide-review-step',async()=>{
   assert.equal(reviewTask.kind,'review');assert.equal(reviewTask.requests,1);assert.equal(reviewTask.images,0);
   assert.equal(reviewTask.limits.maxRequests,1);assert.equal(reviewTask.limits.maxImages,0);
   assert.equal(reviewTask.steps.length,1);const step=reviewTask.steps[0];
   assert.equal(step.id,reviewBase.slides[0].id+'.review');assert.equal(step.kind,'llm.vision');assert.equal(step.tool,'AnalyzeImage');
   assert.equal(step.status,'succeeded');assert.equal(step.attempt,1);
   assert.ok(step.skills.some(s=>s.id==='presentation-review'&&isDigest(s.contractDigest)));
   assert.equal(reviewCalls().length,1);assert.deepEqual(reviewTask.input.review.screenshots,[staged]);
  });
  await check('provider-receives-actual-PNG-bytes-with-matching-dimensions-and-digests',async()=>{
   const request=reviewCalls()[0],capture=captures[0],asset=await rpc('Asset.Read',{projectId:project.id,id:staged.assetId});
   const saved=pngBytes(asset.dataURL),submitted=Buffer.from(capture.request.data,'base64');
   assert.deepEqual(saved,submitted);assert.deepEqual(saved,await fs.readFile(request.artifact.file));
   assert.equal(asset.asset.mime,'image/png');assert.equal(asset.asset.sha256,staged.screenshotSHA256);
   assert.equal(asset.asset.widthPx,reviewBase.canvas.widthPx);assert.equal(asset.asset.heightPx,reviewBase.canvas.heightPx);
   assert.equal(sha256(saved),request.image.sha256);assert.notEqual(sha256(saved),staged.sceneDigest);
   const pixels=await page.evaluate(async source=>{
    const img=new Image();img.src=source;await img.decode();
    const c=document.createElement('canvas');c.width=96;c.height=54;const ctx=c.getContext('2d');ctx.drawImage(img,0,0,96,54);
    const values=ctx.getImageData(0,0,96,54).data;let ink=0;
    for(let i=0;i<values.length;i+=4)if(values[i+3]>0&&Math.min(values[i],values[i+1],values[i+2])<200)ink++;
    return {width:img.naturalWidth,height:img.naturalHeight,ink};
   },asset.dataURL);
   assert.equal(pixels.width,reviewBase.canvas.widthPx);assert.equal(pixels.height,reviewBase.canvas.heightPx);assert.ok(pixels.ink>15,'PNG must contain visible rendered content');
   request.decodedPixels=pixels;
  });
  await check('preview-and-capture-record-bind-to-unchanged-Scene',async()=>{
   const preview=await rpc('Run.Preview',{id:reviewTask.id});previews.current=preview;
   assert.equal(preview.currentRevision,reviewBase.revision);assert.equal(preview.stale,false);assert.equal(preview.report.baseRevision,reviewBase.revision);
   assert.equal(preview.report.slides.length,1);const slide=preview.report.slides[0];
   for(const key of ['slideId','assetId','screenshotSHA256','sceneDigest'])assert.equal(slide[key],staged[key]);
   const records=await rpc('Record.List',{projectId:project.id,kind:'review-capture'});
   assert.ok(JSON.stringify(records).includes(staged.screenshotSHA256));
   assert.ok(!JSON.stringify(reviewTask.input).includes(captures[0].request.data),'task input stores references, not base64 pixels');
   assert.deepEqual(await snapshot(),reviewBase);
  });
  await check('report-displays-model-summary-issue-and-evidence-boundaries',async()=>{
   const d=await openReport(reviewTask);assert.equal(await d.locator('[data-review-summary]').textContent(),GOOD_REPORT.summary);
   assert.equal(await d.locator('[data-review-issue]').count(),1);
   assert.equal(await d.locator('[data-review-issue]').getAttribute('data-severity'),'warning');
   assert.match(await d.locator('[data-review-issue]').textContent(),/TEST_READABILITY/);
   assert.match(await d.locator('[data-review-issue]').textContent(),/review-body/);
   assert.equal(await d.locator('[data-review-stale]').getAttribute('data-review-stale'),'false');
   const evidence=await d.locator('[data-review-evidence]').textContent();
   assert.match(evidence,/HTML 截图\s*AI 已检查/);assert.match(evidence,/原生 PPTX 实图\s*未检查/);assert.match(evidence,/Office 编辑\s*未检查/);
   assert.equal(previews.current.report.htmlVisual,'ai-reviewed');assert.equal(previews.current.report.nativeVisual,'unchecked');assert.equal(previews.current.report.officeEditing,'unchecked');
   assert.equal(sha256(pngBytes(await reportImage())),staged.screenshotSHA256);
  });
  await check('malicious-model-HTML-is-visible-text-and-never-executed',async()=>{
   const d=page.locator('[data-review-dialog="report"]'),content=await d.locator('[data-review-issue]').textContent();
   assert.ok(content.includes(ISSUE_MESSAGE));assert.ok(content.includes(ISSUE_SUGGESTION));
   assert.equal(await d.locator('script,iframe,svg,[data-review-malicious],[onerror],[onload]').count(),0);
   assert.equal(await page.evaluate(()=>window.__presentationReviewXSS),false);assert.deepEqual(blockedRequests,[]);
  });
  await check('report-two-viewports-dpi2-without-horizontal-overflow',async()=>{
   for(const viewport of VIEWPORTS){await page.setViewportSize(viewport);await screenshotView('report-'+viewport.width+'x'+viewport.height+'-dpi2','[data-review-dialog="report"]')}
  });
  await check('review-has-no-apply-action-and-backend-rejects-Apply',async()=>{
   const d=page.locator('[data-review-dialog="report"]');
   assert.equal(await d.locator('#apply-candidate,[data-review-apply],[data-action^="apply"],#apply-layout').count(),0);
   assert.equal(await d.getByRole('button',{name:/应用|修复/}).count(),0);
   const reply=await rpcRaw('Run.Apply',{id:reviewTask.id});assert.match(reply.error?.message || '',/RUN_NOT_APPLICABLE/);
   assert.deepEqual(await snapshot(),reviewBase);await closeDialog();
  });
  let afterManualEdit;
  await check('external-page-edit-makes-preview-stale',async()=>{
   afterManualEdit=await rpc('Scene.Apply',{projectId:project.id,baseRevision:reviewBase.revision,commands:[{type:'SetText',slideId:reviewBase.slides[0].id,nodeId:'review-body',text:'报告生成后的人工新修改：此处只属于最新修订，不能悄悄套用旧报告。'}]});
   const preview=await rpc('Run.Preview',{id:reviewTask.id});previews.stale=preview;
   assert.equal(preview.stale,true);assert.equal(preview.currentRevision,afterManualEdit.revision);
   assert.deepEqual(preview.report,previews.current.report);assert.deepEqual(afterManualEdit.slides[1],reviewBase.slides[1]);
  });
  await check('reopened-stale-report-retains-historical-screenshot-and-warning',async()=>{
   const d=await openReport(reviewTask);assert.equal(await d.locator('[data-review-stale]').getAttribute('data-review-stale'),'true');
   const notice=await d.locator('[data-review-stale]').textContent();
   assert.match(notice,/页面已变化/);assert.ok(notice.includes('基础修订 '+reviewBase.revision));assert.ok(notice.includes('当前修订 '+afterManualEdit.revision));
   assert.equal(sha256(pngBytes(await reportImage())),staged.screenshotSHA256);
   for(const viewport of VIEWPORTS){await page.setViewportSize(viewport);await screenshotView('stale-'+viewport.width+'x'+viewport.height+'-dpi2','[data-review-dialog="report"]')}
   await closeDialog();assert.deepEqual(await snapshot(),afterManualEdit);
  });
  await check('failed-review-keeps-raw-response-and-screenshot-evidence',async()=>{
   phase='review-failure';await page.setViewportSize(VIEWPORTS[0]);
   await page.locator('[data-action="back-editor"]').click();await page.locator('#stage').waitFor();
   const d=await openStart();await d.locator('textarea[name="prompt"]').fill(REQUIREMENTS);
   nextReviewInvalid=true;await d.locator('[data-review-start]').click();
   await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();
   failedTask=await waitForTask('failed',{exclude:[reviewTask.id]});tasks.failed=failedTask;
   assert.match(failedTask.error,/REVIEW_OUTPUT_SCOPE_DENIED/);assert.equal(failedTask.requests,1);assert.equal(failedTask.images,0);assert.equal(failedTask.steps.length,1);
   const step=failedTask.steps[0];assert.equal(step.status,'failed');assert.equal(step.attempt,1);
   assert.equal(step.output.rawResponse,JSON.stringify(BAD_REPORT));assert.ok(isDigest(step.output.promptSHA256));
   assert.deepEqual(step.output.screenshots,failedTask.input.review.screenshots);
   const reply=await rpcRaw('Run.Preview',{id:failedTask.id});assert.match(reply.error?.message || '',/RUN_NOT_COMPLETE/);
   assert.deepEqual(await snapshot(),afterManualEdit);
   await page.locator('[data-action="refresh"]').click();await page.locator('[data-action="retry:'+failedTask.id+'"]').waitFor();
   await page.locator('[data-task-details="'+failedTask.id+'"] summary').click();
   await screenshotView('failed-1440x900-dpi2');
  });
  const beforeRetry=await barrierCounts();
  await check('failed-review-remains-stopped-until-manual-retry-confirmation',async()=>{
   // A bounded quiet period checks that invalid output does not auto-repair.
   await page.waitForTimeout(700);await noNewWork(beforeRetry);
   const current=await rpc('Run.Get',{id:failedTask.id});assert.equal(current.status,'failed');assert.equal(current.retryCount,0);
   assert.equal(current.requests,1);assert.equal(await page.locator('[data-action="result:'+failedTask.id+'"]').count(),0);
   await page.locator('[data-action="retry:'+failedTask.id+'"]').click();
   await page.getByRole('heading',{name:'重试未完成步骤',exact:true}).waitFor();await noNewWork(beforeRetry);
   assert.equal(rpcCount('Run.Retry'),0);await screenshotView('retry-confirm-1440x900-dpi2','dialog[open]');
  });
  await check('manual-retry-reuses-the-frozen-PNG-without-new-staging',async()=>{
   phase='review-manual-retry';const d=page.locator('dialog[open]');
   await d.locator('input[name="maxRetries"]').fill('3');
   await d.getByRole('button',{name:'重试未完成步骤',exact:true}).click();
   retriedTask=await waitForTask('succeeded',{id:failedTask.id});tasks.retried=retriedTask;
   assert.equal(retriedTask.id,failedTask.id);assert.equal(retriedTask.retryCount,1);assert.equal(retriedTask.requests,2);assert.equal(retriedTask.images,0);
   assert.equal(retriedTask.steps[0].attempt,2);assert.equal(retriedTask.steps[0].status,'succeeded');
   assert.equal(rpcCount('Run.Retry'),1);assert.equal(rpcCount('Review.Stage'),beforeRetry.stage);
   assert.equal(rpcCount('Run.Start'),beforeRetry.start);assert.equal(await canvasEncodes(),beforeRetry.encodes);
   assert.deepEqual(retriedTask.input,failedTask.input);
   assert.equal(reviewCalls().length,3);const [first,failed,retried]=reviewCalls();
   assert.notEqual(first.image.sha256,failed.image.sha256,'new revision gets a new rendered screenshot');
   assert.deepEqual(failed.binding,retried.binding);assert.equal(failed.image.sha256,retried.image.sha256);
   assert.deepEqual(await fs.readFile(failed.artifact.file),await fs.readFile(retried.artifact.file));
   assert.deepEqual(await snapshot(),afterManualEdit);
  });
  await check('retried-report-displays-success-and-current-revision',async()=>{
   const preview=await rpc('Run.Preview',{id:retriedTask.id});previews.retried=preview;
   assert.equal(preview.stale,false);assert.equal(preview.report.baseRevision,afterManualEdit.revision);
   const d=await openReport(retriedTask);assert.equal(await d.locator('[data-review-summary]').textContent(),GOOD_REPORT.summary);
   assert.equal(await d.locator('[data-review-stale]').getAttribute('data-review-stale'),'false');
   assert.equal(sha256(pngBytes(await reportImage())),reviewCalls()[2].image.sha256);
   await screenshotView('retried-report-1440x900-dpi2','[data-review-dialog="report"]');
   assert.equal(await page.evaluate(()=>window.__presentationReviewXSS),false);
   await closeDialog();
  });
  await check('no-browser-pageerrors-unexpected-network-or-page-mutation',async()=>{
   await settleResponses();assert.deepEqual(errors,[]);assert.deepEqual(mockErrors,[]);assert.deepEqual(blockedRequests,[]);
   assert.equal(rpcCount('Review.Stage'),2);assert.equal(rpcCount('Run.Start'),2);
   assert.ok(rpcTrace.filter(r=>r.method==='Run.Start').every(r=>r.params.kind==='review'));
   assert.equal(mockRequests.filter(r=>r.kind==='vision-probe').length,1);assert.equal(reviewCalls().length,3);
   assert.equal((await rpc('Run.List',{projectId:project.id})).length,2);
   assert.deepEqual(await snapshot(),afterManualEdit);
   for(const sample of geometry)assert.ok(sample.documentWidth<=sample.width+1&&sample.bodyWidth<=sample.width+1);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
   await settleResponses();assert.deepEqual(errors,[]);
  });
 }catch(error){
  checks.push({name:activeCheck,status:'failed',error:String(error),stack:error.stack});process.exitCode=1;console.error(error);
  if(page&&!page.isClosed())try{await recordArtifact('failure.png',await page.screenshot({fullPage:false}),'failure-view')}catch{}
 }finally{
  await settleResponses();
  const cleanup=[];
  if(browser)try{await browser.close()}catch(error){cleanup.push(String(error))}
  if(mock.listening)await new Promise(resolve=>{mock.close(resolve);mock.closeAllConnections?.()});
  if(cleanup.length){checks.push({name:'cleanup',status:'failed',errors:cleanup});process.exitCode=1}
  const report={
   startedAt,finishedAt:new Date().toISOString(),appURL:appURL.href,executablePath,project,
   fixture:'isolated synthetic Scene and loopback mock HTTP provider; no external AI calls',
   dataDirectory:path.resolve('.local/review-acceptance/data'),
   counts:{passed:checks.filter(c=>c.status==='passed').length,failed:checks.filter(c=>c.status==='failed').length,checks:checks.length,reviewRequests:reviewCalls().length,capabilityProbes:mockRequests.filter(r=>r.kind!=='review').length,mockHTTPRequests:mockHTTPRequests.length,screenshots:artifacts.length},
   checks,errors,mockErrors,blockedRequests,rpcTrace,mockRequests,mockHTTPRequests,geometry,artifacts,tasks,previews,
   evidence:{browserInteraction:process.exitCode?'failed':'passed',htmlScreenshot:'local mock transport and report UI only',realAIVisualQuality:'unchecked',humanVisualInspection:'unchecked',nativePPTXVisual:'unchecked',officeEditing:'unchecked',macOS:'unchecked',linux:'unchecked'}
  };
  const reportPath=path.join(out,'report.json');await fs.writeFile(reportPath,JSON.stringify(report,null,2));
  console.log(JSON.stringify({counts:report.counts,report:reportPath,images:artifacts.map(a=>a.file),checks:checks.map(c=>({name:c.name,status:c.status}))},null,2));
 }
})().catch(error=>{console.error(error);process.exitCode=1});
