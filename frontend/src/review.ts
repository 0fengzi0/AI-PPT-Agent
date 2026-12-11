import type {Deck} from './scene/types';
import type {AssetMap} from './renderer/render';
import {slideScreenshot,SlideScreenshot} from './renderer/screenshot';
import {invoke} from './bridge/client';
import {dialog,e,field,notify,run} from './ui';
import {newTaskLimits} from './task-retry';

export interface ReviewScreenshot {slideId:string;assetId:string;screenshotSHA256:string;sceneDigest:string}
export interface ReviewIssue {severity:'error'|'warning'|'info';code:string;message:string;nodeIds:string[];suggestion:string}
export interface ReviewSlide extends ReviewScreenshot {summary:string;issues:ReviewIssue[]}
export interface ReviewReport {baseRevision:number;slides:ReviewSlide[];htmlVisual:'ai-reviewed';nativeVisual:'unchecked';officeEditing:'unchecked'}
export interface ReviewPreview {report:ReviewReport;currentRevision:number;stale:boolean}
interface ReviewProvider {id:string;revision:number;name:string;baseURL:string;model:string;apiMode?:string;[key:string]:unknown}
export interface ReviewSnapshot {projectId:string;deck:Deck;slideId:string;index:number;assets:AssetMap}
interface ReviewDependencies {invoke:typeof invoke;screenshot:typeof slideScreenshot}
const defaults:ReviewDependencies={invoke,screenshot:slideScreenshot};
const defaultRequirements='检查文字准确性与可读性、越界或裁切、遮挡和拥挤、视觉层级、布局与页内一致性；给出具体问题、涉及的对象和修改建议。';
const maxPromptLength=30000;

export function freezeReview(projectId:string,deck:Deck,slideId:string,assets:AssetMap):ReviewSnapshot{
 const frozen=structuredClone(deck),index=frozen.slides.findIndex(s=>s.id===slideId);
 if(index<0)throw Error('当前页已不可用，请重新打开页面');
 return {projectId,deck:frozen,slideId,index,assets:{...assets}};
}

function canonical(value:unknown):unknown{
 if(Array.isArray(value))return value.map(canonical);
 if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).sort(([a],[b])=>a<b?-1:a>b?1:0).map(([key,v])=>[key,canonical(v)]));
 return value;
}

function providerIdentity(p:ReviewProvider){const {tests,hasKey,...configuration}=p;return JSON.stringify(canonical(configuration))}
function assertSnapshot(snapshot:ReviewSnapshot,current:Deck){
 if(current.revision!==snapshot.deck.revision||!current.slides.some(s=>s.id===snapshot.slideId))throw Error('页面已变化，请重新打开当前页 AI 质检');
}
function assertStaged(stage:ReviewScreenshot,snapshot:ReviewSnapshot,image:SlideScreenshot){
 if(!stage||stage.slideId!==snapshot.slideId||stage.screenshotSHA256!==image.sha256||!stage.assetId||!stage.sceneDigest)throw Error('截图暂存结果与冻结页面不一致，未启动质检');
}

// Only explicit submission calls this. Local staging carries the frozen
// revision; a later edit must never silently retarget this screenshot.
export async function submitReview(snapshot:ReviewSnapshot,requirements:string,provider:ReviewProvider,isCurrent:()=>boolean,deps:ReviewDependencies=defaults){
 const active=()=>{if(!isCurrent())throw Error('页面已变化或质检窗口已关闭，请重新打开当前页 AI 质检')};
 const prompt=requirements.trim();if(!prompt)throw Error('请填写检查要求');
 if(prompt.length>maxPromptLength)throw Error('检查要求不能超过 30000 个字符，请缩短后重试');
 active();assertSnapshot(snapshot,await deps.invoke<Deck>('Project.Snapshot',{projectId:snapshot.projectId}));active();
 const image=await deps.screenshot(snapshot.deck.slides[snapshot.index],snapshot.deck,snapshot.assets,snapshot.index);active();
 const stage=await deps.invoke<ReviewScreenshot>('Review.Stage',{projectId:snapshot.projectId,baseRevision:snapshot.deck.revision,slideId:snapshot.slideId,data:image.data,sha256:image.sha256});
 active();assertStaged(stage,snapshot,image);
 const [current,providers]=await Promise.all([deps.invoke<Deck>('Project.Snapshot',{projectId:snapshot.projectId}),deps.invoke<ReviewProvider[]>('Provider.List')]);
 active();assertSnapshot(snapshot,current);
 const actual=providers.find(p=>p.id==='vision');
 if(!actual||providerIdentity(actual)!==providerIdentity(provider))throw Error('视觉服务配置已变化，请重新打开质检并确认发送目的地');
 return deps.invoke('Run.Start',{projectId:snapshot.projectId,kind:'review',input:{baseRevision:snapshot.deck.revision,prompt,review:{screenshots:[stage],providerRevision:provider.revision}},limits:newTaskLimits(1,0)});
}

