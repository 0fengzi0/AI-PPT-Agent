import {Deck,Project,Slide} from '../scene/types';
import {invoke,bytesToBase64} from '../bridge/client';
import {dialog,e,field,notify,run} from '../ui';
import {AssetMap,slideDocument} from '../renderer/render';
import {fitPreview} from '../preview';
import {reconstructImage} from './asset-recovery';
import './reference-image.css';
import './reference-compare.css';
import './reference-workspace.css';

type ReferenceTab='make'|'compare';
interface ReferenceOptions {assets:AssetMap;initial?:'make'|'upload'}

export function referenceImage(projectId:string,initial:Deck,initialSlide:Slide,onChange:(deck:Deck)=>Promise<void>,onStarted:()=>void,options:ReferenceOptions){
 let deck=initial,slide=initialSlide,assets={...options.assets},busy=false;
 const index=deck.slides.findIndex(s=>s.id===slide.id);
 const d=dialog('参考图',`<div class="reference-workspace-subtitle"><span>第 ${index+1} 页</span><strong>${e(slide.title)}</strong><span>左侧准备参考图，右侧确认文案，生成可编辑页面。</span></div>
 <div class="reference-workspace-tabs" role="tablist" aria-label="参考图功能"><button type="button" id="reference-make-tab" role="tab" aria-controls="reference-make-panel"><span>制作本页</span><small>上传 / 生成参考图 · 确认文案</small></button><button type="button" id="reference-compare-tab" role="tab" aria-controls="reference-compare-panel"><span>页面对照</span><small>参考图与当前页面</small></button></div>
 <div class="reference-workspace-panels"><section id="reference-make-panel" role="tabpanel" aria-labelledby="reference-make-tab"></section><section id="reference-compare-panel" role="tabpanel" aria-labelledby="reference-compare-tab" hidden></section></div>`);
 d.classList.add('reference-workspace-dialog');
 const lockTabs=(value:boolean)=>{busy=value;d.querySelectorAll<HTMLButtonElement>('.reference-workspace-tabs button').forEach(button=>button.disabled=value)};
 let compareDispose:(()=>void)|undefined;
 const drawCompare=()=>{
  compareDispose?.();
  const panel=d.querySelector<HTMLElement>('#reference-compare-panel')!;
  if(!slide.referenceImageAssetId||!assets[slide.referenceImageAssetId]){
   panel.innerHTML='<div class="reference-workspace-empty"><span class="reference-empty-icon">▧</span><h3>先为这一页准备一张参考图</h3><p>在制作页上传或生成参考图，保存后即可与当前页面并排对照。</p><button type="button" data-reference-make class="primary">准备参考图并制作</button></div>';
  }else{
   panel.innerHTML=`<div class="reference-comparison-content"><div class="reference-compare-grid"><section class="reference-compare-card" aria-label="页面设计参考图"><h3>设计参考图</h3><div class="reference-compare-stage"><img data-reference-image src="${e(assets[slide.referenceImageAssetId])}" alt="第 ${index+1} 页设计参考图"></div></section><section class="reference-compare-card" aria-label="可编辑网页页面"><h3>当前页面 · 修订 ${deck.revision}</h3><div class="reference-compare-stage"><iframe title="当前可编辑 HTML 页面" sandbox=""></iframe></div></section></div><div class="reference-panel-footer"><p class="muted">显示已保存的参考图，仅供视觉核对，不会作为整页图片导出。</p><button type="button" data-reference-make class="primary">继续制作本页</button></div></div>`;
   const frame=panel.querySelector<HTMLIFrameElement>('iframe')!;
   frame.srcdoc=slideDocument(slide,deck,assets,index);compareDispose=fitPreview(frame,deck);
  }
  panel.querySelector<HTMLButtonElement>('[data-reference-make]')!.onclick=()=>selectTab('make',true);
 };
 const tabs=['make','compare'] as const;
 const selectTab=(tab:ReferenceTab,focus=false)=>{
  if(busy)return;
  for(const name of tabs){const active=name===tab,button=d.querySelector<HTMLButtonElement>(`#reference-${name}-tab`)!;button.setAttribute('aria-selected',String(active));button.tabIndex=active?0:-1;d.querySelector<HTMLElement>(`#reference-${name}-panel`)!.hidden=!active;if(active&&focus)button.focus()}
  if(tab==='compare')drawCompare();
 };
 for(const [index,name] of tabs.entries()){
  const button=d.querySelector<HTMLButtonElement>(`#reference-${name}-tab`)!;
  button.onclick=()=>selectTab(name);button.onkeydown=event=>{if(['ArrowLeft','ArrowRight','Home','End'].includes(event.key)){event.preventDefault();selectTab(tabs[event.key==='Home'?0:event.key==='End'?1:(index+1)%2],true)}};
 }
 let sourceControls:ReturnType<typeof referenceSourceForm>|undefined;
 const make=reconstructImage(projectId,deck,slide,onStarted,d.querySelector<HTMLElement>('#reference-make-panel')!,state=>{lockTabs(state);sourceControls?.setDisabled(state)});
 sourceControls=referenceSourceForm(projectId,deck,slide,async next=>{
  deck=next;slide=next.slides.find(s=>s.id===slide.id)!;
  const id=slide.referenceImageAssetId!;assets[id]=(await invoke<{dataURL:string}>('Asset.Read',{projectId,id})).dataURL;
  await onChange(next);
  if(d.isConnected){make.updateDeck(next);notify('参考图已保存，可直接生成右侧文案对应的本页候选')}
 },onStarted,d.querySelector<HTMLElement>('#reference-source-content')!,state=>{lockTabs(state.busy);make.setBlocked(state.busy||state.pending)},source=>make.showPreview(source));
 selectTab('make');
 if(options.initial==='upload')sourceControls.focusUpload();
 d.addEventListener('close',()=>compareDispose?.(),{once:true});
 return d;
}

