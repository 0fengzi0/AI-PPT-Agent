import html2canvas from "html2canvas";
import {Deck,Slide} from "../scene/types";
import {slideHTML,AssetMap} from "./render";
import {bytesToBase64} from "../bridge/client";

export interface SlideScreenshot {data:string;sha256:string}

// Snapshot the trusted Scene renderer. Model HTML/scripts are never inserted.
// Native canvas rendering avoids foreignObject SVG canvas-taint failures.
export async function slideScreenshot(slide:Slide,deck:Deck,assets:AssetMap={},index?:number):Promise<SlideScreenshot>{
 const host=document.createElement("div");
 host.style.cssText="position:fixed;left:-100000px;top:0;pointer-events:none;z-index:-1";
 host.innerHTML=slideHTML(slide,deck,assets,index);document.body.append(host);
 try{
  await document.fonts.ready;
  await Promise.all([...host.querySelectorAll("img")].map(im=>im.decode()));
  const canvas=await html2canvas(host.firstElementChild as HTMLElement,{scale:1,logging:false,foreignObjectRendering:false,allowTaint:false,backgroundColor:null,width:deck.canvas.widthPx,height:deck.canvas.heightPx});
  const png=await new Promise<Blob>((resolve,reject)=>canvas.toBlob(b=>b?resolve(b):reject(Error("标注截图编码失败")),"image/png"));
  const bytes=await png.arrayBuffer(),digest=new Uint8Array(await crypto.subtle.digest("SHA-256",bytes));
  return {data:bytesToBase64(new Uint8Array(bytes)),sha256:Array.from(digest).map(v=>v.toString(16).padStart(2,"0")).join("")};
 }finally{host.remove()}
}

// Annotations still receive only the SHA-256 of the trusted renderer's PNG.
export async function slideScreenshotHash(slide:Slide,deck:Deck,assets:AssetMap={},index?:number){
 return (await slideScreenshot(slide,deck,assets,index)).sha256;
}
