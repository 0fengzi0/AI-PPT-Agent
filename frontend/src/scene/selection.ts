import {Box,SceneNode,Slide} from './types';

export function bounds(boxes:Box[]):Box {
 const x=Math.min(...boxes.map(b=>b.x)),y=Math.min(...boxes.map(b=>b.y));
 return {x,y,w:Math.max(...boxes.map(b=>b.x+b.w))-x,h:Math.max(...boxes.map(b=>b.y+b.h))-y};
}
export function expandSelection(slide:Slide,ids:Iterable<string>):Set<string> {
 const available=new Set(slide.nodes.map(n=>n.id)),selected=new Set([...ids].filter(id=>available.has(id)));
 for(const group of slide.groups??[])if(group.nodeIds.some(id=>selected.has(id)))group.nodeIds.forEach(id=>selected.add(id));
 return selected;
}
export function selectionUnits(slide:Slide,ids:Iterable<string>=slide.nodes.map(n=>n.id)) {
 const selected=expandSelection(slide,ids),grouped=new Set<string>();
 const units:{id:string;nodeIds:string[];box:Box}[]=[];
 for(const group of slide.groups??[]){
  if(!group.nodeIds.some(id=>selected.has(id)))continue;
  const nodes=slide.nodes.filter(n=>group.nodeIds.includes(n.id));
  if(!nodes.length)continue;
  units.push({id:group.id,nodeIds:nodes.map(n=>n.id),box:bounds(nodes.map(n=>n.box))});
  nodes.forEach(n=>grouped.add(n.id));
 }
 for(const node of slide.nodes)if(selected.has(node.id)&&!grouped.has(node.id))units.push({id:node.id,nodeIds:[node.id],box:{...node.box}});
 return units;
}
export function marqueeSelection(slide:Slide,box:Box):Set<string> {
 return new Set(selectionUnits(slide).filter(unit=>unit.box.x>=box.x&&unit.box.y>=box.y&&unit.box.x+unit.box.w<=box.x+box.w&&unit.box.y+unit.box.h<=box.y+box.h).flatMap(unit=>unit.nodeIds));
}
export function resizeSelection(nodes:SceneNode[],target:Box):SceneNode[] {
 const original=bounds(nodes.map(n=>n.box)),sx=target.w/original.w,sy=target.h/original.h,size=Math.min(sx,sy);
 return nodes.map(node=>{
  const next=structuredClone(node),b=node.box;
  next.box={x:target.x+(b.x-original.x)*sx,y:target.y+(b.y-original.y)*sy,w:b.w*sx,h:b.h*sy};
  if(next.columns)next.columns=next.columns.map(v=>v*sx);
  if(next.style){next.style.fontSizePt*=size;if(next.style.paddingPx)next.style.paddingPx=next.style.paddingPx.map(v=>v*size);if(next.style.cellPaddingPx!==undefined)next.style.cellPaddingPx*=size}
  if(next.strokeWidthPt!==undefined)next.strokeWidthPt*=size;
  if(next.cornerRadiusPx!==undefined)next.cornerRadiusPx*=size;
  return next;
 });
}
