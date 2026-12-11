import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {runInNewContext} from 'node:vm';
import {build} from 'esbuild';

const src=fileURLToPath(new URL('../src/',import.meta.url)).split('\\').join('/');
const seed=JSON.parse(await readFile(new URL('../../examples/decks/minimal.deck.json',import.meta.url),'utf8'));
const image={data:'iVBORw0KGgo=',sha256:'a'.repeat(64)};
const provider={id:'vision',revision:3,name:'本机视觉',baseURL:'http://127.0.0.1:5050/mock/v1',model:'test-vision',apiMode:'chat-completions',parameters:{temperature:0,response_format:{type:'json_object'}},timeoutSeconds:60,hasKey:false,tests:{vision:{status:'passed'}}};
const clone=value=>structuredClone(value);

// Bundle in memory without changing the project's build or dependencies.
async function testBundle(entry){
 const result=await build({entryPoints:[src+entry],bundle:true,platform:'node',format:'cjs',write:false,plugins:[{name:'review-test-boundaries',setup(build){
  build.onResolve({filter:/^\.\/ui$/},()=>({path:'ui',namespace:'review-test'}));
  build.onResolve({filter:/^\.\/renderer\/screenshot$/},()=>({path:'screenshot',namespace:'review-test'}));
  build.onResolve({filter:/^\.\/(templates|preview|workspace\/reference-image|workspace\/presentation)$/},()=>({path:'unrelated',namespace:'review-test'}));
  build.onResolve({filter:/\.css$/},()=>({path:'style',namespace:'review-test'}));
  build.onLoad({filter:/.*/,namespace:'review-test'},({path})=>({resolveDir:src,contents:path==='ui'?
   'export {e,button,field} from '+JSON.stringify(src+'ui.ts')+';export const dialog=(...args)=>globalThis.testUI.dialog(...args);export const notify=(...args)=>globalThis.testUI.notify(...args);export const run=(work)=>globalThis.testUI.run(work);':
   path==='screenshot'?'export const slideScreenshot=(...args)=>globalThis.testUI.screenshot(...args);':
   path==='unrelated'?'const unused=()=>{throw Error("Unrelated workflow invoked")};export {unused as fitPreview,unused as templateDialog,unused as referenceCandidateDialog,unused as presentDeck};':''}));
 }}]});
 return result.outputFiles[0].text;
}
const [reviewCode,tasksCode]=await Promise.all([testBundle('review.ts'),testBundle('tasks.ts')]);

function makeHarness(code=reviewCode){
 const deck=clone(seed);deck.revision=12;
 const slideId=deck.slides[0].id,assets={art:'data:image/png;base64,ZmFrZQ=='},calls=[],dialogs=[],errors=[],work=[];
 let revision=deck.revision,staged,handler;
 const hooks={screenshot:async()=>clone(image),dialog(title,html,setup){
  const submit={disabled:false},status={textContent:''},form={prompt:'检查清晰度',reportValidity:()=>true,querySelector:()=>submit};
  const d={title,html,dataset:{},open:true,isConnected:true,classList:{add(){}},close(){this.open=false},querySelector(selector){if(selector==='form')return form;if(selector==='[type=submit]')return submit;if(selector==='[data-review-status]')return status;throw Error('Unexpected selector: '+selector)}};
  Object.assign(d,{form,submit,status});dialogs.push(d);setup?.(d);return d;
 },notify(){},run(fn){const pending=fn().catch(error=>{errors.push(error.message)});work.push(pending);return pending}};
 const rpc=async(method,params)=>{
  calls.push({method,params:clone(params)});
  if(handler)return handler(method,params);
  if(method==='Provider.List')return [clone(provider)];
  if(method==='Project.Snapshot')return {...clone(deck),revision};
  if(method==='Review.Stage')return staged??{slideId,assetId:'review-shot',screenshotSHA256:image.sha256,sceneDigest:'b'.repeat(64)};
  if(method==='Run.Start')return {id:'review-task',projectId:'project',kind:'review',status:'queued'};
  throw Error('Unexpected RPC: '+method);
 };
 const module={exports:{}};
 runInNewContext(code,{module,exports:module.exports,structuredClone,setTimeout,clearTimeout,window:{go:{desktop:{App:{Invoke:async(method,params)=>({result:await rpc(method,JSON.parse(params))})}}}},FormData:class{constructor(form){this.prompt=form.prompt}get(){return this.prompt}},testUI:hooks});
 return {api:module.exports,deck,slideId,assets,calls,dialogs,errors,hooks,work,rpc,get revision(){return revision},set revision(value){revision=value},set stage(value){staged=value},set handler(value){handler=value}};
}
function dependencies(h){return {invoke:h.rpc,screenshot:(...args)=>h.hooks.screenshot(...args)}}
function snapshot(h){return h.api.freezeReview('project',h.deck,h.slideId,h.assets)}
function report(h){return {report:{baseRevision:h.deck.revision,slides:[{slideId:h.slideId,assetId:'review-shot',screenshotSHA256:image.sha256,sceneDigest:'b'.repeat(64),summary:'标题清晰，正文略拥挤。',issues:[{severity:'warning',code:'DENSE_TEXT',message:'正文行距偏紧。',nodeIds:[h.deck.slides[0].nodes[0].id],suggestion:'增加行距。'}]}],htmlVisual:'ai-reviewed',nativeVisual:'unchecked',officeEditing:'unchecked'},currentRevision:h.deck.revision,stale:false}}

