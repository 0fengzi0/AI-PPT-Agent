import {Deck,Slide} from '../scene/types';

// This operates only on our compiler's named, flat shape tree. Keep child
// coordinates unchanged by using identical outer and child coordinate frames.
export function groupPPTXShapes(xml:string,slide:Slide,deck:Deck,usedIDs:Set<string>):string {
 if(!slide.groups?.length)return xml;
 const shapes=[...xml.matchAll(/<p:(sp|pic|graphicFrame|cxnSp)\b[\s\S]*?<\/p:\1>/g)].map(match=>({xml:match[0],at:match.index!,name:match[0].match(/<p:cNvPr\b[^>]*\bname="([A-Za-z0-9_-]+)"/)?.[1]}));
 const replacements=new Map<number,string>();
 let nextID=1;for(const id of usedIDs)nextID=Math.max(nextID,Number(id)+1);
 const sx=deck.canvas.widthIn/deck.canvas.widthPx*914400,sy=deck.canvas.heightIn/deck.canvas.heightPx*914400;
 for(const group of slide.groups){
  const members=shapes.filter(shape=>shape.name&&group.nodeIds.includes(shape.name)),nodes=slide.nodes.filter(n=>group.nodeIds.includes(n.id));
  if(members.length!==group.nodeIds.length||nodes.length!==group.nodeIds.length)throw Error('GROUP_TARGET_MISSING: '+group.id);
  if(members.some(shape=>replacements.has(shape.at)))throw Error('GROUP_MEMBERSHIP_INVALID: '+group.id);
  const left=Math.min(...nodes.map(n=>n.box.x)),top=Math.min(...nodes.map(n=>n.box.y)),right=Math.max(...nodes.map(n=>n.box.x+n.box.w)),bottom=Math.max(...nodes.map(n=>n.box.y+n.box.h));
  const x=Math.round(left*sx),y=Math.round(top*sy),w=Math.round((right-left)*sx),h=Math.round((bottom-top)*sy),id=String(nextID++);usedIDs.add(id);
  const content=`<p:grpSp><p:nvGrpSpPr><p:cNvPr id="${id}" name="${group.id}"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="${x}" y="${y}"/><a:ext cx="${w}" cy="${h}"/><a:chOff x="${x}" y="${y}"/><a:chExt cx="${w}" cy="${h}"/></a:xfrm></p:grpSpPr>${members.map(shape=>shape.xml).join('')}</p:grpSp>`;
  members.forEach((shape,i)=>replacements.set(shape.at,i===members.length-1?content:''));
 }
 for(const shape of [...shapes].reverse())if(replacements.has(shape.at))xml=xml.slice(0,shape.at)+replacements.get(shape.at)!+xml.slice(shape.at+shape.xml.length);
 return xml;
}
