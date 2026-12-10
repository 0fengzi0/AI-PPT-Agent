import PptxGenJS from 'pptxgenjs';
import {Deck} from '../scene/types';
import {AssetMap} from '../renderer/render';
import {addPPTXAnimations} from './animation';
const hex=(v:string|undefined,f='172033')=>(v||'#'+f).replace('#','');
export async function compilePPTX(d:Deck,assets:AssetMap={}):Promise<Uint8Array>{
 const pptx=new PptxGenJS();pptx.defineLayout({name:'SCENE',width:d.canvas.widthIn,height:d.canvas.heightIn});pptx.layout='SCENE';pptx.author='AI PPT Agent';pptx.subject='Editable Deck Scene';pptx.title=d.title;pptx.theme={headFontFace:d.theme.displayFont,bodyFontFace:d.theme.bodyFont};
 const sx=d.canvas.widthIn/d.canvas.widthPx,sy=d.canvas.heightIn/d.canvas.heightPx,pxToPt=sx*72;
 for(let index=0;index<d.slides.length;index++){const s=d.slides[index],p=pptx.addSlide();p.background={color:hex(s.background)};p.addNotes((s.notes??[]).join('\n'));
  for(const n of [...s.nodes].sort((a,b)=>a.z-b.z)){const b=n.box,box={x:b.x*sx,y:b.y*sy,w:b.w*sx,h:b.h*sy},st=n.style;
   if(n.type==='text'&&st)p.addText(n.text??'',{...box,fontFace:st.fontFamily,fontSize:st.fontSizePt,color:hex(st.color),bold:st.bold,italic:st.italic,align:st.align??'left',valign:st.verticalAlign==='middle'?'middle':st.verticalAlign==='bottom'?'bottom':'top',margin:(st.paddingPx??[0,0,0,0]).map(x=>x*pxToPt) as [number,number,number,number],breakLine:false,lineSpacingMultiple:st.lineHeight??1.2,paraSpaceAfter:0,objectName:n.id});
   if(n.type==='shape')p.addShape(n.shape==='ellipse'?pptx.ShapeType.ellipse:n.shape==='roundRect'?pptx.ShapeType.roundRect:pptx.ShapeType.rect,{...box,fill:{color:hex(n.fill)},line:{color:hex(n.strokeColor),width:n.strokeWidthPt??0,transparency:(n.strokeWidthPt??0)===0?100:0},rectRadius:n.cornerRadiusPx?Math.min(1,n.cornerRadiusPx*sx):undefined,objectName:n.id});
   if(n.type==='image'){const data=assets[n.assetId??''];if(!data)throw new Error('ASSET_MISSING: '+n.assetId);const asset=d.assets.find(a=>a.id===n.assetId)!;let sizing;if(n.crop){const c=n.crop;sizing=pptxgenCrop(pptx,data,box,c);}else sizing=n.fit==='cover'?pptxgenCrop(pptx,data,box):pptxgenContain(pptx,data,box,asset.widthPx,asset.heightPx);p.addImage({data,...sizing,altText:n.alt??'',objectName:n.id});}
   if(n.type==='table'&&st){const rows=(n.rows??[]).map((r,i)=>r.map(text=>({text,options:{fill:{color:hex(i===0?st.headerFill:st.bodyFill,'FFFFFF')},bold:i===0}})));p.addTable(rows,{...box,colW:n.columns!.map(v=>v*sx),rowH:box.h/rows.length,autoPage:false,fontFace:st.fontFamily,fontSize:st.fontSizePt,color:hex(st.textColor),border:{color:hex(st.borderColor),pt:.5},margin:(st.cellPaddingPx??12)*pxToPt,verbose:false,objectName:n.id});}
   if(n.type==='chart'&&st){p.addChart(n.chartType==='line'?pptx.ChartType.line:pptx.ChartType.bar,(n.series??[]).map(series=>({name:series.name,labels:n.categories!,values:series.values})),{...box,barDir:'col',catAxisLabelFontFace:st.fontFamily,catAxisLabelFontSize:st.fontSizePt,valAxisLabelFontFace:st.fontFamily,valAxisLabelFontSize:st.fontSizePt,showLegend:st.showLegend,showTitle:false,showValue:false,chartColors:n.series!.map(v=>hex(v.color)),legendFontFace:st.fontFamily,legendFontSize:st.fontSizePt,objectName:n.id});}
  }
  if(d.frame.headerText)p.addText(d.frame.headerText,{x:80*sx,y:12*sy,w:11,h:.25,fontSize:12,fontFace:d.theme.bodyFont,margin:0,color:'69758A'});
  if(d.frame.footerText)p.addText(d.frame.footerText,{x:80*sx,y:(d.canvas.heightPx-42)*sy,w:(d.canvas.widthPx-250)*sx,h:24*sy,fontSize:11,fontFace:d.theme.bodyFont,margin:0,color:'69758A'});
  if(d.frame.showPageNumber)p.addText(String(index+1).padStart(2,'0'),{x:(d.canvas.widthPx-160)*sx,y:(d.canvas.heightPx-42)*sy,w:80*sx,h:24*sy,fontSize:11,fontFace:d.theme.bodyFont,margin:0,align:'right',color:'69758A'});
 }
 return addPPTXAnimations(new Uint8Array(await pptx.write({outputType:'arraybuffer',compression:true}) as ArrayBuffer),d);
}
function pptxgenContain(p:PptxGenJS,data:string,b:{x:number;y:number;w:number;h:number},w:number,h:number){const r=Math.min(b.w/w,b.h/h),width=w*r,height=h*r;return {x:b.x+(b.w-width)/2,y:b.y+(b.h-height)/2,w:width,h:height};}
function pptxgenCrop(p:PptxGenJS,data:string,b:{x:number;y:number;w:number;h:number},crop?:{x:number;y:number;w:number;h:number}):PptxGenJS.ImageProps{return crop?{x:b.x,y:b.y,w:b.w/crop.w,h:b.h/crop.h,sizing:{type:'crop',w:b.w,h:b.h,x:b.w/crop.w*crop.x,y:b.h/crop.h*crop.y}}:{...b,sizing:{type:'cover',w:b.w,h:b.h}};}
