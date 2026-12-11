import {invoke,bytesToBase64} from './bridge/client';
import {Project} from './scene/types';
import {button,dialog,e,field,notify,run} from './ui';
import './presentation-import.css';

export interface ImportIssue {page:number;part:string;objectId?:string;code:string;kind:string;message:string;text?:string}
export interface ImportReport {filename:string;totalPages:number;pages:number[];issues:ImportIssue[];nativeNodes:number;imageNodes:number;requiresConsent:boolean;appliedRevision?:number}

export function parseImportPages(value:string):number[]{
 const text=value.trim();if(!text)return [];
 if(!/^\d+(?:\s*[-–]\s*\d+)?(?:\s*[,，]\s*\d+(?:\s*[-–]\s*\d+)?)*$/.test(text))throw Error('页码格式示例：1,3-5；留空导入全部页面');
 const pages=new Set<number>();
 for(const segment of text.split(/[,，]/)){const [start,end=start]=segment.split(/[-–]/).map(v=>Number(v.trim()));if(start<1||end<start||end>500)throw Error('请选择1至500内的有效页码范围');for(let page=start;page<=end;page++){if(pages.has(page))throw Error('页码不能重复');pages.add(page)}}
 return [...pages].sort((a,b)=>a-b);
}

export function importReportHTML(report:ImportReport){
 return `<div class="import-summary"><strong>${e(report.filename)}</strong><span>已选 ${report.pages.length} / ${report.totalPages} 页 · 原生对象 ${report.nativeNodes} · 图片 ${report.imageNodes}</span></div><p class="muted">原始 PPTX 已保存为独立副本。HTML 排版、原生 PPTX 实图和 Office 编辑需分别检查。</p>${report.issues.length?`<details class="import-issues" open><summary>导入限制 · ${report.issues.length} 项</summary>${report.issues.map(issue=>`<article><strong>${issue.page?'第 '+issue.page+' 页':'文件'}${issue.objectId?' · 对象 '+e(issue.objectId):''} · ${issue.kind==='unsupported'?'未导入':issue.kind==='information'?'说明':'已简化'}</strong><p>${e(issue.message)}</p>${issue.text?`<pre>${e(issue.text)}</pre>`:''}<small>${e(issue.part)} · ${e(issue.code)}</small></article>`).join('')}</details>`:'<p class="notice">未发现已知的不支持项，仍需核对实际页面的字体、换行和布局。</p>'}`;
}

export function importPresentation(openTasks:(project:Project)=>Promise<void>){
 const d=dialog('导入 PPTX 并编辑',`<form id="pptx-import-form">${field('源文件（.pptx，最多64MB）','<input name="file" type="file" accept=".pptx" required>')}${field('导入页面（留空表示全部）','<input name="pages" placeholder="例如：1,3-5">')}${field('项目名称（可选）','<input name="title" maxlength="200" placeholder="默认使用文件名">')}${field('项目文件夹（可选）','<input name="directory" placeholder="留空在默认目录中新建项目" spellcheck="false">')}${window.go?button('import-directory','选择项目文件夹'):''}<p class="notice">保留原文，将支持的文字、形状、图片和简单表格转为可编辑对象。导入在本机进行；完成后先检查候选和限制，再应用到项目。旧 .ppt 请先转为 .pptx。</p><p data-import-status role="status"></p><div class="dialog-footer"><button type="submit" class="primary">开始导入</button></div></form>`);
 d.classList.add('import-dialog');const form=d.querySelector<HTMLFormElement>('form')!,submit=form.querySelector<HTMLButtonElement>('[type=submit]')!,status=form.querySelector<HTMLElement>('[data-import-status]')!;let pending=false;
 d.addEventListener('cancel',event=>{if(pending)event.preventDefault()});
 d.addEventListener('click',event=>{if(pending&&event.target===d){event.stopImmediatePropagation();event.preventDefault()}},true);
 d.querySelector<HTMLButtonElement>('[data-action="import-directory"]')?.addEventListener('click',()=>run(async()=>{const result=await invoke<{directory:string}>('Project.PickDirectory');if(result.directory)(form.elements.namedItem('directory') as HTMLInputElement).value=result.directory}));
 form.onsubmit=event=>{event.preventDefault();if(pending||!form.reportValidity())return;run(async()=>{
  const f=new FormData(form),file=f.get('file') as File,pages=parseImportPages(String(f.get('pages')));
  if(!file.name.toLowerCase().endsWith('.pptx'))throw Error('请选择 .pptx；旧 .ppt 请先转换');
  if(file.size===0||file.size>64*1024*1024)throw Error('请选择有效且不超过64MB的 PPTX');
  pending=true;form.querySelectorAll<HTMLButtonElement>('button').forEach(b=>b.disabled=true);d.querySelector<HTMLButtonElement>('[data-close]')!.disabled=true;status.textContent='正在读取源文件…';
  try{const bytes=new Uint8Array(await file.arrayBuffer());status.textContent='正在检查文件并创建本地导入任务…';const result=await invoke<{project:Project;task:any}>('Import.Start',{filename:file.name,data:bytesToBase64(bytes),pages,title:String(f.get('title')).trim(),directory:String(f.get('directory')).trim()});d.close();notify('本地导入已启动，可在任务中检查候选');await openTasks(result.project)}
  catch(error){status.textContent=String((error as Error).message??error);throw error}
  finally{pending=false;if(d.isConnected){form.querySelectorAll<HTMLButtonElement>('button').forEach(b=>b.disabled=false);d.querySelector<HTMLButtonElement>('[data-close]')!.disabled=false;submit.disabled=false}}
 })};
}
