import {Deck,Command} from "./types";
import {AssetMap,slideHTML} from "../renderer/render";
export type LayoutIssue={slideId:string;page:number;nodeId:string;text:string;originalSize:number;suggestedSize?:number;message:string};

// Measure the same DOM used for HTML preview. Repair proposals are bounded:
// at most 15% font reduction, never below 18pt, with all content retained.
export async function reviewTextLayout(deck:Deck,assets:AssetMap={}){
 const host=document.createElement("div");host.style.cssText="position:fixed;left:-100000px;top:0;pointer-events:none;z-index:-1";document.body.append(host);
 const issues:LayoutIssue[]=[],commands:Command[]=[];
 try{
  await document.fonts.ready;
  for(let i=0;i<deck.slides.length;i++){
   const slide=deck.slides[i];host.innerHTML=slideHTML(slide,deck,assets,i);
   for(const node of slide.nodes){
    if(!["text","table"].includes(node.type)||!node.style)continue;
    const el=host.querySelector<HTMLElement>('[data-node="'+CSS.escape(node.id)+'"]')!;
    const overflowing=()=>{const inner=el.firstElementChild,r=el.getBoundingClientRect(),c=inner?.getBoundingClientRect();return el.scrollHeight>el.clientHeight+2||el.scrollWidth>el.clientWidth+2||!!(c&&c.bottom>r.bottom+2)};
    if(!overflowing())continue;
    const original=node.style.fontSizePt,scale=deck.canvas.widthPx/deck.canvas.widthIn/72,min=Math.max(18,original*.85);let size=original;
    while(size-.5>=min&&overflowing()){size-=.5;el.style.fontSize=size*scale+"px"}
    const fixed=!overflowing();
    issues.push({slideId:slide.id,page:i+1,nodeId:node.id,text:(node.text||node.rows?.flat().join(" ")||"").slice(0,100),originalSize:original,...(fixed?{suggestedSize:size}:{}),message:fixed?"可通过有限字号调整消除裁切":"需要扩展文本框、调整版式或拆页；未继续缩小字体"});
    if(fixed)commands.push({type:"ReplaceNode",slideId:slide.id,nodeId:node.id,node:{...node,style:{...node.style,fontSizePt:size}}});
   }
  }
 }finally{host.remove()}
 return {issues,commands};
}
