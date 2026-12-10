import JSZip from 'jszip';
import {AnimationEffect,Deck,Slide} from '../scene/types';
import templates from './animation-templates.json';
import {groupPPTXShapes} from './groups';

const namespace='http://schemas.openxmlformats.org/presentationml/2006/main';
function timingXML(slide:Slide,shapes:Map<string,string>){
 let nextID=3;
 const groups:AnimationEffect[][]=[];
 for(const effect of slide.animations??[]){
  if(!groups.length||effect.trigger==='on-click')groups.push([]);
  groups.at(-1)!.push(effect);
 }
 const builds:string[]=[];
 const body=groups.map((group,index)=>{
  const groupID=nextID++,parallelID=nextID++;
  let previousID=0;
  const effects=group.map(effect=>{
   const shape=shapes.get(effect.nodeId);if(!shape)throw Error('ANIMATION_TARGET_MISSING: '+effect.nodeId);
   const key=effect.effect+(effect.effect.startsWith('wipe')?':'+effect.direction:'') as keyof typeof templates;
   const template=templates[key];if(!template)throw Error('ANIMATION_UNSUPPORTED: '+key);
   const base=nextID;nextID+=template.idCount;
   const values:Record<string,string>={SHAPE:shape,DURATION:String(effect.durationMs),DELAY:String(effect.delayMs),END:String(effect.durationMs-1),NODE_TYPE:effect.trigger==='on-click'?'clickEffect':effect.trigger==='after-previous'?'afterEffect':'withEffect'};
   for(let i=0;i<template.idCount;i++)values['ID_'+i]=String(base+i);
   builds.push(`<p:bldP spid="${shape}" grpId="${base}" animBg="1"/>`);
   let xml=template.xml.replace(/\{\{(\w+)\}\}/g,(_,key)=>{if(!(key in values))throw Error('ANIMATION_TEMPLATE_INVALID');return values[key]});
   // Depend on the previous effect's actual begin/end, preserving the user's delay.
   // Absolute group offsets are misreported as extra delay by native animation panes.
   if(previousID)xml=xml.replace(/<p:stCondLst>[\s\S]*?<\/p:stCondLst>/,`<p:stCondLst><p:cond evt="${effect.trigger==='after-previous'?'onEnd':'onBegin'}" delay="${effect.delayMs}"><p:tn val="${previousID}"/></p:cond></p:stCondLst>`);
   previousID=base;return xml;
  }).join('');
  const automatic=index===0&&group[0].trigger!=='on-click';
  return `<p:par><p:cTn id="${groupID}" fill="hold"><p:stCondLst><p:cond delay="indefinite"/>${automatic?'<p:cond evt="onBegin" delay="0"><p:tn val="2"/></p:cond>':''}</p:stCondLst><p:childTnLst><p:par><p:cTn id="${parallelID}" fill="hold"><p:stCondLst><p:cond delay="0"/></p:stCondLst><p:childTnLst>${effects}</p:childTnLst></p:cTn></p:par></p:childTnLst></p:cTn></p:par>`;
 }).join('');
 return `<p:timing><p:tnLst><p:par><p:cTn id="1" dur="indefinite" restart="never" nodeType="tmRoot"><p:childTnLst><p:seq concurrent="1" nextAc="seek"><p:cTn id="2" dur="indefinite" nodeType="mainSeq"><p:childTnLst>${body}</p:childTnLst></p:cTn><p:prevCondLst><p:cond evt="onPrev" delay="0"><p:tgtEl><p:sldTgt/></p:tgtEl></p:cond></p:prevCondLst><p:nextCondLst><p:cond evt="onNext" delay="0"><p:tgtEl><p:sldTgt/></p:tgtEl></p:cond></p:nextCondLst></p:seq></p:childTnLst></p:cTn></p:par></p:tnLst><p:bldLst>${builds.join('')}</p:bldLst></p:timing>`;
}

export async function addPPTXAnimations(bytes:Uint8Array,deck:Deck){
 if(!deck.slides.some(s=>s.animations?.length||s.transition||s.groups?.length))return bytes;
 const zip=await JSZip.loadAsync(bytes);
 for(let i=0;i<deck.slides.length;i++){
  const slide=deck.slides[i];if(!slide.animations?.length&&!slide.transition&&!slide.groups?.length)continue;
  const path=`ppt/slides/slide${i+1}.xml`,file=zip.file(path);if(!file)throw Error('PPTX_SLIDE_MISSING');
  let xml=await file.async('string');
  if(!xml.includes(`xmlns:p="${namespace}"`))throw Error('PPTX_NAMESPACE_INVALID');
  const shapes=new Map<string,string>(),ids=new Set<string>();
  // Our compiler names every Scene object. Read final IDs rather than assuming library allocation.
  xml=xml.replace(/<p:cNvPr\b[^>]*>/g,tag=>{
   const id=tag.match(/\bid="(\d+)"/)?.[1],name=tag.match(/\bname="([A-Za-z0-9_-]+)"/)?.[1];
   if(!id)return tag;
   // Tables in the pinned compiler can reuse another object's ID. Normalize before targeting.
   let value=id;
   if(ids.has(value)){let candidate=100000;while(ids.has(String(candidate)))candidate++;value=String(candidate);tag=tag.replace(/\bid="\d+"/,`id="${value}"`)}
   ids.add(value);if(name)shapes.set(name,value);return tag;
  });
  xml=groupPPTXShapes(xml,slide,deck,ids);
  const transition=slide.transition?`<p:transition xmlns:p14="http://schemas.microsoft.com/office/powerpoint/2010/main" spd="${slide.transition.durationMs<500?'fast':slide.transition.durationMs<1500?'med':'slow'}" p14:dur="${slide.transition.durationMs}" advClick="1"><p:fade/></p:transition>`:'';
  const timing=slide.animations?.length?timingXML(slide,shapes):'';
  // Slide child order: cSld, clrMapOvr, transition, timing, extLst.
  const insertion=xml.includes('<p:extLst')?xml.indexOf('<p:extLst',xml.indexOf('</p:cSld>')+11):-1;
  const at=insertion>=0?insertion:xml.lastIndexOf('</p:sld>');if(at<0)throw Error('PPTX_SLIDE_INVALID');
  xml=xml.slice(0,at)+transition+timing+xml.slice(at);zip.file(path,xml);
 }
 return zip.generateAsync({type:'uint8array',compression:'DEFLATE'});
}