test('review snapshot detaches deck, slide, assets and revision from subsequent edits',()=>{
 const h=makeHarness(),frozen=snapshot(h),title=h.deck.slides[0].title;
 h.deck.revision++;h.deck.slides[0].title='已修改';h.assets.art='新素材';
 assert.equal(frozen.deck.revision,12);assert.equal(frozen.deck.slides[0].title,title);assert.equal(frozen.slideId,h.slideId);assert.equal(frozen.assets.art,'data:image/png;base64,ZmFrZQ==');
 assert.throws(()=>h.api.freezeReview('project',h.deck,'missing',{}),/当前页已不可用/);
});

test('submission stages exact frozen PNG and starts one read-only review using existing retry defaults',async()=>{
 const h=makeHarness();h.deck.slides[0].title='长页面标题'.repeat(8000);
 const frozen=snapshot(h),unchanged=JSON.stringify(h.deck);let captured;
 h.hooks.screenshot=async(...args)=>{captured=args;return clone(image)};
 await h.api.submitReview(frozen,'  检查文字和布局。  ',provider,()=>true,dependencies(h));
 assert.equal(captured[0],frozen.deck.slides[0]);assert.equal(captured[1],frozen.deck);assert.equal(captured[2],frozen.assets);assert.equal(captured[3],frozen.index);
 assert.deepEqual(h.calls.map(c=>c.method),['Project.Snapshot','Review.Stage','Project.Snapshot','Provider.List','Run.Start']);
 assert.deepEqual(h.calls.find(c=>c.method==='Review.Stage').params,{projectId:'project',baseRevision:12,slideId:h.slideId,...image});
 const start=h.calls.at(-1).params;
 assert.equal(start.kind,'review');assert.equal(start.input.prompt,'检查文字和布局。');assert.equal(start.input.baseRevision,12);
 assert.deepEqual(start.limits,{maxRequests:1,maxImages:0,maxRetries:3});
 assert.deepEqual(start.input.review.screenshots,[{slideId:h.slideId,assetId:'review-shot',screenshotSHA256:image.sha256,sceneDigest:'b'.repeat(64)}]);
 assert.equal(start.input.review.providerRevision,provider.revision);
 assert.equal(JSON.stringify(h.deck),unchanged);assert.ok(!JSON.stringify(start).includes(image.data));
});

test('empty and oversized requirements fail before screenshot or RPC',async()=>{
 for(const prompt of ['  ','字'.repeat(30001)]){
  const h=makeHarness();h.hooks.screenshot=()=>{throw Error('must not capture')};
  await assert.rejects(()=>h.api.submitReview(snapshot(h),prompt,provider,()=>true,dependencies(h)),prompt.length>30000?/30000/:/请填写检查要求/);
  assert.equal(h.calls.length,0);
 }
});

test('stale revision is rejected before capture and after staging without starting a model task',async()=>{
 for(const phase of ['before','after']){
  const h=makeHarness(),frozen=snapshot(h);
  if(phase==='before'){h.revision++;h.hooks.screenshot=()=>{throw Error('must not capture')}}
  else h.hooks.screenshot=async()=>{h.revision++;return clone(image)};
  await assert.rejects(()=>h.api.submitReview(frozen,'检查',provider,()=>true,dependencies(h)),/页面已变化/);
  assert.ok(!h.calls.some(c=>c.method==='Run.Start'));
  assert.equal(h.calls.some(c=>c.method==='Review.Stage'),phase==='after');
 }
});

test('closed dialog or page switch stops after in-flight capture or staging',async()=>{
 for(const phase of ['before','capture','stage']){
  const h=makeHarness();let current=phase!=='before';
  h.hooks.screenshot=async()=>{if(phase==='capture')current=false;return clone(image)};
  const deps=dependencies(h),invoke=deps.invoke;
  deps.invoke=async(method,params)=>{const result=await invoke(method,params);if(method==='Review.Stage'&&phase==='stage')current=false;return result};
  await assert.rejects(()=>h.api.submitReview(snapshot(h),'检查',provider,()=>current,deps),/页面已变化或质检窗口已关闭/);
  assert.ok(!h.calls.some(c=>c.method==='Run.Start'));
  assert.equal(h.calls.some(c=>c.method==='Review.Stage'),phase==='stage');
 }
});

