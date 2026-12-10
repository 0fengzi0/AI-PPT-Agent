// Real editor iframe and offline HTML; no provider or model requests.
const {chromium}=require('playwright');
const fs=require('node:fs/promises'),path=require('node:path'),assert=require('node:assert/strict');
const {pathToFileURL}=require('node:url');
const {portableHTML}=require('../.local/test-modules/render.cjs');

(async()=>{
 const out=path.resolve(process.argv[3]||'.local/acceptance/html-animation');await fs.mkdir(out,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REVIEW_BROWSER_PATH?{executablePath:process.env.REVIEW_BROWSER_PATH}:{})});
 const context=await browser.newContext({viewport:{width:1440,height:900},deviceScaleFactor:2,reducedMotion:'no-preference'});
 const page=await context.newPage(),checks=[],errors=[];page.on('pageerror',e=>errors.push(String(e)));
 const check=(name,details)=>checks.push({name,status:'passed',...(details?{details}:{})});
 const clipSides=clip=>{const v=clip.slice(6,-1).trim().split(/\s+/).map(parseFloat);return v.length===1?[v[0],v[0],v[0],v[0]]:v.length===2?[v[0],v[1],v[0],v[1]]:v.length===3?[v[0],v[1],v[2],v[1]]:v};
 const rpc=(method,params={})=>page.evaluate(async({method,params})=>{
  const r=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method,params})}).then(r=>r.json());
  if(r.error)throw Error(r.error.message);return r.result;
 },{method,params});
 const frame=()=>page.locator('#presentation iframe');
 const state=async value=>page.waitForFunction(value=>document.querySelector('#presentation iframe')?.contentDocument?.querySelector('.deck-slide')?.dataset.animationState===value,value);
 const sample=async time=>frame().evaluate(async(f,time)=>{
  const doc=f.contentDocument,animations=doc.getAnimations();animations.forEach(a=>{a.pause();a.currentTime=time});
  await new Promise(resolve=>f.contentWindow.requestAnimationFrame(resolve));
  return Object.fromEntries([...doc.querySelectorAll('[data-node]')].map(n=>{const s=f.contentWindow.getComputedStyle(n);return [n.dataset.node,{visibility:s.visibility,opacity:Number(s.opacity),clip:s.clipPath,transform:s.transform}]}));
 },time);
 const close=()=>page.locator('dialog.presentation-dialog').getByRole('button',{name:'关闭',exact:true}).click();
 const open=async(index=0,preview=true)=>{await page.locator('[data-page="'+index+'"]').click();if(preview&&!await page.locator('#inspector').isVisible())await page.locator('[data-action="inspector"]').click();await page.locator(preview?'[data-action="tab:animations"]':'[data-action="present"]').click();if(preview)await page.locator('[data-action="animation-preview"]').click();await frame().waitFor()};
 let project,deck;
 try{
  await page.goto(process.argv[2]||'http://127.0.0.1:18827/');
  project=await rpc('Project.Create',{title:'HTML动画中间帧 '+Date.now()});deck=await rpc('Project.Snapshot',{projectId:project.id});
  const shape=(id,x,y,fill)=>({id,type:'shape',role:'body',shape:'roundRect',box:{x,y,w:600,h:180},z:2,fill,strokeColor:fill,strokeWidthPt:0,cornerRadiusPx:24});
  const slide={id:deck.slides[0].id,revision:1,title:'按时间错峰播放',background:'#EDF3FF',nodes:[
   {id:'animated-title',type:'text',role:'title',box:{x:180,y:140,w:1500,h:180},z:3,text:'HTML PPT · 错峰动画',style:{fontFamily:'Microsoft YaHei',fontSizePt:48,color:'#172033',align:'left',verticalAlign:'top',paddingPx:[0,0,0,0],lineHeight:1.2}},
   shape('animated-card',180,400,'#19A7AE'),shape('animated-final',1000,700,'#FFBD59')
  ],animations:[
   {id:'enter-title',nodeId:'animated-title',effect:'fade-in',trigger:'on-click',durationMs:1000,delayMs:200},
   {id:'enter-card',nodeId:'animated-card',effect:'wipe-in',direction:'right',trigger:'with-previous',durationMs:1000,delayMs:400},
   {id:'spin-title',nodeId:'animated-title',effect:'spin',trigger:'after-previous',durationMs:1000,delayMs:200},
   {id:'exit-title',nodeId:'animated-title',effect:'fade-out',trigger:'after-previous',durationMs:1000,delayMs:100},
   {id:'enter-final',nodeId:'animated-final',effect:'fade-in',trigger:'on-click',durationMs:300,delayMs:100}
  ]};
  const transitionSlide=structuredClone(slide);transitionSlide.id='transition-slide';transitionSlide.title='先淡化，再自动入场';
  transitionSlide.nodes.forEach(n=>n.id='transition-'+n.id);transitionSlide.transition={effect:'fade',durationMs:3000};
  transitionSlide.animations=[{id:'auto-title',nodeId:'transition-animated-title',effect:'fade-in',trigger:'after-previous',durationMs:600,delayMs:200}];
  const wipeSlide=structuredClone(slide);wipeSlide.id='wipe-slide';wipeSlide.title='擦出方向';wipeSlide.nodes.forEach(n=>n.id='wipe-'+n.id);
  wipeSlide.animations=[{id:'exit-card',nodeId:'wipe-animated-card',effect:'wipe-out',direction:'right',trigger:'on-click',durationMs:1000,delayMs:0}];
  const emptySlide=structuredClone(slide);emptySlide.id='no-animation-slide';emptySlide.title='静态页';emptySlide.nodes.forEach(n=>n.id='static-'+n.id);delete emptySlide.animations;
  deck=await rpc('Scene.Apply',{projectId:project.id,baseRevision:deck.revision,commands:[{type:'ReplaceSlide',slideId:slide.id,slide},{type:'InsertSlide',slide:transitionSlide},{type:'InsertSlide',slide:wipeSlide},{type:'InsertSlide',slide:emptySlide}]});
  await page.reload();await page.locator('[data-project="'+project.id+'"]').click();await page.locator('#stage').waitFor();

  await open();await state('ready');assert.match(await page.locator('#counter').textContent(),/等待单击/);assert.match(await page.locator('#next').textContent(),/开始动画/);
  await page.locator('#next').click();await state('playing');
  let samples=await sample(0);assert.equal(samples['animated-title'].visibility,'hidden');assert.equal(samples['animated-card'].visibility,'hidden');
  samples=await sample(700);assert.equal(samples['animated-title'].visibility,'visible');assert.ok(Math.abs(samples['animated-title'].opacity-.5)<.02);assert.match(samples['animated-card'].clip,/90%/);assert.equal(samples['animated-final'].visibility,'hidden');
  await page.screenshot({path:path.join(out,'editor-stagger-1440.png')});check('editor-real-midframes-fade-and-delayed-wipe',samples);
  samples=await sample(2300);assert.equal(samples['animated-title'].visibility,'visible');assert.match(samples['animated-title'].transform,/matrix\(-1,/);check('editor-same-node-entrance-then-spin-is-visible');
  samples=await sample(3400);assert.ok(Math.abs(samples['animated-title'].opacity-.5)<.02);assert.equal(samples['animated-card'].visibility,'visible');
  await page.locator('#next').click();await state('ready');assert.equal(await frame().evaluate(f=>f.contentWindow.getComputedStyle(f.contentDocument.querySelector('[data-node="animated-title"]')).visibility),'hidden');
  await page.locator('#next').click();await state('complete');assert.match(await page.locator('#counter').textContent(),/^1 \/ 4/);check('manual-finish-applies-exit-and-waits-for-next-click-before-page-change');
  await page.locator('#replay').click();await state('ready');await page.locator('#play-all').click();await page.locator('#play-all').click();
  assert.equal(await page.locator('#play-all').getAttribute('aria-pressed'),'false');await page.locator('#next').click();await state('ready');
  await page.waitForTimeout(400);assert.match(await page.locator('#counter').textContent(),/动画 1 \/ 2/);check('stop-automatic-preview-cancels-next-step');
  await page.locator('#play-all').click();await state('complete');assert.match(await page.locator('#counter').textContent(),/^1 \/ 4/);check('automatic-preview-finishes-current-page-without-turning-it');await close();

  await open(1);await state('transitioning');let transition=await frame().evaluate(async f=>{const doc=f.contentDocument,a=doc.getAnimations();a.forEach(a=>{a.pause();a.currentTime=1500});await new Promise(resolve=>f.contentWindow.requestAnimationFrame(resolve));return {count:a.length,step:doc.querySelector('.deck-slide').dataset.animationStep,visibility:f.contentWindow.getComputedStyle(doc.querySelector('[data-node="transition-animated-title"]')).visibility}});
  assert.deepEqual(transition,{count:1,step:'0',visibility:'hidden'});check('page-transition-does-not-consume-automatic-entrance',transition);
  await page.locator('#next').click();await state('playing');samples=await sample(500);assert.ok(Math.abs(samples['transition-animated-title'].opacity-.5)<.02);check('automatic-entrance-starts-after-page-transition');
  await page.locator('#replay').click();await state('playing');await close();await page.waitForTimeout(350);check('replay-and-close-cancel-transition-callbacks');

  for(const [direction,expected] of [['right',[0,0,0,50]],['left',[0,50,0,0]],['down',[50,0,0,0]],['up',[0,0,50,0]]]){
   if(direction!=='right'){
    const current=await rpc('Project.Snapshot',{projectId:project.id});
    await rpc('Scene.Apply',{projectId:project.id,baseRevision:current.revision,commands:[{type:'SetSlideAnimations',slideId:'wipe-slide',animations:[{...wipeSlide.animations[0],direction}]}]});
    await page.reload();await page.locator('[data-project="'+project.id+'"]').click();
   }
   await open(2);await state('ready');await page.locator('#next').click();samples=await sample(500);assert.deepEqual(clipSides(samples['wipe-animated-card'].clip),expected);await close();
  }
  check('all-four-wipe-out-directions-follow-the-selected-direction');

  await page.emulateMedia({reducedMotion:'reduce'});await open();await state('ready');assert.equal(await page.locator('#motion-notice').isVisible(),true);
  await page.locator('#next').click();await state('ready');assert.equal(await frame().evaluate(f=>f.contentWindow.getComputedStyle(f.contentDocument.querySelector('[data-node="animated-title"]')).visibility),'hidden');
  await page.locator('#full-motion').click();await state('ready');assert.equal(await page.locator('#motion-notice').isVisible(),false);await page.locator('#next').click();samples=await sample(700);assert.ok(Math.abs(samples['animated-title'].opacity-.5)<.02);check('reduced-motion-is-explained-and-full-effects-can-be-previewed');await close();await page.emulateMedia({reducedMotion:'no-preference'});

  await open(3);await state('complete');assert.match(await page.locator('#counter').textContent(),/本页无对象动画/);assert.equal(await page.locator('#next').isDisabled(),true);assert.equal(await page.locator('#play-all').isDisabled(),true);await close();
  await open(3,false);await state('complete');assert.equal(await page.locator('#next').isDisabled(),false);await page.locator('#next').click();await state('ready');assert.match(await page.locator('#counter').textContent(),/^1 \/ 4/);check('static-page-status-and-normal-presentation-navigation');await close();

  await page.setViewportSize({width:1024,height:720});await open();await state('ready');await page.locator('#next').click();await sample(700);
  const fits=await page.evaluate(()=>{const d=document.querySelector('dialog.presentation-dialog'),r=d.getBoundingClientRect();return ['#presentation','#prev','#replay','#play-all','#next'].every(sel=>{const b=d.querySelector(sel).getBoundingClientRect();return b.left>=r.left&&b.right<=r.right&&b.top>=r.top&&b.bottom<=r.bottom})&&document.documentElement.scrollWidth<=innerWidth});
  assert.equal(fits,true);await page.screenshot({path:path.join(out,'editor-stagger-1024.png')});check('small-window-high-dpi-preview-controls-and-stage-fit');await close();

  const htmlPath=path.join(out,'offline-animation.html');await fs.writeFile(htmlPath,portableHTML({...deck,slides:[transitionSlide,wipeSlide]}));
  const offline=await context.newPage();offline.on('pageerror',e=>errors.push(String(e)));await offline.goto(pathToFileURL(htmlPath).href);
  await offline.waitForFunction(()=>document.querySelector('section:not([hidden])')?.dataset.animationState==='transitioning');
  assert.equal(await offline.locator('[data-node="transition-animated-title"]').evaluate(n=>getComputedStyle(n).visibility),'hidden');
  await offline.locator('#next').click();await offline.waitForFunction(()=>document.querySelector('section:not([hidden])')?.dataset.animationState==='playing');
  await offline.locator('#next').click();await offline.waitForFunction(()=>document.querySelector('section:not([hidden])')?.dataset.animationState==='complete');
  await offline.locator('#next').click();await offline.locator('#next').click();
  const clip=await offline.evaluate(async()=>{const a=document.getAnimations();a.forEach(a=>{a.pause();a.currentTime=500});await new Promise(requestAnimationFrame);return getComputedStyle(document.querySelector('[data-node="wipe-animated-card"]')).clipPath});
  assert.deepEqual(clipSides(clip),[0,0,0,50]);await offline.close();check('portable-html-uses-identical-transition-and-direction-fixes');
  assert.deepEqual(errors,[]);check('no-uncaught-browser-errors');
 }catch(e){checks.push({name:'execution',status:'failed',error:String(e),stack:e.stack});await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});process.exitCode=1}
 finally{await fs.writeFile(path.join(out,'browser-report.json'),JSON.stringify({project,checks,errors,fixture:'isolated real application, no model requests',browser:browser.version()},null,2));await browser.close()}
 console.log(JSON.stringify({checks,errors}));
})().catch(e=>{console.error(e);process.exitCode=1});
