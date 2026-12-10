import {invoke} from './bridge/client';
import {dialog,e,notify} from './ui';
import './skills.css';

type SkillSummary={id:string;name:string;description:string;builtin:boolean;version:string;customized?:boolean};
type SkillDetail=SkillSummary&{instructions:string;originalInstructions:string;digest:string};

export async function skillsView(root:HTMLElement){
 const skills=await invoke<SkillSummary[]>('Skill.List');
 if(!root.isConnected)return;
 root.innerHTML=`<div class="page-head"><div><div class="eyebrow">HARNESS / SKILLS</div><h1>模块技能</h1><p>点击技能查看完整提示词，编辑后保存，或还原为内置原文。</p></div><span class="badge">${skills.length} 个技能</span></div><div class="project-grid">${skills.map(skill=>`<button type="button" class="card skill-card" data-skill="${e(skill.id)}" aria-label="查看并编辑${e(skill.name)}提示词" aria-haspopup="dialog"><span class="card-title"><span class="skill-name">${e(skill.name)}</span><span class="badge" data-skill-badge>${skill.customized?'已修改':skill.builtin?'内置':'技能'}</span></span><span class="muted skill-description">${e(skill.description)}</span><span class="skill-card-action">查看提示词 <span aria-hidden="true">↗</span></span></button>`).join('')}</div>`;
 root.querySelectorAll<HTMLButtonElement>('[data-skill]').forEach(card=>{
  card.onclick=async()=>{
   if(card.getAttribute('aria-busy')==='true')return;
   card.setAttribute('aria-busy','true');
   try{
    const skill=await invoke<SkillDetail>('Skill.Get',{id:card.dataset.skill});
    if(!card.isConnected)return;
    promptDialog(skill,updated=>{
     const badge=card.querySelector<HTMLElement>('[data-skill-badge]');
     if(badge)badge.textContent=updated.customized?'已修改':'内置';
    });
   }catch(error){notify(String((error as Error).message??error),true)}
   finally{card.removeAttribute('aria-busy')}
  };
 });
}

function promptDialog(initial:SkillDetail,onSaved:(skill:SkillDetail)=>void){
 let saved=initial,pending=false;
 const editable=(text:string)=>text.replace(/\r\n?/g,'\n');
 const d=dialog(`${initial.name} · 提示词`,`<form class="skill-prompt-form"><div class="skill-prompt-meta"><span class="badge" data-prompt-source></span><span class="muted">版本 ${e(initial.version)}</span></div><p class="muted skill-prompt-help" id="skill-prompt-help">修改后点击保存，后续任务会使用已保存的提示词。点击还原立即恢复内置原文。</p><label class="skill-prompt-field" for="skill-prompt"><span>完整提示词</span><textarea id="skill-prompt" name="instructions" spellcheck="false" aria-describedby="skill-prompt-help" required></textarea></label><div class="skill-prompt-state"><span data-prompt-status role="status" aria-live="polite"></span><span class="muted" data-prompt-count></span></div><p class="danger skill-prompt-error" data-prompt-error role="alert"></p><div class="dialog-footer skill-prompt-footer"><button type="button" data-prompt-reset>还原</button><div class="actions"><button type="button" data-prompt-cancel>取消</button><button type="submit" class="primary" data-prompt-save>保存修改</button></div></div></form>`);
 d.classList.add('skill-prompt-dialog');
 d.setAttribute('aria-label',`${initial.name}提示词`);
 const form=d.querySelector<HTMLFormElement>('form')!,input=d.querySelector<HTMLTextAreaElement>('#skill-prompt')!,save=d.querySelector<HTMLButtonElement>('[data-prompt-save]')!,reset=d.querySelector<HTMLButtonElement>('[data-prompt-reset]')!,cancel=d.querySelector<HTMLButtonElement>('[data-prompt-cancel]')!,close=d.querySelector<HTMLButtonElement>('[data-close]')!,status=d.querySelector<HTMLElement>('[data-prompt-status]')!,error=d.querySelector<HTMLElement>('[data-prompt-error]')!;
 input.value=initial.instructions;
 const update=(message?:string)=>{
  const dirty=input.value!==editable(saved.instructions);
  save.disabled=pending||!dirty||!input.value.trim();
  reset.disabled=pending||(!saved.customized&&input.value===editable(saved.originalInstructions));
  input.readOnly=pending;cancel.disabled=pending;close.disabled=pending;
  form.setAttribute('aria-busy',String(pending));
  d.querySelector('[data-prompt-source]')!.textContent=saved.customized?'已修改':'内置原文';
  d.querySelector('[data-prompt-count]')!.textContent=`${Array.from(input.value).length.toLocaleString()} 字符`;
  status.textContent=message??(pending?'正在保存…':dirty?'有未保存的修改':saved.customized?'已保存自定义提示词':'当前为内置原始提示词');
 };
 input.oninput=()=>{error.textContent='';update()};
 cancel.onclick=()=>d.close();
 d.addEventListener('cancel',event=>{if(pending)event.preventDefault()});
 // Keep the draft available until the local persistence operation finishes.
 d.addEventListener('click',event=>{if(pending&&event.target===d)event.stopImmediatePropagation()},true);
 const persist=async(restore:boolean)=>{
  if(pending)return;
  pending=true;error.textContent='';update(restore?'正在还原…':'正在保存…');
  try{
   const result=await invoke<SkillDetail>(restore?'Skill.Reset':'Skill.Save',{id:saved.id,expectedDigest:saved.digest,...(restore?{}:{instructions:input.value})});
   saved=result;
   if(restore||input.value!==editable(result.instructions))input.value=result.instructions;
   if(restore){input.focus();input.setSelectionRange(0,0);input.scrollTop=0}
   onSaved(result);
   update(restore?'已还原为内置原始提示词':'已保存，后续任务将使用此提示词');
  }catch(cause){error.textContent=String((cause as Error).message??cause)}
  finally{pending=false;update(error.textContent?undefined:restore?'已还原为内置原始提示词':'已保存，后续任务将使用此提示词')}
 };
 reset.onclick=()=>{void persist(true)};
 form.onsubmit=event=>{event.preventDefault();if(form.reportValidity()&&!save.disabled)void persist(false)};
 update();input.focus();input.setSelectionRange(0,0);input.scrollTop=0;
}