test('stage response must retain slide, screenshot digest and immutable asset binding',async()=>{
 for(const changed of [{slideId:'wrong-page'},{screenshotSHA256:'c'.repeat(64)},{assetId:''},{sceneDigest:''}]){
  const h=makeHarness();h.stage={slideId:h.slideId,assetId:'review-shot',screenshotSHA256:image.sha256,sceneDigest:'b'.repeat(64),...changed};
  await assert.rejects(()=>h.api.submitReview(snapshot(h),'检查',provider,()=>true,dependencies(h)),/截图暂存结果/);
  assert.ok(!h.calls.some(c=>c.method==='Run.Start'));
 }
});

test('mode, parameters, timeout and destination changes require renewed disclosure',async()=>{
 for(const changed of [{mode:'responses'},{parameters:{temperature:1}},{timeoutSeconds:90},{baseURL:'http://different.local/v1'},{model:'other-vision'},{name:'other name'},{newCapability:false}]){
  const h=makeHarness(),deps=dependencies(h),invoke=deps.invoke;
  deps.invoke=async(method,params)=>method==='Provider.List'?[{...clone(provider),...changed}]:invoke(method,params);
  await assert.rejects(()=>h.api.submitReview(snapshot(h),'检查',provider,()=>true,deps),/视觉服务配置已变化/);
  assert.ok(!h.calls.some(c=>c.method==='Run.Start'));
 }
});

test('test results, key metadata and object key order do not invalidate disclosure',async()=>{
 const h=makeHarness(),deps=dependencies(h),invoke=deps.invoke;
 deps.invoke=async(method,params)=>method==='Provider.List'?[{...clone(provider),tests:{vision:{status:'failed'}},hasKey:true,parameters:{response_format:{type:'json_object'},temperature:0}}]:invoke(method,params);
 await h.api.submitReview(snapshot(h),'检查',provider,()=>true,deps);
 assert.equal(h.calls.at(-1).method,'Run.Start');
});

test('confirmation discloses actual vision service with escaped text and sends nothing until submit',async()=>{
 const h=makeHarness(),real={...clone(provider),name:'视觉<script>alert(1)</script>',model:'vision" onfocus="bad',baseURL:'http://localhost:5050/mock?a=1&b=2'};
 h.handler=async(method)=>{assert.equal(method,'Provider.List');return [{id:'llm',name:'Wrong text provider',baseURL:'https://wrong.invalid',model:'wrong'},real]};
 const d=await h.api.startSlideReview('project',h.deck,h.slideId,h.assets,()=>{});
 assert.deepEqual(h.calls.map(c=>c.method),['Provider.List']);assert.equal(d.dataset.reviewDialog,'start');
 assert.match(d.html,/视觉&lt;script&gt;/);assert.match(d.html,/vision&quot; onfocus=&quot;bad/);assert.match(d.html,/http:\/\/localhost:5050\/mock\?a=1&amp;b=2/);
 assert.doesNotMatch(d.html,/<script>|Wrong text provider/);assert.match(d.html,/当前页截图、文字和检查要求/);assert.match(d.html,/data-review-start/);assert.match(d.html,/maxlength="30000"/);
 let captureCount=0;h.hooks.screenshot=async()=>{captureCount++;return clone(image)};
 d.close();d.form.onsubmit({preventDefault(){}});await Promise.all(h.work);
 assert.equal(captureCount,0);assert.equal(h.calls.length,1);assert.match(h.errors[0],/窗口已关闭/);
});

test('confirmation starts once on submit and stops when closed during screenshot',async()=>{
 for(const closeDuringCapture of [false,true]){
  const h=makeHarness();let started=0,release,captureStarted;
  const capturing=new Promise(resolve=>{captureStarted=resolve});
  h.hooks.screenshot=async()=>{captureStarted();return new Promise(resolve=>{release=()=>resolve(clone(image))})};
  const d=await h.api.startSlideReview('project',h.deck,h.slideId,h.assets,()=>started++);
  d.form.onsubmit({preventDefault(){}});d.form.onsubmit({preventDefault(){}});await capturing;
  assert.equal(d.submit.disabled,true);if(closeDuringCapture)d.close();release();await Promise.all(h.work);
  assert.equal(started,closeDuringCapture?0:1);assert.equal(h.calls.filter(c=>c.method==='Run.Start').length,closeDuringCapture?0:1);
  assert.equal(h.calls.filter(c=>c.method==='Review.Stage').length,closeDuringCapture?0:1);
 }
});

