// Exercise the visible image menu, file chooser and real Go persistence.
// Use an isolated devserver data root; no model calls are made.
const {chromium}=require('playwright');
const fs=require('node:fs/promises');
const path=require('node:path');
const assert=require('node:assert/strict');

(async()=>{
 const out=path.resolve(process.argv[3]||'.local/acceptance/image-insertion');
 await fs.mkdir(out,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REVIEW_BROWSER_PATH?{executablePath:process.env.REVIEW_BROWSER_PATH}:{})});
 const context=await browser.newContext({viewport:{width:1440,height:900},deviceScaleFactor:2});
 const page=await context.newPage(),checks=[],errors=[];
 page.on('pageerror',error=>errors.push(String(error)));
 const check=name=>checks.push({name,status:'passed'});
 const rpc=(method,params={})=>page.evaluate(async({method,params})=>{
  const reply=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method,params})}).then(r=>r.json());
  if(reply.error)throw Error(reply.error.message);return reply.result;
 },{method,params});
 const summary=page.locator('#insert-image-menu summary');
 const assertMenuReachable=async()=>{
  await page.waitForFunction(()=>{
   const menu=document.querySelector('#insert-image-menu');if(!menu?.open)return false;
   return [...menu.querySelectorAll('button')].every(button=>{const r=button.getBoundingClientRect();return button.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2))});
  },null,{timeout:3000});
  const r=await page.locator('.insert-image-options').boundingBox(),v=page.viewportSize();
  assert.ok(r.x>=7&&r.y>=7&&r.x+r.width<=v.width-7&&r.y+r.height<=v.height-7);
 };
 const choose=async(action,file)=>{
  const pending=page.waitForEvent('filechooser');
  await page.locator('[data-action="'+action+'"]').click();
  const chooser=await pending;
  assert.equal(await chooser.element().getAttribute('accept'),'image/png,image/jpeg');
  await chooser.setFiles(file);
 };
 const saved=revision=>page.waitForFunction(rev=>document.querySelector('#save-status')?.textContent.includes('修订 '+rev),revision);
 const renderedImage=async id=>{
  const image=page.frameLocator('#slide-frame').locator('[data-node="'+id+'"] img');
  await image.evaluate(img=>img.decode());
  return image.evaluate(img=>({width:img.naturalWidth,height:img.naturalHeight}));
 };
 let project;
 try{
  await page.goto(process.argv[2]||'http://127.0.0.1:18851/');
  project=await rpc('Project.Create',{title:'图片插入回归 · '+Date.now()});
  await page.reload();await page.locator('[data-project="'+project.id+'"]').click();await page.locator('#stage').waitFor();
  let deck=await rpc('Project.Snapshot',{projectId:project.id});
  await summary.click();await assertMenuReachable();
  assert.equal(await page.locator('.editor-toolbar').evaluate(el=>getComputedStyle(el).overflowX),'auto');
  await page.screenshot({path:path.join(out,'menu-1440x900-dpi2.png')});check('menu-visible-and-clickable-outside-scroll-toolbar');
  await summary.press('Escape');assert.equal(await page.locator('#insert-image-menu').evaluate(el=>el.open),false);
  assert.equal(await summary.evaluate(el=>document.activeElement===el),true);check('escape-closes-menu-and-restores-focus');
  await summary.press('Enter');await assertMenuReachable();
  await page.locator('.stage-heading>span:last-child').click();assert.equal(await page.locator('#insert-image-menu').evaluate(el=>el.open),false);check('keyboard-open-and-outside-click-dismiss');
  await summary.click();await assertMenuReachable();
  await page.setViewportSize({width:1024,height:720});await assertMenuReachable();
  await page.waitForFunction(()=>{const trigger=document.querySelector('#insert-image-menu summary').getBoundingClientRect(),menu=document.querySelector('.insert-image-options').getBoundingClientRect();return Math.abs(trigger.left-menu.left)<1});
  await page.screenshot({path:path.join(out,'menu-1024x720-dpi2.png')});check('open-menu-stays-anchored-after-window-resize');
  const toolbar=page.locator('.editor-toolbar');
  await toolbar.evaluate(el=>{el.style.maxWidth='560px';el.scrollLeft=100});
  assert.ok(await toolbar.evaluate(el=>el.scrollLeft)>0);
  await page.waitForFunction(()=>{const trigger=document.querySelector('#insert-image-menu summary').getBoundingClientRect(),menu=document.querySelector('.insert-image-options').getBoundingClientRect();return Math.abs(trigger.left-menu.left)<1});
  await assertMenuReachable();check('menu-follows-horizontal-toolbar-scroll');
  await toolbar.evaluate(el=>{el.style.maxWidth='';el.scrollLeft=0});
  await summary.press('Escape');await page.setViewportSize({width:1440,height:900});
  const fixtures=await page.evaluate(()=>{
   const draw=(w,h,color,label,mime)=>{const canvas=document.createElement('canvas');canvas.width=w;canvas.height=h;const ctx=canvas.getContext('2d');ctx.fillStyle=color;ctx.fillRect(0,0,w,h);ctx.fillStyle='#ffffff';ctx.font='bold 36px sans-serif';ctx.fillText(label,24,64);ctx.fillRect(24,h-64,w-48,20);return canvas.toDataURL(mime).split(',')[1]};
   return {png:draw(480,240,'#2864e8','图片插入 PNG','image/png'),jpeg:draw(360,540,'#cb453c','替换 JPEG','image/jpeg')};
  });
  const png=path.join(out,'图片插入.png'),jpeg=path.join(out,'图片替换.jpg');
  await fs.writeFile(png,Buffer.from(fixtures.png,'base64'));await fs.writeFile(jpeg,Buffer.from(fixtures.jpeg,'base64'));
  await summary.click();await assertMenuReachable();await choose('add-image',png);await saved(deck.revision+2);
  deck=await rpc('Project.Snapshot',{projectId:project.id});
  const node=deck.slides[0].nodes.find(n=>n.type==='image');assert.ok(node);
  assert.equal(node.alt,'图片插入.png');assert.equal(deck.assets.find(a=>a.id===node.assetId).mime,'image/png');
  assert.deepEqual(await renderedImage(node.id),{width:480,height:240});
  assert.equal(await page.locator('#insert-image-menu').evaluate(el=>el.open),false);
  await page.screenshot({path:path.join(out,'inserted-png-1440x900-dpi2.png')});check('png-file-chooser-inserts-rendered-and-persisted-image');
  const pngAsset=node.assetId,originalBox=node.box;
  await page.locator('[data-action="undo"]').click();await saved(deck.revision+1);
  let snapshot=await rpc('Project.Snapshot',{projectId:project.id});assert.equal(snapshot.slides[0].nodes.some(n=>n.id===node.id),false);
  await page.locator('[data-action="redo"]').click();await saved(snapshot.revision+1);
  deck=await rpc('Project.Snapshot',{projectId:project.id});assert.deepEqual(await renderedImage(node.id),{width:480,height:240});check('inserted-picture-undo-and-redo');
  await summary.click();await choose('add-image',[]);
  assert.equal((await rpc('Project.Snapshot',{projectId:project.id})).revision,deck.revision);check('cancel-file-selection-does-not-change-scene');
  await summary.click();await choose('add-image',{name:'invalid.png',mimeType:'image/png',buffer:Buffer.from('invalid image data')});
  await page.waitForFunction(()=>document.querySelector('#notification')?.textContent.includes('仅接受有效 PNG/JPEG 图片'));
  assert.equal((await rpc('Project.Snapshot',{projectId:project.id})).revision,deck.revision);check('invalid-image-rejected-without-scene-change');
  await page.locator('[data-hit="'+node.id+'"]').click();
  await choose('replace-image',jpeg);await saved(deck.revision+2);
  deck=await rpc('Project.Snapshot',{projectId:project.id});const replaced=deck.slides[0].nodes.find(n=>n.id===node.id);
  assert.equal(deck.assets.find(a=>a.id===replaced.assetId).mime,'image/jpeg');assert.deepEqual(replaced.box,originalBox);
  assert.deepEqual(await renderedImage(node.id),{width:360,height:540});check('jpeg-replacement-preserves-picture-object-and-geometry');
  await page.locator('[data-action="undo"]').click();await saved(deck.revision+1);
  snapshot=await rpc('Project.Snapshot',{projectId:project.id});assert.equal(snapshot.slides[0].nodes.find(n=>n.id===node.id).assetId,pngAsset);
  await page.locator('[data-action="redo"]').click();await saved(snapshot.revision+1);
  deck=await rpc('Project.Snapshot',{projectId:project.id});assert.deepEqual(await renderedImage(node.id),{width:360,height:540});check('picture-replacement-undo-and-redo');
  await page.reload();await page.locator('[data-project="'+project.id+'"]').click();await page.locator('#stage').waitFor();
  const reopened=await rpc('Project.Snapshot',{projectId:project.id});assert.equal(reopened.revision,deck.revision);
  assert.deepEqual(await renderedImage(node.id),{width:360,height:540});check('reopened-project-keeps-inserted-picture-and-assets');
  await page.setViewportSize({width:1024,height:720});await page.screenshot({path:path.join(out,'reopened-jpeg-1024x720-dpi2.png')});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);check('small-window-has-no-page-horizontal-overflow');
  await summary.click();await assertMenuReachable();await page.locator('[data-action="asset-recovery"]').click();
  await page.locator('#recovery-source').waitFor();check('reference-crop-entry-opens-from-visible-menu');
  await page.getByRole('button',{name:'关闭',exact:true}).click();
  assert.deepEqual(errors,[]);check('no-uncaught-browser-errors');
 }catch(error){await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});checks.push({name:'execution',status:'failed',error:String(error)});process.exitCode=1}
 finally{await fs.writeFile(path.join(out,'report.json'),JSON.stringify({project,checks,errors,modelCalls:0,nativeDesktop:'unchecked',nativePPTXVisual:'unchecked',officeEditing:'unchecked'},null,2));await browser.close()}
 console.log(JSON.stringify({checks,errors}));
})().catch(error=>{console.error(error);process.exitCode=1});
