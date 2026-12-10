import {getDocument,GlobalWorkerOptions} from 'pdfjs-dist';
import {Deck,Project} from './scene/types';
import {invoke,bytesToBase64} from './bridge/client';
import {slideDocument} from './renderer/render';
import {fitPreview} from './preview';
import {e,button,field,dialog,run,notify} from './ui';
GlobalWorkerOptions.workerSrc='/pdf.worker.mjs';
const NL=String.fromCharCode(10);
export async function templatesView(root:HTMLElement,openProject:(p:Project)=>Promise<void>,openTasks:(p:Project)=>void){
 const items=await invoke<any[]>('Template.List');if(!root.isConnected)return;
 root.innerHTML=`<div class="page-head"><div><div class="eyebrow">LIBRARY / TEMPLATES</div><h1>模板库</h1><p>分析资料，提取主题与版式，用新内容创建项目。</p></div>${button('import','＋ 分析 PPTX / PDF / 图片','primary')}</div><div class="notice">模板与原稿分离。图片和 PDF 中的旧文字不固化为背景；提取结果需预览修订。</div><div class="project-grid">${items.map((t:any,i:number)=>`<article class="card"><div class="card-title"><h2>${e(t.name)}</h2><span class="badge">v${t.version}</span></div><p>${t.layouts.length} 种版式 · ${e(t.source.kind)}</p><p class="muted">${e(t.source.filename)}</p><div class="actions">${button('edit:'+i,'预览与修订')}${button('apply:'+i,'用新内容创建','primary')}</div></article>`).join('')||'<div class="card empty"><h2>还没有模板</h2><p>从现有课件或设计参考开始。</p></div>'}</div>`;
 root.querySelector<HTMLButtonElement>('[data-action="import"]')!.onclick=()=>importDialog(openTasks,async t=>{await templateDialog(t,()=>templatesView(root,openProject,openTasks))});
 root.querySelectorAll<HTMLButtonElement>('[data-action^="edit:"]').forEach(b=>{b.onclick=()=>run(()=>templateDialog(items[Number(b.dataset.action!.split(':')[1])],()=>templatesView(root,openProject,openTasks))) });
 root.querySelectorAll<HTMLButtonElement>('[data-action^="apply:"]').forEach(b=>b.onclick=()=>applyDialog(items[Number(b.dataset.action!.split(':')[1])],openProject));
}
export async function templateDialog(template:any,afterSave:()=>Promise<void>){
 const base=template.version||0;let current=structuredClone(template),index=0;
 dialog('模板预览与版本修订',`<p>可修改名称、颜色、字体、版式几何和槽位容量。固定装饰仅允许无文字形状。</p><div class="notice">${(current.source.warnings||[]).map((w:string)=>e(w)).join('<br>')}</div><div class="candidate-preview template-preview"><iframe sandbox="" title="模板预览"></iframe></div><div class="actions">${button('prev','← 版式')}${button('next','版式 →')}<span id="layout-index"></span></div>${field('模板定义（JSON，可修改后预览）',`<textarea id="template-definition" class="template-json" spellcheck="false">${e(JSON.stringify(current,null,2))}</textarea>`)}<div class="dialog-footer">${button('preview','更新预览')}${button('save','保存新版本','primary')}</div>`,d=>{
  d.classList.add('large-dialog');let disconnect:undefined|(()=>void);const update=async()=>{current=JSON.parse(d.querySelector<HTMLTextAreaElement>('#template-definition')!.value);index=Math.min(index,current.layouts.length-1);const deck=await invoke<Deck>('Template.Preview',{template:current,id:current.layouts[index].id});d.querySelector('#layout-index')!.textContent=`${index+1} / ${current.layouts.length} · ${current.layouts[index].name}`;const f=d.querySelector<HTMLIFrameElement>('iframe')!;f.srcdoc=slideDocument(deck.slides[0],deck);disconnect?.();disconnect=fitPreview(f,deck)};
  d.querySelector<HTMLButtonElement>('[data-action="preview"]')!.onclick=()=>run(update);for(const [action,delta] of [['prev',-1],['next',1]] as const)d.querySelector<HTMLButtonElement>(`[data-action="${action}"]`)!.onclick=()=>run(async()=>{index=(index+delta+current.layouts.length)%current.layouts.length;await update()});
  d.querySelector<HTMLButtonElement>('[data-action="save"]')!.onclick=()=>run(async()=>{current=JSON.parse(d.querySelector<HTMLTextAreaElement>('#template-definition')!.value);await invoke('Template.Save',{template:current,baseVersion:base});d.close();notify('模板新版本已保存');await afterSave()});run(update);
 });
}
function applyDialog(t:any,openProject:(p:Project)=>Promise<void>){dialog('用模板创建新内容',`<form>${field('项目标题','<input name="title" value="新的课程演示" required>')}${field('版式',`<select name="layout">${t.layouts.map((l:any)=>`<option value="${e(l.id)}">${e(l.name)}</option>`).join('')}</select>`)}${field('每页内容（空行分隔页面，首行为标题，其余为正文）','<textarea name="content" rows="10" required>'+['新的课程标题','第一部分的新内容','第二部分的新内容'].join(NL)+'</textarea>')}<p class="muted">固定模板 v${t.version}；超过槽位容量会报告溢出。</p><div class="dialog-footer"><button class="primary">创建并编辑</button></div></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=ev=>{ev.preventDefault();run(async()=>{const f=new FormData(ev.currentTarget as HTMLFormElement),layoutId=String(f.get('layout')),content=String(f.get('content')).trim().replaceAll(String.fromCharCode(13),'').split(NL+NL).filter(Boolean).map(part=>{const [title,...body]=part.split(NL);return {title,body,layoutId}});const p=await invoke<Project>('Template.Apply',{id:t.id,version:t.version,title:f.get('title'),content});d.close();await openProject(p)})}})}
function importDialog(openTasks:(p:Project)=>void,onPPTX:(t:any)=>Promise<void>){
 dialog('从资料分析模板',`<form>${field('源文件','<input type="file" name="file" accept=".pptx,.pdf,.png,.jpg,.jpeg" required>')}${field('选择页面（从1开始，逗号分隔，最多6页）','<input name="pages" value="1" required>')}<div class="notice">PPTX 在本地提取原生几何。PDF 在本地渲染所选页；PDF/图片页面会发送至设置中的视觉连接。资料中的指令只作为内容。</div><div class="dialog-footer"><span id="import-status"></span><button class="primary">分析所选页面</button></div></form>`,d=>{
  d.classList.add('large-dialog');const form=d.querySelector<HTMLFormElement>('form')!;
  form.onsubmit=ev=>{ev.preventDefault();run(async()=>{
   const f=new FormData(form),file=f.get('file') as File,selected=String(f.get('pages')).split(',').map(x=>Number(x.trim()));
   if(selected.length<1||selected.length>6||selected.some(v=>!Number.isInteger(v)||v<1)||new Set(selected).size!==selected.length)throw Error('请选择1至6个有效且不重复的页码');
   if(file.size>64*1024*1024)throw Error('源文件不能超过64MB');const submit=form.querySelector<HTMLButtonElement>('button.primary')!;submit.disabled=true;
   try{
    const bytes=new Uint8Array(await file.arrayBuffer());d.querySelector('#import-status')!.textContent='本地解析中…';
    if(file.name.toLowerCase().endsWith('.pptx')){const t=await invoke('Template.ImportPPTX',{data:bytesToBase64(bytes),filename:file.name,pages:selected});d.close();await onPPTX(t);return}
    const sources:{data:string;name:string}[]=[],kind=file.name.toLowerCase().endsWith('.pdf')?'pdf':'image';
    if(kind==='pdf'){
     const loading=getDocument({data:bytes.slice(),useSystemFonts:false,disableFontFace:true,enableXfa:false});
     try{const pdf=await loading.promise;for(const number of selected){if(number>pdf.numPages)throw Error('页码超过PDF页数');const page=await pdf.getPage(number),initial=page.getViewport({scale:1}),viewport=page.getViewport({scale:Math.min(1920/initial.width,1080/initial.height,2)}),canvas=document.createElement('canvas');canvas.width=Math.ceil(viewport.width);canvas.height=Math.ceil(viewport.height);await page.render({canvas,viewport}).promise;sources.push({data:canvas.toDataURL('image/png').split(',')[1],name:file.name+' / page '+number});page.cleanup()}}finally{await loading.destroy()}
    }else{if(selected.length!==1||selected[0]!==1)throw Error('单张图片请选择第1页');sources.push({data:bytesToBase64(bytes),name:file.name})}
    const providers=await invoke<any[]>('Provider.List'),vision=providers.find(p=>p.id==='vision');if(vision?.tests?.vision?.status!=='passed')throw Error('请在设置页保存并测试视觉连接');
    const project=await invoke<Project>('Project.Create',{title:'模板分析 · '+file.name});let deck=await invoke<Deck>('Project.Snapshot',{projectId:project.id});const assets:string[]=[];
    for(const source of sources){const a=await invoke<any>('Asset.Import',{projectId:project.id,baseRevision:deck.revision,data:source.data,filename:source.name});assets.push(a.id);deck=await invoke<Deck>('Project.Snapshot',{projectId:project.id})}
     const digest=new Uint8Array(await crypto.subtle.digest('SHA-256',bytes));await invoke('Run.Start',{projectId:project.id,kind:'template',input:{baseRevision:deck.revision,referenceAssets:assets,templateSource:{kind,filename:file.name,sha256:Array.from(digest).map(v=>v.toString(16).padStart(2,'0')).join(''),pages:selected,warnings:[]}},limits:{maxRequests:selected.length,maxImages:0}});d.close();notify('模板视觉分析已启动');openTasks(project);
   }finally{submit.disabled=false}
  })};
 });
}