export async function startSlideReview(projectId:string,deck:Deck,slideId:string,assets:AssetMap,onStarted:()=>void,isCurrent:()=>boolean=()=>true){
 const snapshot=freezeReview(projectId,deck,slideId,assets),providers=await invoke<ReviewProvider[]>('Provider.List');
 if(!isCurrent())throw Error('页面已变化，请重新打开当前页 AI 质检');
 const provider=providers.find(p=>p.id==='vision'),ready=!!provider?.baseURL&&!!provider?.model;
 const d=dialog('AI 当前页质检',
  '<form><p>第 '+(snapshot.index+1)+' 页「'+e(snapshot.deck.slides[snapshot.index].title)+'」 · 固定修订 '+snapshot.deck.revision+'</p>'+
  field('检查要求（最多 30000 字符）','<textarea name="prompt" rows="4" maxlength="30000" required autofocus>'+e(defaultRequirements)+'</textarea>')+
  '<div class="notice">点击“开始质检”后，当前页截图、文字和检查要求将发送给以下视觉服务：<br><strong>'+e(provider?.name??'未配置')+'</strong><br>服务地址：'+e(provider?.baseURL??'未配置')+'<br>模型：'+e(provider?.model??'未配置')+'</div>'+
  '<p class="muted">AI 仅检查 HTML 页面截图；原生 PPTX 与 Office 编辑未检查。质检只生成报告，不自动修改页面。本轮最多请求 1 次，不调用生图；失败可在任务页手动重试。</p>'+
  (!ready?'<p class="danger">请先在设置中配置视觉服务地址和模型。</p>':'')+
  '<p data-review-status class="danger" role="alert"></p><div class="dialog-footer"><button data-review-start type="submit" class="primary" '+(!ready?'disabled':'')+'>开始质检</button></div></form>');
 d.dataset.reviewDialog='start';
 const form=d.querySelector<HTMLFormElement>('form')!,submit=form.querySelector<HTMLButtonElement>('[type=submit]')!,status=d.querySelector<HTMLElement>('[data-review-status]')!;let pending=false;
 form.onsubmit=event=>{event.preventDefault();if(pending||!ready||!provider||!form.reportValidity())return;
  const requirements=String(new FormData(form).get('prompt')??'').trim();if(!requirements){status.textContent='请填写检查要求';return}
  pending=true;submit.disabled=true;status.textContent='正在截取并暂存冻结页面…';
  run(async()=>{try{await submitReview(snapshot,requirements,provider,()=>d.open&&d.isConnected&&isCurrent());d.close();notify('AI 质检任务已启动');onStarted()}
   catch(error){if(d.isConnected)status.textContent=String((error as Error).message??error);throw error}
   finally{pending=false;if(d.isConnected)submit.disabled=false}});
 };
 return d;
}

const severityNames:Record<string,string>={error:'错误',warning:'警告',info:'提示'};
export function reviewReportHTML(preview:ReviewPreview,screenshots:Record<string,string>){
 const {report,currentRevision}=preview,stale=preview.stale||currentRevision!==report.baseRevision;
 const pages=report.slides.map((slide,index)=>{
  const source=screenshots[slide.assetId],safeImage=source&&/^data:image\/png;base64,[A-Za-z0-9+/]+={0,2}$/.test(source);
  const issues=slide.issues.map(issue=>'<article data-review-issue data-severity="'+e(issue.severity)+'"><h4>'+e(severityNames[issue.severity]??'提示')+' · '+e(issue.code)+'</h4><p style="white-space:pre-wrap">'+e(issue.message)+'</p>'+(issue.nodeIds.length?'<p class="muted">涉及对象：'+issue.nodeIds.map(e).join('、')+'</p>':'')+(issue.suggestion?'<p style="white-space:pre-wrap">建议：'+e(issue.suggestion)+'</p>':'')+'</article>').join('');
  return '<section data-review-slide="'+e(slide.slideId)+'"><h3>检查页面 '+(index+1)+' · '+e(slide.slideId)+'</h3>'+(safeImage?'<figure><img data-review-screenshot alt="AI 质检使用的 HTML 页面截图" src="'+e(source)+'" style="display:block;max-width:100%;max-height:440px;object-fit:contain"></figure>':'<p data-review-screenshot-error class="notice danger">截图读取失败，无法显示本次质检使用的页面图。</p>')+'<p data-review-summary style="white-space:pre-wrap">'+e(slide.summary)+'</p><h4>检查问题（'+slide.issues.length+'）</h4>'+(issues||'<p class="muted">AI 未报告具体问题；仍需人工检查。</p>')+'</section>';
 }).join('');
 return '<div data-review-stale="'+stale+'" class="notice '+(stale?'danger':'')+'">基础修订 '+e(report.baseRevision)+' · 当前修订 '+e(currentRevision)+'。'+(stale?'页面已变化，此报告对应旧修订，请基于最新页面重新质检。':'报告对应当前修订。')+'</div><div data-review-evidence class="evidence"><div>HTML 截图 <strong>AI 已检查</strong></div><div>原生 PPTX 实图 <span>未检查</span></div><div>Office 编辑 <span>未检查</span></div></div><p class="muted">AI 仅检查已提交的 HTML 页面截图。原生 PPTX 与 Office 未检查；此报告不会自动修改页面。</p>'+pages;
}

export async function reviewReportDialog(task:{id:string;projectId:string}){
 const preview=await invoke<ReviewPreview>('Run.Preview',{id:task.id}),screenshots:Record<string,string>={};
 await Promise.all(preview.report.slides.map(async slide=>{try{const result=await invoke<{dataURL:string}>('Asset.Read',{projectId:task.projectId,id:slide.assetId});screenshots[slide.assetId]=result.dataURL}catch{/* Keep the report readable if its local screenshot is unavailable. */}}));
 const d=dialog('AI 质检报告',reviewReportHTML(preview,screenshots));d.dataset.reviewDialog='report';d.classList.add('large-dialog');return d;
}