function referenceSourceForm(projectId:string,initial:Deck,slide:Slide,onChange:(deck:Deck)=>Promise<void>,onStarted:()=>void,d:HTMLElement,onState:(state:{busy:boolean;pending:boolean})=>void,onPreview:(source?:string)=>void){
 let deck=initial;
 d.innerHTML=`<div class="reference-source-tabs" role="tablist" aria-label="参考图来源"><button id="reference-upload-tab" type="button" role="tab" aria-controls="reference-upload-panel">上传图片</button><button id="reference-generate-tab" type="button" role="tab" aria-controls="reference-generate-panel">提示词生成</button></div>
 <section id="reference-upload-panel" role="tabpanel" aria-labelledby="reference-upload-tab"><form id="reference-upload-form">
 ${field('选择 PNG / JPEG · 最多 32 MiB','<input id="reference-file" type="file" accept="image/png,image/jpeg" required>')}
 <p id="reference-file-status" role="status">图片在本机保存，保存后用于本页制作。</p>
 <div class="reference-source-actions"><button id="reference-upload-cancel" type="button" hidden>取消更换</button><button id="reference-upload-submit" disabled>保存参考图</button></div></form></section>
 <section id="reference-generate-panel" role="tabpanel" aria-labelledby="reference-generate-tab"><form id="reference-generate-form">
 ${field('描述参考图','<textarea id="reference-prompt" rows="3" maxlength="30000" required placeholder="描述主题、配色、构图和风格，例如：米白纸纹，右侧远山，左侧标题留白，16:9。"></textarea>')}
 <div id="reference-generation-disclosure" class="notice" role="status">正在读取生图连接…</div>
 <div class="reference-source-actions"><span class="muted">生成后在任务中预览，再选择使用。</span><button id="reference-generate-submit" disabled>生成参考图</button></div></form></section><p id="reference-operation-status" class="danger" role="alert"></p>`;
 let file:File|undefined,objectURL='',selection=0,busy=false,externalBusy=false,pending=false,canGenerate=false;
 const fileInput=d.querySelector<HTMLInputElement>('#reference-file')!,status=d.querySelector<HTMLElement>('#reference-file-status')!;
 const upload=d.querySelector<HTMLButtonElement>('#reference-upload-submit')!,generate=d.querySelector<HTMLButtonElement>('#reference-generate-submit')!,cancel=d.querySelector<HTMLButtonElement>('#reference-upload-cancel')!;
 const syncControls=()=>{
  const disabled=busy||externalBusy;
  fileInput.disabled=disabled;upload.disabled=disabled||!file;generate.disabled=disabled||!canGenerate;cancel.disabled=disabled;cancel.hidden=!pending;
  d.querySelectorAll<HTMLButtonElement>('.reference-source-tabs button').forEach(button=>button.disabled=disabled);
  d.querySelector<HTMLTextAreaElement>('#reference-prompt')!.disabled=disabled;onState({busy:disabled,pending});
 };
 const selectTab=(mode:'upload'|'generate',focus=false)=>{if(busy||externalBusy)return;for(const name of ['upload','generate'] as const){const active=name===mode,tab=d.querySelector<HTMLButtonElement>(`#reference-${name}-tab`)!;tab.setAttribute('aria-selected',String(active));tab.tabIndex=active?0:-1;d.querySelector<HTMLElement>(`#reference-${name}-panel`)!.hidden=!active;if(active&&focus)tab.focus()}};
 for(const mode of ['upload','generate'] as const){const tab=d.querySelector<HTMLButtonElement>(`#reference-${mode}-tab`)!;tab.onclick=()=>selectTab(mode);tab.onkeydown=event=>{if(['ArrowLeft','ArrowRight','Home','End'].includes(event.key)){event.preventDefault();selectTab(event.key==='Home'?'upload':event.key==='End'?'generate':mode==='upload'?'generate':'upload',true)}}}
 const clearSelection=()=>{selection++;file=undefined;pending=false;fileInput.value='';if(objectURL)URL.revokeObjectURL(objectURL);objectURL='';onPreview();syncControls()};
 cancel.onclick=()=>{clearSelection();status.textContent='已取消更换，继续使用已保存的图片。';d.querySelector('#reference-operation-status')!.textContent=''};
 selectTab('upload');syncControls();
 d.closest('dialog')!.addEventListener('close',()=>{selection++;if(objectURL)URL.revokeObjectURL(objectURL)},{once:true});
 fileInput.onchange=()=>{
  const token=++selection,picked=fileInput.files?.[0];file=undefined;pending=!!picked;
  if(objectURL)URL.revokeObjectURL(objectURL);objectURL='';onPreview();d.querySelector('#reference-operation-status')!.textContent='';status.textContent=picked?'正在读取图片…':'图片在本机保存，保存后用于本页制作。';syncControls();
  if(!picked)return;
  run(async()=>{try{
   if(picked.size>32*1024*1024)throw Error('参考图不能超过32MiB');
   if(!['image/png','image/jpeg'].includes(picked.type))throw Error('请选择 PNG 或 JPEG 图片');
   const source=URL.createObjectURL(picked);objectURL=source;const probe=new Image();probe.src=source;
   await probe.decode().catch(()=>{throw Error('无法读取图片，请选择有效的 PNG/JPEG 文件')});
   if(token!==selection||!d.isConnected)return;
   if(probe.naturalWidth>16384||probe.naturalHeight>16384||probe.naturalWidth*probe.naturalHeight>32_000_000)throw Error('参考图最多3200万像素，每边不超过16384像素');
   file=picked;onPreview(source);status.textContent=`待保存：${picked.name} · ${probe.naturalWidth} × ${probe.naturalHeight}`;syncControls();
  }catch(err){if(token!==selection||!d.isConnected)return;clearSelection();status.textContent=String((err as Error).message??err);throw err}});
 };
 const guarded=(work:()=>Promise<void>)=>run(async()=>{
  if(busy||externalBusy)return;busy=true;syncControls();d.querySelector('#reference-operation-status')!.textContent='';
  try{await work()}catch(err){if(d.isConnected)d.querySelector('#reference-operation-status')!.textContent=String((err as Error).message??err);throw err}
  finally{busy=false;syncControls()}
 });
 d.querySelector<HTMLFormElement>('#reference-upload-form')!.onsubmit=event=>{event.preventDefault();guarded(async()=>{
  if(!file)throw Error('请先选择参考图片');
  deck=await invoke<Deck>('Reference.Import',{projectId,baseRevision:deck.revision,slideId:slide.id,filename:file.name,data:bytesToBase64(new Uint8Array(await file.arrayBuffer()))});
  await onChange(deck);clearSelection();if(d.isConnected)status.textContent='参考图已保存，可直接生成本页候选。';
 })};
 d.querySelector<HTMLFormElement>('#reference-generate-form')!.onsubmit=event=>{event.preventDefault();guarded(async()=>{
  if(!canGenerate)throw Error('请先在设置中保存生图连接，并通过生图能力测试');
  const prompt=d.querySelector<HTMLTextAreaElement>('#reference-prompt')!.value.trim();if(!prompt)throw Error('请填写生图提示词');
  await invoke('Run.Start',{projectId,kind:'reference',input:{baseRevision:deck.revision,slideId:slide.id,prompt},limits:{maxRequests:1,maxImages:1}});
  d.closest<HTMLDialogElement>('dialog')?.close();notify('参考图生成已启动，可在任务中查看和取消');onStarted();
 })};
 d.querySelector<HTMLTextAreaElement>('#reference-prompt')!.oninput=()=>{d.querySelector('#reference-operation-status')!.textContent=''};
 run(async()=>{try{
  const configs=await invoke<any[]>('Provider.List');if(!d.isConnected)return;const provider=configs.find(c=>c.id==='image');
  canGenerate=!!provider?.baseURL&&provider.tests?.image?.status==='passed';
  d.querySelector('#reference-generation-disclosure')!.textContent=provider?.baseURL?`提示词发送至 ${provider.name} · ${provider.baseURL} · ${provider.model}。完成后会通知，失败可在任务页重试。${canGenerate?'':'请先通过生图能力测试。'}`:'请在设置中保存生图连接，并通过生图能力测试。';syncControls();
 }catch(err){if(d.isConnected)d.querySelector('#reference-generation-disclosure')!.textContent='生图连接读取失败，重新打开后可重试。';throw err}});
 return {setDisabled(value:boolean){externalBusy=value;syncControls()},focusUpload(){selectTab('upload',true);fileInput.focus()}};
}

