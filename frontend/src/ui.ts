import {escape} from './scene/types';
import './brand.css';
export const e=escape;
export const brandIcon=(small=false)=>`<img class="app-icon${small?' small':''}" src="./app-icon.svg" width="${small?29:38}" height="${small?29:38}" alt="AI PPT Agent" draggable="false">`;
export const button=(action:string,label:string,cls='',extra='')=>`<button type="button" data-action="${action}" class="${cls}" ${extra}>${label}</button>`;
export function notify(message:string,error=false,link?:{label:string;action:()=>void}){const n=document.querySelector<HTMLElement>('#notification')!;n.replaceChildren();const text=document.createElement('span');text.textContent=message;n.append(text);if(link){const action=document.createElement('button');action.type='button';action.textContent=link.label;action.onclick=()=>{n.className='';link.action()};n.append(action)}n.className=error?'visible error':'visible';clearTimeout(timer);timer=window.setTimeout(()=>n.className='',link?15000:error?10000:5000)}
let timer=0;
export function run(work:()=>Promise<unknown>){return work().catch(error=>notify(String(error.message??error),true))}
export function field(label:string,input:string){return `<label class="field"><span>${label}</span>${input}</label>`}
export function dialog(title:string,content:string,setup?:(d:HTMLDialogElement)=>void){
 const previousFocus=document.activeElement as HTMLElement|null;
 const d=document.createElement('dialog');d.innerHTML=`<div class="dialog-heading"><h2>${e(title)}</h2><button type="button" aria-label="关闭" class="icon" data-close>×</button></div>${content}`;document.body.append(d);d.querySelector('[data-close]')!.addEventListener('click',()=>d.close());d.addEventListener('click',evt=>{if(evt.target===d){const r=d.getBoundingClientRect();if(evt.clientX<r.left||evt.clientX>r.right||evt.clientY<r.top||evt.clientY>r.bottom)d.close()}});d.addEventListener('close',()=>{d.remove();if(previousFocus?.isConnected)previousFocus.focus()});d.showModal();setup?.(d);return d;
}
