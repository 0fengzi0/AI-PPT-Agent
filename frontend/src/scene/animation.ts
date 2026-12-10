import {AnimationEffect,Slide,SlideTransition,uid} from './types';

export const effectNames:Record<AnimationEffect['effect'],string>={'fade-in':'淡入','wipe-in':'擦入',spin:'旋转一周','fade-out':'淡出','wipe-out':'擦出'};
export const triggerNames:Record<AnimationEffect['trigger'],string>={'on-click':'单击时','with-previous':'与上一项同时','after-previous':'上一项之后'};
export function readingOrderAnimations(slide:Slide):AnimationEffect[]{
 return slide.nodes.filter(n=>!['decoration','accent','background','footer','header','page-number'].includes(n.role))
  .sort((a,b)=>Number(b.role==='title')-Number(a.role==='title')||a.box.y-b.box.y||a.box.x-b.box.x||a.z-b.z)
  .slice(0,100).map(n=>({id:uid('animation'),nodeId:n.id,effect:'fade-in',trigger:'on-click',durationMs:500,delayMs:0}));
}

// Kept self contained: the identical trusted function is embedded in portable HTML.
export function createAnimationPlayer(root:HTMLElement,effects:AnimationEffect[],reduced=false,onChange:()=>void=()=>{},transition?:SlideTransition){
 type Item={effect:AnimationEffect;start:number};
 const groups:Item[][]=[];
 let previousStart=0,previousEnd=0;
 for(const effect of effects){
  if(!groups.length||effect.trigger==='on-click'){groups.push([]);previousStart=effect.delayMs}
  else previousStart=(effect.trigger==='after-previous'?previousEnd:previousStart)+effect.delayMs;
  previousEnd=previousStart+effect.durationMs;
  groups[groups.length-1].push({effect,start:previousStart});
 }
 const elements=new Map([...root.querySelectorAll<HTMLElement>('[data-node]')].map(el=>[el.dataset.node!,el]));
 let cursor=-1,playing=false,generation=0,active:Animation[]=[],dead=false,pageTransition:Animation|undefined;
 const publish=()=>{root.dataset.animationStep=String(cursor+1);root.dataset.animationGroups=String(groups.length);root.dataset.animationState=pageTransition?'transitioning':playing?'playing':cursor===groups.length-1?'complete':'ready';onChange()};
 const exit=(a:AnimationEffect)=>a.effect==='fade-out'||a.effect==='wipe-out';
 const entrance=(a:AnimationEffect)=>a.effect==='fade-in'||a.effect==='wipe-in';
 const cancel=()=>{generation++;pageTransition?.cancel();pageTransition=undefined;for(const animation of active)animation.cancel();active=[];playing=false};
 const complete=()=>{for(const {effect} of groups[cursor]??[]){const el=elements.get(effect.nodeId);if(el)el.style.visibility=exit(effect)?'hidden':'visible'}for(const animation of active)animation.cancel();active=[];playing=false;publish()};
 function play(){
  cursor++;playing=true;const token=++generation;
  const promises:Promise<unknown>[]=[];
  for(const {effect,start} of groups[cursor]){
   const el=elements.get(effect.nodeId);if(!el)continue;
   let frames:Keyframe[];
   if(effect.effect==='spin')frames=[{transform:'rotate(0deg)'},{transform:'rotate(360deg)'}];
   else if(effect.effect.startsWith('wipe')){
    const direction=effect.direction??'right',opposite={right:'left',left:'right',down:'up',up:'down'} as const;
    const clip=({right:'inset(0 100% 0 0)',left:'inset(0 0 0 100%)',down:'inset(0 0 100% 0)',up:'inset(100% 0 0 0)'} as const)[exit(effect)?opposite[direction]:direction];
    frames=exit(effect)?[{clipPath:'inset(0)',visibility:'visible'},{clipPath:clip,visibility:'visible'}]:[{clipPath:clip,visibility:'visible'},{clipPath:'inset(0)',visibility:'visible'}];
   }else frames=exit(effect)?[{opacity:1,visibility:'visible'},{opacity:0,visibility:'visible'}]:[{opacity:0,visibility:'visible'},{opacity:1,visibility:'visible'}];
   if(reduced){frames=[{visibility:exit(effect)?'hidden':'visible'}]}
   const animation=el.animate(frames,{duration:reduced?1:effect.durationMs,delay:reduced?0:start,fill:'forwards',easing:'linear'});
   active.push(animation);promises.push(animation.finished.catch(()=>{}));
  }
  publish();
  void Promise.all(promises).then(()=>{if(!dead&&token===generation)complete()});
 }
 const begin=()=>{publish();if(groups.length&&effects[0].trigger!=='on-click')play()};
 function reset(withTransition=false){
  if(dead)return;
  cancel();cursor=-1;
  for(const el of elements.values())el.style.visibility='';
  const seen=new Set<string>();
  for(const effect of effects){if(seen.has(effect.nodeId))continue;seen.add(effect.nodeId);const el=elements.get(effect.nodeId);if(el&&entrance(effect))el.style.visibility='hidden'}
  const page=root.matches('.deck-slide')?root:root.querySelector<HTMLElement>('.deck-slide');
  if(withTransition&&transition&&!reduced&&page){
   const token=generation,current=page.animate([{opacity:0},{opacity:1}],{duration:transition.durationMs});
   pageTransition=current;publish();
   void current.finished.then(()=>{if(dead||token!==generation||pageTransition!==current)return;pageTransition=undefined;current.cancel();begin()},()=>{});
  }else begin();
 }
 reset(true);
 return {
  next(){if(dead)return false;if(pageTransition){pageTransition.finish();return true}if(playing){generation++;complete();return true}if(cursor+1<groups.length){play();return true}return false},
  reset,
  destroy(){dead=true;cancel();for(const el of elements.values())el.style.visibility=''},
  get playing(){return playing||!!pageTransition},get step(){return cursor+1},get total(){return groups.length}
 };
}