export async function referenceCandidateDialog(task:any,openProject:(p:Project,slideId?:string)=>Promise<void>){
 const preview=await invoke<{deck:Deck;currentRevision:number;conflict:boolean}>('Run.Preview',{id:task.id});
 const slide=preview.deck.slides.find(s=>s.id===task.input.slideId),assetId=slide?.referenceImageAssetId;
 if(!slide||!assetId)throw Error('参考图候选缺少目标页面或图片');
 const source=await invoke<{dataURL:string}>('Asset.Read',{projectId:task.projectId,id:assetId});
 const d=dialog('参考图生成结果',`<p>${e(slide.title)}</p><div id="reference-candidate-summary" class="notice">基础修订 ${task.output.baseRevision} · 当前修订 ${preview.currentRevision} · ${preview.conflict?'页面已变化，无法直接使用此候选':'可使用此参考图'}。保存后打开“参考图”，可在“按图制作”生成可编辑 PPT，或切换“页面对照”核对画面。</div><div class="reference-candidate-image"><img data-reference-candidate src="${e(source.dataURL)}" alt="生成的当前页参考图"></div><p id="reference-candidate-status" class="danger" role="alert"></p><div class="dialog-footer"><button id="apply-reference-candidate" class="primary" ${preview.conflict?'disabled':''}>使用此参考图</button></div>`);
 d.classList.add('reference-source-dialog');
 const apply=d.querySelector<HTMLButtonElement>('#apply-reference-candidate')!;
 apply.onclick=()=>run(async()=>{apply.disabled=true;try{await invoke('Run.Apply',{id:task.id});d.close();const projects=await invoke<Project[]>('Project.List');const project=projects.find(p=>p.id===task.projectId);if(!project)throw Error('项目已不可用');await openProject(project,slide.id);notify('当前页参考图已保存，打开“参考图”即可继续按图制作')}catch(err){const message=String((err as Error).message??err);if(message.includes('REVISION_CONFLICT')){preview.conflict=true;if(d.isConnected)d.querySelector('#reference-candidate-summary')!.textContent='页面已变化，无法直接使用此候选。请关闭预览，基于最新页面重新生成参考图。'}if(d.isConnected)d.querySelector('#reference-candidate-status')!.textContent=message;throw err}finally{if(d.isConnected)apply.disabled=preview.conflict}});
}
