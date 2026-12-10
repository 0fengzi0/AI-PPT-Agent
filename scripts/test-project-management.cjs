// Verify project-scoped task navigation and both project-removal choices.
const {chromium}=require('playwright');
const fs=require('node:fs/promises');
const path=require('node:path');
const assert=require('node:assert/strict');

(async()=>{
 const out=path.resolve(process.argv[3]||'.local/acceptance/project-management');
 await fs.mkdir(out,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REVIEW_BROWSER_PATH?{executablePath:process.env.REVIEW_BROWSER_PATH}:{})});
 const context=await browser.newContext({viewport:{width:1440,height:900},deviceScaleFactor:2});
 const page=await context.newPage(),checks=[],errors=[],queries=[];
 page.on('pageerror',error=>errors.push(String(error)));
 const rpc=(method,params={})=>page.evaluate(async({method,params})=>{const r=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-App-Request':'1'},body:JSON.stringify({method,params})}).then(r=>r.json());if(r.error)throw Error(r.error.message);return r.result},{method,params});
 const check=name=>checks.push({name,status:'passed'});
 const sampleTask=id=>({id,kind:'outline',status:'failed',input:{},steps:[],limits:{maxRequests:3,maxImages:0},requests:1,images:0,estimatedUSD:0,costBasis:'unknown',error:'仅为 UI 范围检查的模拟任务',createdAt:'2026-12-09T00:00:00Z',updatedAt:'2026-12-09T00:00:00Z'});
 let first,second;
 try{
  await page.route('**/rpc',async route=>{
   const body=route.request().postDataJSON();
   if(body.method==='Run.List'){
    queries.push(body.params.projectId);
    const task=body.params.projectId===first?.id?{...sampleTask('task-project-one'),projectId:first.id}:body.params.projectId===second?.id?{...sampleTask('task-project-two'),id:'task-project-two',projectId:second.id}:null;
    await route.fulfill({json:{result:task?[task]:[]}});return;
   }
   await route.continue();
  });
  await page.goto(process.argv[2]||'http://127.0.0.1:18861/');
  first=await rpc('Project.Create',{title:'项目任务验收 · A '+Date.now()});
  second=await rpc('Project.Create',{title:'项目任务验收 · B '+Date.now()});
  await page.reload();
  assert.equal(await page.locator('[data-action^="nav:"]').count(),4,'there should be no application-wide task navigation');
  await page.locator(`[data-project="${first.id}"]`).click();
  await page.locator('#stage').waitFor();
  await page.screenshot({path:path.join(out,'editor-1440x900.png')});
  await page.locator('[data-action="runs"]').click();
  await page.getByRole('heading',{name:'任务与运行',exact:true}).waitFor();
  await page.getByText('仅显示当前 PPT 项目的任务记录。').waitFor();
  assert.equal(await page.locator('[data-task="task-project-one"]').count(),1);
  assert.equal(await page.locator('[data-task="task-project-two"]').count(),0);
  assert.deepEqual([...new Set(queries)],[first.id]);
  check('editor-opens-only-the-current-project-task-list');
  await page.screenshot({path:path.join(out,'project-tasks-1440x900.png')});
  await page.locator('[data-action="back-editor"]').click();
  await page.locator('#stage').waitFor();
  check('task-page-returns-to-project-editor');
  await page.setViewportSize({width:1024,height:720});
  await page.screenshot({path:path.join(out,'editor-1024x720.png')});
  await page.locator('[data-action="runs"]').click();
  await page.locator('[data-action="back-editor"]').waitFor();
  await page.screenshot({path:path.join(out,'project-tasks-1024x720.png')});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
  check('project-task-actions-fit-1024x720');
  await page.locator('[data-action="back-projects"]').click();
  await page.locator(`[data-project="${second.id}"]`).click();
  await page.locator('#stage').waitFor();
  await page.locator('[data-action="runs"]').click();
  await page.locator('[data-task="task-project-two"]').waitFor();
  assert.equal(await page.locator('[data-task="task-project-one"]').count(),0);
  assert.deepEqual([...new Set(queries)],[first.id,second.id]);
  check('a-second-project-shows-only-its-own-task-records');
  await page.locator('[data-action="back-projects"]').click();
  await page.locator(`[data-action="delete:${first.id}"]`).click();
  const dialog=page.locator('dialog[open]');
  await dialog.waitFor();
  const checkbox=dialog.locator('input[name="deleteFiles"]');
  assert.equal(await checkbox.isChecked(),true);
  assert.match(await dialog.locator('#delete-impact').textContent(),/已导出的 PPTX\/HTML/);
  check('delete-dialog-explains-source-and-export-file-impact');
  await checkbox.uncheck();
  await dialog.locator('#confirm-delete-project').click();
  await page.getByText('项目已从列表移除',{exact:true}).waitFor();
  assert.equal((await rpc('Project.List')).some(p=>p.id===first.id),false);
  assert.equal(await fs.stat(path.join(first.directory,'project.db')).then(()=>true,()=>false),true);
  check('remove-from-list-keeps-project-files');
  await rpc('Project.Open',{directory:first.directory});
  assert.equal((await rpc('Project.List')).some(p=>p.id===first.id),true);
  check('removed-project-can-be-reopened-from-directory');
  await page.reload();
  await page.locator(`[data-action="delete:${second.id}"]`).click();
  const permanent=page.locator('dialog[open]');await permanent.waitFor();
  const output=path.join(second.directory,'exports','保留的导出.pptx');
  const unrelated=path.join(second.directory,'用户文件.txt');
  await fs.mkdir(path.dirname(output),{recursive:true});
  await fs.writeFile(output,'PPTX test data');await fs.writeFile(unrelated,'keep');
  await permanent.locator('#confirm-delete-project').click();
  await page.getByText('项目已删除',{exact:true}).waitFor();
  assert.equal((await rpc('Project.List')).some(p=>p.id===second.id),false);
  assert.equal(await fs.stat(path.join(second.directory,'project.db')).then(()=>true,()=>false),false);
  assert.equal(await fs.readFile(output,'utf8'),'PPTX test data');
  assert.equal(await fs.readFile(unrelated,'utf8'),'keep');
  assert.equal((await rpc('Project.List')).some(p=>p.id===first.id),true);
  check('delete-source-keeps-exports-and-unrelated-files');
  assert.deepEqual(errors,[]);
 }catch(error){
  await page.screenshot({path:path.join(out,'failure.png')}).catch(()=>{});
  checks.push({name:'execution',status:'failed',error:String(error)});process.exitCode=1;
 }finally{
  await fs.writeFile(path.join(out,'project-management-report.json'),JSON.stringify({projects:{first,second},checks,errors,taskQueries:queries},null,2));
  await browser.close();
 }
 console.log(JSON.stringify({checks,errors,taskQueries:queries}));
})().catch(error=>{console.error(error);process.exitCode=1});