test('missing vision config disables submit without falling back to text/image services',async()=>{
 const h=makeHarness();h.handler=async()=>[{...provider,id:'llm'}];
 const d=await h.api.startSlideReview('project',h.deck,h.slideId,h.assets,()=>assert.fail('must not start'));
 assert.match(d.html,/data-review-start[^>]+disabled/);assert.match(d.html,/请先在设置中配置视觉服务/);
 d.form.onsubmit({preventDefault(){}});assert.equal(h.work.length,0);assert.equal(h.calls.length,1);
});

test('report escapes summary, severity, node IDs and suggestions without an apply action',()=>{
 const h=makeHarness(),preview=report(h),slide=preview.report.slides[0],attack='<img src=x onerror="bad">';
 slide.summary=attack;slide.slideId=attack;slide.issues[0]={severity:'error',code:attack,message:attack,nodeIds:[attack],suggestion:attack};
 const html=h.api.reviewReportHTML(preview,{'review-shot':'data:image/png;base64,'+image.data});
 assert.match(html,/data-review-screenshot/);assert.match(html,/data-review-summary/);assert.match(html,/data-severity="error"/);assert.match(html,/&lt;img src=x onerror=&quot;bad&quot;&gt;/);
 assert.doesNotMatch(html,/<img src=x|<script|apply-candidate|应用候选/);assert.match(html,/原生 PPTX 实图 <span>未检查/);assert.match(html,/Office 编辑 <span>未检查/);assert.match(html,/AI 仅检查已提交的 HTML 页面截图/);
 for(const src of ['https://remote.invalid/pixel','javascript:bad','data:text/html;base64,PHNjcmlwdD4=','data:image/png;base64,AA" onerror="bad']){
  const missing=h.api.reviewReportHTML(preview,{'review-shot':src});assert.match(missing,/data-review-screenshot-error/);assert.doesNotMatch(missing,/<img\b/);
 }
});

test('stale flag or revision mismatch marks old reports; no issues does not mean passed',()=>{
 const h=makeHarness();
 for(const stale of [{stale:true,currentRevision:12},{stale:false,currentRevision:13}]){
  const html=h.api.reviewReportHTML({...report(h),...stale},{});assert.match(html,/data-review-stale="true"/);assert.match(html,/页面已变化/);
 }
 const preview=report(h);preview.report.slides[0].issues=[];
 const html=h.api.reviewReportHTML(preview,{});assert.match(html,/data-review-stale="false"/);assert.match(html,/AI 未报告具体问题；仍需人工检查/);
});

test('review task exposes report action and routes preview/assets without candidate apply',async()=>{
 const h=makeHarness(tasksCode),preview=report(h),task={id:'review-task',projectId:'project',kind:'review',status:'succeeded',steps:[{id:h.slideId+'.review',status:'succeeded'}]};
 h.handler=async(method,params)=>{
  if(method==='Run.List')return [task];if(method==='Run.Preview')return preview;
  if(method==='Asset.Read'){assert.deepEqual(params,{projectId:'project',id:'review-shot'});return {dataURL:'data:image/png;base64,'+image.data}}
  assert.fail('Unexpected review action: '+method);
 };
 const action={dataset:{action:'result:review-task'}},root={isConnected:true,innerHTML:'',querySelectorAll:selector=>selector==='[data-action]'?[action]:[]};
 const dispose=await h.api.tasksView(root,{id:'project',title:'演示稿'},()=>assert.fail('must not apply/open project'),()=>{},()=>{});
 assert.match(root.innerHTML,/AI 当前页质检/);assert.match(root.innerHTML,/AI 当前页截图质检/);assert.match(root.innerHTML,/查看质检报告/);assert.doesNotMatch(root.innerHTML,/查看修改候选/);
 await action.onclick();assert.deepEqual(h.calls.map(c=>c.method),['Run.List','Run.Preview','Asset.Read']);
 assert.equal(h.dialogs.at(-1).dataset.reviewDialog,'report');assert.match(h.dialogs.at(-1).html,/data-review-screenshot/);assert.doesNotMatch(h.dialogs.at(-1).html,/apply-candidate/);dispose();
});

test('unavailable screenshot keeps summary and issues readable',async()=>{
 const h=makeHarness(),preview=report(h);h.handler=async(method)=>{if(method==='Run.Preview')return preview;throw Error('Missing local asset')};
 const d=await h.api.reviewReportDialog({id:'review-task',projectId:'project'});
 assert.match(d.html,/截图读取失败/);assert.match(d.html,/DENSE_TEXT/);assert.match(d.html,/标题清晰/);
});
