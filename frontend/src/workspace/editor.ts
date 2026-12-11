import {reviewTextLayout} from '../scene/layout-review';
import {slideScreenshotHash} from '../renderer/screenshot';
import {Deck,Project,SceneNode,Slide,Box,Command,Annotation,uid} from '../scene/types';
import {invoke,bytesToBase64,saveExport} from '../bridge/client';
import {slideHTML,slideDocument,portableHTML,AssetMap} from '../renderer/render';
import {updateSlide} from '../renderer/update';
import {snapBox,alignBoxes} from '../scene/snapping';
import {bounds,expandSelection,selectionUnits,marqueeSelection,resizeSelection} from '../scene/selection';
import './selection.css';
import {button,brandIcon,e,dialog,field,notify,run} from '../ui';
import {startOutline} from '../tasks';
import {startSlideReview} from '../review';
import {assetRecovery} from './asset-recovery';
import {referenceImage} from './reference-image';
import {importReportHTML,ImportReport} from '../presentation-import';
import './reference-compare.css';
import './page-ai.css';
import './editor-toolbar.css';
import {animationPanel} from './animation-panel';
import {presentDeck} from './presentation';
const NL=String.fromCharCode(10),TAB=String.fromCharCode(9);
export class Editor {
 private index=0;private selected=new Set<string>();private assets:AssetMap={};private scale=.4;private snap=true;private tab='properties';private observer?:ResizeObserver;private destroyed=false;private saving=false;private guides:{axis:'x'|'y';position:number}[]=[];private annotations:Annotation[]=[];private annotationTool='';private keyHandler=(event:KeyboardEvent)=>this.keydown(event);
 private editPrompts=new Map<string,string>();
 private dismissInsertMenu=(event:PointerEvent)=>{const menu=this.root.querySelector<HTMLDetailsElement>('#insert-image-menu');if(menu?.open&&!menu.contains(event.target as Node))menu.open=false};
 private positionInsertMenu=()=>{
  const menu=this.root.querySelector<HTMLDetailsElement>('#insert-image-menu');if(!menu?.open)return;
  const trigger=menu.querySelector('summary')!.getBoundingClientRect(),options=menu.querySelector<HTMLElement>('.insert-image-options')!,margin=8;
  const width=options.getBoundingClientRect().width,height=options.getBoundingClientRect().height;
  const left=Math.max(margin,Math.min(trigger.left,window.innerWidth-width-margin));
  const top=Math.max(margin,Math.min(trigger.bottom+margin,window.innerHeight-height-margin));
  options.style.left=left+'px';options.style.top=top+'px';
 };
 private marqueeMode=false;private cancelPointer?:()=>void;
 private thumbnailHTML=new WeakMap<HTMLElement,string>();private renderedSlide='';private renderedCanvas='';private renderedRevision?:number;
 constructor(private root:HTMLElement,private project:Project,private deck:Deck,private back:()=>void,private tasks:()=>void,initialSlideId?:string){this.index=Math.max(0,deck.slides.findIndex(s=>s.id===initialSlideId))}
  private get slide(){return this.deck.slides[this.index]}
  get currentSlideId(){return this.slide.id}
 private get nodes(){return this.slide.nodes.filter(n=>this.selected.has(n.id))}
 async mount(){await this.loadAssets();this.guides=(await invoke<any[]>('Record.List',{projectId:this.project.id,kind:'guides'})).flatMap(v=>v.guides??[]);this.annotations=await invoke('Record.List',{projectId:this.project.id,kind:'annotation'});document.addEventListener('keydown',this.keyHandler);document.addEventListener('pointerdown',this.dismissInsertMenu);document.addEventListener('scroll',this.positionInsertMenu,true);window.addEventListener('resize',this.positionInsertMenu);this.render()}
 destroy(){this.cancelPointer?.();this.destroyed=true;this.observer?.disconnect();document.removeEventListener('keydown',this.keyHandler);document.removeEventListener('pointerdown',this.dismissInsertMenu);document.removeEventListener('scroll',this.positionInsertMenu,true);window.removeEventListener('resize',this.positionInsertMenu)}
 private async loadAssets(){for(const a of this.deck.assets){if(!this.assets[a.id]){const r=await invoke('Asset.Read',{projectId:this.project.id,id:a.id});this.assets[a.id]=r.dataURL}}}
 private status(text:string){if(this.destroyed)return;const n=this.root.querySelector('#save-status');if(n)n.textContent=text}
  private async apply(commands:Command[]){if(this.saving)throw Error('上一次修改正在保存，请稍后');this.saving=true;this.status('正在保存…');try{this.deck=await invoke<Deck>('Scene.Apply',{projectId:this.project.id,baseRevision:this.deck.revision,commands});this.index=Math.min(this.index,this.deck.slides.length-1);this.selected=expandSelection(this.slide,this.selected);this.render()}catch(err){this.updatePreview();this.drawOverlay();this.status('保存失败 · 修改未提交');throw err}finally{this.saving=false}}
 private command(type:string,nodeId?:string):Command{return {type,slideId:this.slide.id,nodeId}}
 private render(){
  if(this.destroyed)return;
  // Mount the shell and its sandbox once; a srcdoc navigation paints an empty
  // document before the slide loads, even when only one object's text changed.
  if(!this.root.querySelector('#slide-frame')){
   this.root.innerHTML=`<div class="editor">
    <header class="editor-top"><div class="editor-title">${button('back','‹','icon','aria-label="返回项目"')}${brandIcon(true)}<div><strong>${e(this.deck.title)}</strong><small id="save-status"></small></div></div><div class="actions">${button('outline','AI 规划')}${button('runs','任务')}${button('present','▷ 演示')}${button('export','导出','primary')}</div></header>
    <div class="editor-toolbar"><div class="actions">${button('undo','↶ 撤销')}${button('redo','↷ 重做')}<i></i><div class="actions insert-actions" role="group" aria-label="插入内容">${button('add-text','T 插入文字','','title="添加可编辑文本框，双击文字可修改内容"')}${button('add-shape','▭ 插入形状','','title="添加可编辑的圆角矩形，可调整大小、填充和边框"')}<details id="insert-image-menu" class="insert-image-menu"><summary title="上传本地图片，或从参考图中裁切可独立编辑的图片素材">▧ 插入图片 <span aria-hidden="true">▾</span></summary><div class="insert-image-options" role="group" aria-label="图片来源">${button('add-image','<strong>上传本地图片</strong><small>将 PNG / JPEG 作为图片对象插入当前页</small>')}${button('asset-recovery','<strong>从参考图裁切素材</strong><small>裁出图中的局部内容，作为独立图片使用</small>')}<p>按整张参考图制作页面，请使用画布上方“参考图”。</p></div></details>${button('add-table','▦ 插入表格','','title="插入两列表格，可在对象属性中编辑行列内容"')}${button('add-chart','▥ 插入图表','','title="插入可编辑柱状图，可在对象属性中修改分类与数值"')}</div></div><div class="actions">${button('snap',this.snap?'✓ 吸附':'吸附',this.snap?'selected':'')}${button('guide','＋ 参考线')}${button('history','历史')}${button('layout-review','检查排版')}${button('inspector','☷ 面板','compact-only')}</div></div>
    <div class="editor-body">
     <aside class="slide-panel"><div class="panel-head"><strong>页面 <small></small></strong>${button('add-slide','＋','icon','aria-label="添加页面"')}</div><div class="slide-list"></div><div class="page-actions">${button('duplicate-slide','复制页')}${button('up-slide','↑','icon','aria-label="页面上移"')}${button('down-slide','↓','icon','aria-label="页面下移"')}${button('delete-slide','删除页')}</div></aside>
     <section class="stage-area">
      <div class="stage-toolbar"><div class="stage-heading"></div><div class="selection-toolbar" role="group" aria-label="选择与组合"><div class="actions">${button('select-mode','框选','','title="拖框选择对象，可从页面空白处直接拖动" aria-pressed="false"')}${button('group','成组','','title="成组（Ctrl/Cmd+G）" disabled')}${button('ungroup','取消组合','','title="取消组合（Ctrl/Cmd+Shift+G）" disabled')}</div></div><div class="stage-actions"></div></div>
      <div id="stage-viewport"><div id="stage-wrapper"><div id="stage"><iframe id="slide-frame" sandbox="allow-same-origin" title="PPT 页面预览" tabindex="-1" style="width:100%;height:100%;border:0;pointer-events:none"></iframe><div id="overlay"></div></div></div></div>
      <div class="stage-footer"><div class="stage-context"><span class="stage-dimensions"></span><span class="selection-summary" role="status"></span><span class="stage-shortcuts">Shift 多选 · Alt 关闭吸附</span></div><div class="stage-zoom">${button('zoom-out','−','icon','aria-label="缩小画布"')}<span id="zoom">适应</span>${button('zoom-in','＋','icon','aria-label="放大画布"')}${button('fit','适应')}</div></div>
      <div class="notes"><label>讲者备注</label><textarea id="notes" rows="2" placeholder="添加授课提示…"></textarea></div>
     </section>
     <aside class="inspector" id="inspector"><div class="tabs" role="group" aria-label="编辑面板">${['properties','layers','ai','animations'].map((id,i)=>button('tab:'+id,['属性','对象','AI 修改','动画'][i],this.tab===id?'active':'',`aria-pressed="${this.tab===id}"`)).join('')}${button('close-inspector','×','icon compact-only inspector-close','aria-label="收起编辑面板"')}</div><div id="inspector-content"></div></aside>
    </div><footer class="editor-status"><span><span class="status-dot"></span> 本地项目</span><span>${e(this.project.directory)}</span><span></span></footer></div>`;
   this.root.querySelector<HTMLDetailsElement>('#insert-image-menu')!.ontoggle=this.positionInsertMenu;
   const frame=this.root.querySelector<HTMLIFrameElement>('#slide-frame')!;
   frame.onload=()=>this.updatePreview();
   frame.srcdoc=slideDocument(this.slide,this.deck,this.assets,this.index);
   this.observer=new ResizeObserver(()=>{this.fit();this.fitThumbnails()});
   this.observer.observe(this.root.querySelector('#stage-viewport')!);this.observer.observe(this.root.querySelector('.slide-list')!);
  }
  const canvas=this.deck.canvas,canvasKey=`${canvas.widthPx}/${canvas.heightPx}`,fit=this.renderedSlide!==this.slide.id||this.renderedCanvas!==canvasKey;
  this.root.querySelector('.editor-title strong')!.textContent=this.deck.title;
  this.root.querySelector('.panel-head strong small')!.textContent=String(this.deck.slides.length);
  this.root.querySelector('.stage-heading')!.innerHTML=`<span class="stage-page-counter">${this.index+1} / ${this.deck.slides.length}</span><span class="stage-slide-title" title="${e(this.slide.title)}">${e(this.slide.title)}</span>`;
  this.root.querySelector('.stage-actions')!.innerHTML=this.referenceActions();
  this.root.querySelector('.stage-dimensions')!.textContent=`${canvas.widthPx} × ${canvas.heightPx}`;
  this.root.querySelector('.editor-status>span:last-child')!.textContent='Scene '+this.deck.schemaVersion;
  this.root.querySelectorAll<HTMLButtonElement>('[data-action^="tab:"]').forEach(b=>{const active=b.dataset.action==='tab:'+this.tab;b.classList.toggle('active',active);b.setAttribute('aria-pressed',String(active))});
  const snap=this.root.querySelector<HTMLButtonElement>('[data-action="snap"]')!;snap.textContent=this.snap?'✓ 吸附':'吸附';snap.classList.toggle('selected',this.snap);
  const notes=this.root.querySelector<HTMLTextAreaElement>('#notes')!;if(document.activeElement!==notes)notes.value=this.slide.notes?.join(NL)??'';
  const stage=this.root.querySelector<HTMLElement>('#stage')!;stage.style.width=canvas.widthPx+'px';stage.style.height=canvas.heightPx+'px';
  this.renderThumbnails();this.updatePreview();
  const inspector=this.root.querySelector<HTMLElement>('#inspector')!,scroll=inspector.scrollTop;
  this.renderInspector();inspector.scrollTop=scroll;this.bind();
  if(fit)this.fit();else this.setScale(this.scale);this.fitThumbnails();
  this.renderedSlide=this.slide.id;this.renderedCanvas=canvasKey;
  if(this.renderedRevision!==this.deck.revision){this.status('已保存到本地 · 修订 '+this.deck.revision);this.renderedRevision=this.deck.revision}
 }
 private updatePreview(){if(this.destroyed)return;const document=this.root.querySelector<HTMLIFrameElement>('#slide-frame')?.contentDocument;if(document?.querySelector('.deck-slide'))updateSlide(document.body,this.slide,this.deck,this.assets,this.index)}
 private renderThumbnails(){
  const list=this.root.querySelector<HTMLElement>('.slide-list')!,existing=new Map(Array.from(list.querySelectorAll<HTMLElement>('[data-slide]')).map(b=>[b.dataset.slide!,b]));
  this.deck.slides.forEach((slide,i)=>{
   let thumb=existing.get(slide.id);
   if(!thumb){thumb=document.createElement('button');thumb.dataset.slide=slide.id;thumb.innerHTML='<span class="page-number"></span><div class="thumb-frame"><div class="thumb-page" style="transform-origin:top left;pointer-events:none"></div></div><small></small>'}
   thumb.className='slide-thumb'+(i===this.index?' active':'');thumb.dataset.page=String(i);thumb.setAttribute('aria-label',`第 ${i+1} 页 ${slide.title}`);
   thumb.querySelector('.page-number')!.textContent=String(i+1).padStart(2,'0');thumb.querySelector('small')!.textContent=slide.title;
   const frame=thumb.querySelector<HTMLElement>('.thumb-frame')!,page=thumb.querySelector<HTMLElement>('.thumb-page')!;frame.style.aspectRatio=`${this.deck.canvas.widthPx}/${this.deck.canvas.heightPx}`;page.style.width=this.deck.canvas.widthPx+'px';page.style.height=this.deck.canvas.heightPx+'px';
   const html=slideHTML(slide,this.deck,this.assets,i);if(this.thumbnailHTML.get(page)!==html){updateSlide(page,slide,this.deck,this.assets,i);this.thumbnailHTML.set(page,html)}
   if(list.children[i]!==thumb)list.insertBefore(thumb,list.children[i]??null);
  });
  while(list.children.length>this.deck.slides.length)list.lastElementChild!.remove();
 }
 private fit(){const v=this.root.querySelector<HTMLElement>('#stage-viewport');if(v)this.setScale(Math.max(.1,Math.min((v.clientWidth-64)/this.deck.canvas.widthPx,(v.clientHeight-40)/this.deck.canvas.heightPx)))}
  private setScale(value:number){this.scale=Math.max(.1,Math.min(2,value));const stage=this.root.querySelector<HTMLElement>('#stage')!,wrapper=this.root.querySelector<HTMLElement>('#stage-wrapper')!;stage.style.transform=`scale(${this.scale})`;wrapper.style.width=this.deck.canvas.widthPx*this.scale+'px';wrapper.style.height=this.deck.canvas.heightPx*this.scale+'px';this.root.querySelector('#zoom')!.textContent=Math.round(this.scale*100)+'%';this.drawOverlay()}
  private fitThumbnails(){this.root.querySelectorAll<HTMLElement>('.thumb-frame').forEach(frame=>{const page=frame.querySelector<HTMLElement>('.thumb-page');if(!page)return;const scale=Math.min(frame.clientWidth/this.deck.canvas.widthPx,frame.clientHeight/this.deck.canvas.heightPx);page.style.transform=`scale(${scale})`})}
 private updateSelectionControls(){
  const units=selectionUnits(this.slide,this.selected),groups=(this.slide.groups??[]).filter(g=>g.nodeIds.every(id=>this.selected.has(id)));
  const select=this.root.querySelector<HTMLButtonElement>('[data-action="select-mode"]');if(select){select.classList.toggle('selected',this.marqueeMode);select.setAttribute('aria-pressed',String(this.marqueeMode))}
  const group=this.root.querySelector<HTMLButtonElement>('[data-action="group"]'),ungroup=this.root.querySelector<HTMLButtonElement>('[data-action="ungroup"]');
  if(group)group.disabled=units.length<2;if(ungroup)ungroup.disabled=!groups.length;
  const label=this.root.querySelector('.selection-summary');if(label)label.textContent=this.selected.size?`已选 ${this.selected.size} 个对象${groups.length?' · '+groups.length+' 个组合':''}`:'';
  const shortcuts=this.root.querySelector<HTMLElement>('.stage-shortcuts');if(shortcuts)shortcuts.hidden=this.selected.size>0;
 }
 private drawOverlay(){
  const overlay=this.root.querySelector<HTMLElement>('#overlay');if(!overlay)return;
  const multiple=this.nodes.length>1,box=multiple?bounds(this.nodes.map(n=>n.box)):undefined;
  overlay.classList.toggle('marquee-mode',this.marqueeMode);overlay.style.setProperty('--handle',9/this.scale+'px');overlay.style.setProperty('--border',1.5/this.scale+'px');
  overlay.innerHTML=`${this.slide.nodes.map(n=>`<div class="hitbox ${this.selected.has(n.id)?'chosen':''}" data-hit="${n.id}" style="left:${n.box.x}px;top:${n.box.y}px;width:${n.box.w}px;height:${n.box.h}px;z-index:${n.z+1}">${this.selected.has(n.id)&&!multiple?'<span class="resize-handle" data-resize="se"></span>':''}</div>`).join('')}${box?`<div class="selection-box" data-selection-box style="left:${box.x}px;top:${box.y}px;width:${box.w}px;height:${box.h}px"><span class="resize-handle" data-selection-resize="se"></span></div>`:''}${this.guides.map(g=>`<div class="guide" style="${this.lineStyle(g)}"></div>`).join('')}${this.annotations.filter(a=>a.slideId===this.slide.id).map(a=>`<div class="annotation ${a.type}" title="${e(a.comment)}" style="left:${a.geometry.x}px;top:${a.geometry.y}px;width:${a.geometry.w}px;height:${a.geometry.h}px;border-width:${2/this.scale}px"><span style="font-size:${12/this.scale}px">${e(a.comment)}</span>${a.type==='arrow'?'<i>➜</i>':''}</div>`).join('')}`;
  overlay.onpointerdown=ev=>this.pointer(ev);overlay.ondblclick=ev=>{if(this.marqueeMode||this.annotationTool)return;const n=this.slide.nodes.find(n=>n.id===(ev.target as HTMLElement).closest<HTMLElement>('[data-hit]')?.dataset.hit);if(n?.type==='text')this.editText(n)};
  const viewport=this.root.querySelector<HTMLElement>('#stage-viewport')!;viewport.onpointerdown=ev=>{if(ev.target===viewport||ev.target===this.root.querySelector('#stage-wrapper')){if(ev.button===0&&!this.saving&&!this.annotationTool)this.startMarquee(ev,viewport)}};
  this.updateSelectionControls();
 }
 private lineStyle(g:{axis:'x'|'y';position:number}){return g.axis==='x'?`left:${g.position}px;top:0;width:${1/this.scale}px;height:100%`:`top:${g.position}px;left:0;height:${1/this.scale}px;width:100%`}
 private logical(ev:PointerEvent){const r=this.root.querySelector('#stage')!.getBoundingClientRect();return {x:(ev.clientX-r.left)/this.scale,y:(ev.clientY-r.top)/this.scale}}
 private selectNode(id:string,toggle=false){
  const ids=expandSelection(this.slide,[id]),remove=toggle&&[...ids].every(id=>this.selected.has(id));
  if(!toggle)this.selected.clear();for(const member of ids){if(remove)this.selected.delete(member);else this.selected.add(member)}
  this.drawOverlay();this.renderInspector();
 }
 private startMarquee(ev:PointerEvent,host:HTMLElement){
  ev.preventDefault();this.cancelPointer?.();
  const initial=new Set(this.selected),start=this.logical(ev),overlay=this.root.querySelector<HTMLElement>('#overlay')!,mark=document.createElement('div');
  mark.className='selection-marquee';let moved=false;
  if(!ev.shiftKey)this.selected.clear();this.drawOverlay();this.renderInspector();
  host.setPointerCapture(ev.pointerId);
  const cleanup=()=>{host.onpointermove=null;host.onpointerup=null;host.onpointercancel=null;host.onlostpointercapture=null;this.cancelPointer=undefined;if(host.hasPointerCapture(ev.pointerId))host.releasePointerCapture(ev.pointerId);mark.remove()};
  this.cancelPointer=()=>{cleanup();this.selected=initial;this.marqueeMode=false;this.drawOverlay();this.renderInspector()};
  host.onpointermove=move=>{
   const p=this.logical(move);if(Math.hypot(move.clientX-ev.clientX,move.clientY-ev.clientY)<3&&!moved)return;moved=true;
   const left=Math.max(0,Math.min(this.deck.canvas.widthPx,Math.min(start.x,p.x))),top=Math.max(0,Math.min(this.deck.canvas.heightPx,Math.min(start.y,p.y))),right=Math.max(0,Math.min(this.deck.canvas.widthPx,Math.max(start.x,p.x))),bottom=Math.max(0,Math.min(this.deck.canvas.heightPx,Math.max(start.y,p.y)));
   const box={x:left,y:top,w:right-left,h:bottom-top},ids=marqueeSelection(this.slide,box);this.selected=new Set([...(ev.shiftKey?initial:[]),...ids]);
   this.drawOverlay();Object.assign(mark.style,{left:box.x+'px',top:box.y+'px',width:box.w+'px',height:box.h+'px'});overlay.append(mark);
  };
  host.onpointerup=()=>{cleanup();this.marqueeMode=false;this.drawOverlay();this.renderInspector()};host.onpointercancel=()=>this.cancelPointer?.();host.onlostpointercapture=()=>this.cancelPointer?.();
 }
 private previewNodes(nodes:SceneNode[]){
  const overlay=this.root.querySelector<HTMLElement>('#overlay')!,changes=new Map(nodes.map(n=>[n.id,n]));
  for(const node of nodes){const hit=overlay.querySelector<HTMLElement>(`[data-hit="${node.id}"]`);if(hit)Object.assign(hit.style,{left:node.box.x+'px',top:node.box.y+'px',width:node.box.w+'px',height:node.box.h+'px'})}
  const selection=overlay.querySelector<HTMLElement>('[data-selection-box]');if(selection){const box=bounds(nodes.map(n=>n.box));Object.assign(selection.style,{left:box.x+'px',top:box.y+'px',width:box.w+'px',height:box.h+'px'})}
  const document=this.root.querySelector<HTMLIFrameElement>('#slide-frame')?.contentDocument;if(document?.querySelector('.deck-slide'))updateSlide(document.body,{...this.slide,nodes:this.slide.nodes.map(n=>changes.get(n.id)??n)},this.deck,this.assets,this.index);
 }
 private pointer(ev:PointerEvent){
  if(ev.button!==0||this.saving)return;
  const overlay=this.root.querySelector<HTMLElement>('#overlay')!,target=ev.target as HTMLElement,hit=target.closest<HTMLElement>('[data-hit]'),resizing=!!target.closest('[data-resize],[data-selection-resize]');
  if(this.annotationTool){this.drawAnnotation(ev,overlay);return}
  if(this.marqueeMode||(!hit&&!resizing)){this.startMarquee(ev,overlay);return}
  ev.preventDefault();
  if(hit){const id=hit.dataset.hit!;if(ev.shiftKey&&!resizing){this.selectNode(id,true);return}if(!this.selected.has(id))this.selectNode(id)}
  const originals=this.nodes.map(n=>structuredClone(n));if(!originals.length)return;
  const original=bounds(originals.map(n=>n.box)),canvas=this.deck.canvas,frame=this.deck.frame;
  this.drawOverlay();this.renderInspector();overlay.setPointerCapture(ev.pointerId);let changes=originals,moved=false;
  const cleanup=()=>{overlay.onpointermove=null;overlay.onpointerup=null;overlay.onpointercancel=null;overlay.onlostpointercapture=null;this.cancelPointer=undefined;if(overlay.hasPointerCapture(ev.pointerId))overlay.releasePointerCapture(ev.pointerId)};
  this.cancelPointer=()=>{cleanup();this.updatePreview();this.drawOverlay()};
  overlay.onpointermove=move=>{
   let dx=(move.clientX-ev.clientX)/this.scale,dy=(move.clientY-ev.clientY)/this.scale,guides:{axis:'x'|'y';position:number}[]=[];
   if(!resizing){
    const result=snapBox({...original,x:original.x+dx,y:original.y+dy},this.slide.nodes.filter(n=>!this.selected.has(n.id)).map(n=>n.box),{w:canvas.widthPx,h:canvas.heightPx},this.scale,this.snap&&!move.altKey,this.guides);
    dx=Math.max(-original.x,Math.min(canvas.widthPx-original.x-original.w,result.box.x-original.x));dy=Math.max(frame.headerHeightPx-original.y,Math.min(canvas.heightPx-frame.footerHeightPx-original.y-original.h,result.box.y-original.y));guides=result.guides;
    changes=originals.map(n=>({...n,box:{...n.box,x:n.box.x+dx,y:n.box.y+dy}}));
   }else{
    const minX=Math.max(...originals.map(n=>Math.min(12,n.box.w)/n.box.w)),minY=Math.max(...originals.map(n=>Math.min(12,n.box.h)/n.box.h)),maxX=(canvas.widthPx-original.x)/original.w,maxY=(canvas.heightPx-frame.footerHeightPx-original.y)/original.h;
    let sx=Math.max(minX,Math.min(maxX,1+dx/original.w)),sy=Math.max(minY,Math.min(maxY,1+dy/original.h));
    if(move.shiftKey){const ratio=Math.max(minX,minY,Math.min(maxX,maxY,Math.abs(sx-1)>Math.abs(sy-1)?sx:sy));sx=sy=ratio}
    const box={...original,w:original.w*sx,h:original.h*sy};
    changes=originals.length>1?resizeSelection(originals,box):originals.map(n=>({...n,box}));
   }
   moved=changes.some((n,i)=>Object.keys(n.box).some(key=>Math.abs(n.box[key as keyof Box]-originals[i].box[key as keyof Box])>.01));
   this.previewNodes(changes);overlay.querySelectorAll('.snap-guide').forEach(n=>n.remove());for(const g of guides){const line=document.createElement('div');line.className='guide snap-guide';line.style.cssText=this.lineStyle(g);overlay.append(line)}
  };
  overlay.onpointerup=()=>{cleanup();if(moved)run(()=>this.apply(changes.map(n=>resizing&&originals.length>1?{...this.command('ReplaceNode',n.id),node:n}:{...this.command(resizing?'ResizeNode':'MoveNode',n.id),box:n.box})));else{this.updatePreview();this.drawOverlay()}};
  overlay.onpointercancel=()=>this.cancelPointer?.();overlay.onlostpointercapture=()=>this.cancelPointer?.();
 }
 private drawAnnotation(ev:PointerEvent,overlay:HTMLElement){const start=this.logical(ev),type=this.annotationTool as Annotation['type'],nodeIds=[...this.selected],baseRevision=this.deck.revision;const mark=document.createElement('div');mark.className='annotation '+type;overlay.append(mark);overlay.setPointerCapture(ev.pointerId);let geometry:Box={...start,w:10,h:10};overlay.onpointermove=move=>{const p=this.logical(move);geometry={x:Math.max(0,Math.min(start.x,p.x)),y:Math.max(0,Math.min(start.y,p.y)),w:Math.max(10,Math.abs(p.x-start.x)),h:Math.max(10,Math.abs(p.y-start.y))};Object.assign(mark.style,{left:geometry.x+'px',top:geometry.y+'px',width:geometry.w+'px',height:geometry.h+'px'})};overlay.onpointerup=()=>{overlay.onpointermove=null;overlay.onpointerup=null;this.annotationTool='';dialog('标注说明',`<form>${field('希望 AI 修改什么？','<textarea name="comment" rows="3" required autofocus></textarea>')}<button class="primary">保存标注</button></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=evt=>{evt.preventDefault();run(async()=>{const comment=String(new FormData(evt.currentTarget as HTMLFormElement).get('comment'));const screenshotHash=await slideScreenshotHash(this.slide,this.deck,this.assets,this.index);const a:Annotation={id:uid('annotation'),slideId:this.slide.id,baseRevision,type,geometry,nodeIds,comment,screenshotHash};await invoke('Record.Put',{projectId:this.project.id,kind:'annotation',id:a.id,value:a});this.annotations.push(a);d.close();this.drawOverlay();this.renderInspector()})}})}}
  private renderInspector(){this.updateSelectionControls();const panel=this.root.querySelector<HTMLElement>('#inspector-content')!,nodes=this.nodes,n=nodes.length===1?nodes[0]:undefined;
  if(this.tab==='animations'){animationPanel(panel,this.slide,this.selected,commands=>this.apply(commands),()=>presentDeck(structuredClone(this.deck),{...this.assets},this.index,true),()=>run(()=>this.animationAI()),this.deck.slides.map(s=>s.id));return}
 if(this.tab==='layers'){
  const seen=new Set<string>();
  panel.innerHTML=`<div class="inspector-heading"><strong>对象图层</strong><span>${this.slide.nodes.length}</span></div><p class="muted">由上至下为前景到背景，Shift 可多选；组合按整体选择。</p><div class="layer-list">${[...this.slide.nodes].sort((a,b)=>b.z-a.z).map(node=>{
   const group=this.slide.groups?.find(g=>g.nodeIds.includes(node.id));let heading='';
   if(group&&!seen.has(group.id)){seen.add(group.id);heading=`<button data-layer-group="${group.id}" class="layer-group ${this.selected.has(node.id)?'active':''}"><span>▧</span><strong>组合 · ${group.nodeIds.length} 个对象</strong></button>`}
   return heading+`<button data-layer="${node.id}" class="${this.selected.has(node.id)?'active ':''}${group?'group-member':''}"><span>${{text:'T',shape:'□',image:'▧',table:'▦',chart:'▥'}[node.type]}</span><div><strong>${e(node.text?.slice(0,22)||node.alt||node.role)}</strong><small>${group?'组内 · ':''}${e(node.id)}</small></div></button>`;
  }).join('')}</div>`;
  panel.querySelectorAll<HTMLButtonElement>('[data-layer]').forEach(b=>b.onclick=ev=>this.selectNode(b.dataset.layer!,ev.shiftKey));
  panel.querySelectorAll<HTMLButtonElement>('[data-layer-group]').forEach(b=>b.onclick=ev=>{const group=this.slide.groups!.find(g=>g.id===b.dataset.layerGroup)!;this.selectNode(group.nodeIds[0],ev.shiftKey)});return;
 }
 if(this.tab==='ai'){this.renderPageAI(panel);return}
 panel.innerHTML=`<div class="inspector-heading"><strong>${nodes.length?'对象属性':'页面设置'}</strong><span>${nodes.length?nodes.length+' 已选':'16:9'}</span></div>${n?this.nodeProperties(n):nodes.length>1?'<p class="muted">已多选，可成组、整体缩放、对齐、复制或删除。组合可先取消组合再逐个编辑。</p>':`${field('页面标题',`<input id="slide-title" value="${e(this.slide.title)}">`)}${field('背景颜色',`<input type="color" id="slide-background" value="${this.slide.background}">`)}<p class="muted">点击画布中的对象，或在对象列表选择。</p>`}${nodes.length?`<div class="divider"></div><h3>对齐与排列</h3><div class="align-grid">${[['left','左对齐'],['center','水平居中'],['right','右对齐'],['top','顶对齐'],['middle','垂直居中'],['bottom','底对齐'],['space-x','横向等距'],['space-y','纵向等距']].map(([id,label])=>button('align:'+id,label)).join('')}</div><label class="check"><input id="align-canvas" type="checkbox" ${selectionUnits(this.slide,this.selected).length===1?'checked':''}>相对于画布</label><div class="actions wrap">${button('front','置顶')}${button('back-layer','置底')}${button('duplicate-node','复制')}${button('delete-node','删除','danger')}</div>`:''}<div class="divider"></div><p class="muted">${this.snap?'吸附已开启 · 6 屏幕像素':'吸附已关闭'}<br>标注和参考线仅用于编辑。</p>`;
 panel.querySelector<HTMLInputElement>('#slide-background')?.addEventListener('change',ev=>run(()=>this.apply([{...this.command('SetSlideBackground'),background:(ev.target as HTMLInputElement).value}])));panel.querySelector<HTMLInputElement>('#slide-title')?.addEventListener('change',ev=>run(()=>this.apply([{...this.command('SetSlideTitle'),text:(ev.target as HTMLInputElement).value}])));
  panel.querySelectorAll<HTMLInputElement|HTMLTextAreaElement|HTMLSelectElement>('[data-prop]').forEach(input=>input.onchange=()=>run(async()=>{if(!n)return;const next=structuredClone(n),key=input.dataset.prop!,value=input.type==='checkbox'?(input as HTMLInputElement).checked:input.type==='number'?Number(input.value):input.value;if(key.startsWith('box.'))(next.box as any)[key.slice(4)]=value;else if(key.startsWith('style.'))(next.style as any)[key.slice(6)]=value;else (next as any)[key]=value;if(n.type==='table'&&key==='box.w')next.columns=next.columns!.map(v=>v*next.box.w/n.box.w);await this.apply([{...this.command('ReplaceNode',n.id),node:next}])}));panel.querySelectorAll<HTMLButtonElement>('[data-action]').forEach(b=>b.onclick=()=>run(()=>this.action(b.dataset.action!)))}
 private renderPageAI(panel:HTMLElement){const count=this.selected.size;
 panel.innerHTML=`<div class="page-ai-context"><span>第 ${this.index+1} 页</span><strong title="${e(this.slide.title)}">${e(this.slide.title)}</strong></div>${field('修改范围',`<select id="ai-edit-scope"><option value="page">当前页全部对象</option><option value="selection" ${count?'selected':'disabled'}>仅选中对象（${count} 个）</option></select>`)}${field('修改要求',`<textarea id="ai-prompt" rows="5" placeholder="例如：把本页改为三列布局；或制作一页课程目标，包含知识、能力、素养三个方面。">${e(this.editPrompts.get(this.slide.id)??'')}</textarea>`)}${button('ai-edit','生成修改候选','primary full')}<p class="muted page-ai-help">结合本页内容与标注生成候选，预览后应用，可撤销。按图制作请使用画布上方“参考图”。</p><details class="page-ai-annotations"><summary>标注局部修改</summary><div class="annotation-tools">${[['rect','▭ 框选'],['circle','◯ 圈画'],['arrow','➜ 箭头'],['text','T 标注']].map(([id,label])=>button('annotate:'+id,label,this.annotationTool===id?'selected':'')).join('')}</div><div class="annotation-list">${this.annotations.filter(a=>a.slideId===this.slide.id).map(a=>`<div class="annotation-card"><span>${e(a.comment)}</span><small>修订 ${a.baseRevision} · ${e(a.type)}</small></div>`).join('')||'<p class="muted">选择标注工具后在画布拖动。</p>'}</div></details>`;
 panel.querySelector<HTMLTextAreaElement>('#ai-prompt')!.oninput=ev=>this.editPrompts.set(this.slide.id,(ev.target as HTMLTextAreaElement).value);
 panel.querySelectorAll<HTMLButtonElement>('[data-action]').forEach(b=>b.onclick=()=>run(async()=>{if(b.dataset.action!.startsWith('annotate:')){this.annotationTool=b.dataset.action!.split(':')[1];panel.querySelectorAll('[data-action^="annotate:"]').forEach(n=>n.classList.toggle('selected',n===b));notify('在画布拖动标注区域')}else await this.action(b.dataset.action!)}));
 }
 private nodeProperties(n:SceneNode){const b=n.box,s=n.style;return `<span class="badge">${e(n.type)} · ${e(n.role)}</span><div class="property-grid">${(['x','y','w','h'] as const).map(k=>field(k.toUpperCase(),`<input type="number" data-prop="box.${k}" value="${Math.round(b[k]*10)/10}" step="1">`)).join('')}</div>${n.type==='text'&&s?`${field('文字内容',`<textarea data-prop="text" rows="5">${e(n.text)}</textarea>`)}${field('字体',`<input data-prop="style.fontFamily" value="${e(s.fontFamily)}">`)}<div class="property-grid">${field('字号（pt）',`<input type="number" min="1" max="300" data-prop="style.fontSizePt" value="${s.fontSizePt}">`)}${field('文字颜色',`<input type="color" data-prop="style.color" value="${s.color}">`)}</div><div class="actions"><label class="check"><input type="checkbox" data-prop="style.bold" ${s.bold?'checked':''}>粗体</label><label class="check"><input type="checkbox" data-prop="style.italic" ${s.italic?'checked':''}>斜体</label></div>${field('段落对齐',`<select data-prop="style.align">${['left','center','right'].map((v,i)=>`<option value="${v}" ${s.align===v?'selected':''}>${['左对齐','居中','右对齐'][i]}</option>`).join('')}</select>`)}${field('行高',`<input type="number" step=".05" min="1" max="3" data-prop="style.lineHeight" value="${s.lineHeight??1.2}">`)}`:n.type==='shape'?`${field('填充颜色',`<input type="color" data-prop="fill" value="${n.fill}">`)}${field('边框颜色',`<input type="color" data-prop="strokeColor" value="${n.strokeColor}">`)}${field('边框宽度 pt',`<input type="number" data-prop="strokeWidthPt" min="0" value="${n.strokeWidthPt}">`)}`:n.type==='image'?`${field('图片说明',`<input data-prop="alt" value="${e(n.alt)}">`)}${field('图片适应',`<select data-prop="fit"><option value="contain" ${n.fit==='contain'?'selected':''}>完整显示</option><option value="cover" ${n.fit==='cover'?'selected':''}>填充裁切</option></select>`)}${button('replace-image','替换图片')}${button('crop-image','编辑裁切')}`:n.type==='table'?button('table-data','编辑表格内容'):n.type==='chart'?button('chart-data','编辑图表数据'):''}`}
  private bind(){this.root.querySelectorAll<HTMLButtonElement>('[data-action]').forEach(b=>{if(!b.closest('#inspector-content'))b.onclick=()=>{const menu=b.closest<HTMLDetailsElement>('.insert-image-menu');if(menu){menu.open=false;menu.querySelector('summary')!.focus()}run(()=>this.action(b.dataset.action!))}});this.root.querySelectorAll<HTMLButtonElement>('[data-page]').forEach(b=>b.onclick=()=>{this.cancelPointer?.();this.marqueeMode=false;this.index=Number(b.dataset.page);this.selected.clear();this.render()});this.root.querySelector<HTMLTextAreaElement>('#notes')!.onchange=ev=>run(async()=>{const slide=structuredClone(this.slide);slide.notes=(ev.target as HTMLTextAreaElement).value.split(NL);await this.apply([{...this.command('ReplaceSlide'),slide}])})}
  private async action(a:string):Promise<void>{
  this.cancelPointer?.();if(this.saving)throw Error('上一次修改正在保存，请稍后');
 if(a.startsWith('tab:')){this.tab=a.slice(4);this.render();if(this.tab==='ai')this.root.querySelector<HTMLTextAreaElement>('#ai-prompt')!.focus();return}if(a.startsWith('annotate:')){this.annotationTool=a.split(':')[1];notify('在画布拖动标注区域');return}if(a==='ai-edit'){await this.startEdit();return}if(a.startsWith('align:')){const nodes=this.nodes,units=selectionUnits(this.slide,this.selected),canvas=this.root.querySelector<HTMLInputElement>('#align-canvas')?.checked;if(!units.length||((a==='align:space-x'||a==='align:space-y')&&units.length<3)||(!canvas&&units.length<2))return;const top=this.deck.frame.headerHeightPx,boxes=alignBoxes(units.map(unit=>({...unit.box,y:unit.box.y-(canvas?top:0)})),a.slice(6),canvas?{w:this.deck.canvas.widthPx,h:this.deck.canvas.heightPx-this.deck.frame.footerHeightPx-top}:undefined);await this.apply(nodes.map(n=>{const i=units.findIndex(unit=>unit.nodeIds.includes(n.id));return {...this.command('MoveNode',n.id),box:{...n.box,x:n.box.x+boxes[i].x-units[i].box.x,y:n.box.y+boxes[i].y+(canvas?top:0)-units[i].box.y}}}));return}
  switch(a){case 'select-mode':this.annotationTool='';this.marqueeMode=!this.marqueeMode;this.drawOverlay();break;case 'group':if(selectionUnits(this.slide,this.selected).length>=2)await this.apply([{...this.command('GroupNodes'),groupId:uid('group'),nodeIds:[...this.selected]}]);break;case 'ungroup':{const commands=(this.slide.groups??[]).filter(g=>g.nodeIds.every(id=>this.selected.has(id))).map(g=>({...this.command('UngroupNodes'),groupId:g.id}));if(commands.length)await this.apply(commands);break}case 'back':this.back();break;case 'outline':await startOutline(this.project,this.deck.revision,this.tasks);break;case 'runs':this.tasks();break;case 'snap':this.snap=!this.snap;this.render();break;case 'fit':this.fit();break;case 'zoom-in':this.setScale(this.scale+.1);break;case 'zoom-out':this.setScale(this.scale-.1);break;case 'inspector':this.root.querySelector('#inspector')!.classList.toggle('drawer-open');break;case 'close-inspector':this.root.querySelector('#inspector')!.classList.remove('drawer-open');break;
 case 'undo':case 'redo':this.deck=await invoke('Scene.Restore',{projectId:this.project.id,mode:a});this.index=Math.min(this.index,this.deck.slides.length-1);this.selected.clear();this.render();break;
 case 'add-text':{const n:SceneNode={id:uid(),type:'text',role:'body',box:{x:240,y:340,w:1000,h:150},z:this.maxZ()+1,text:'双击编辑文字',style:{fontFamily:this.deck.theme.bodyFont,fontSizePt:28,color:this.deck.theme.colors[0],align:'left',verticalAlign:'top',paddingPx:[0,0,0,0],lineHeight:1.2}};await this.apply([{...this.command('InsertNode'),node:n}]);this.selected=new Set([n.id]);this.drawOverlay();this.renderInspector();break}
 case 'add-shape':await this.apply([{...this.command('InsertNode'),node:{id:uid(),type:'shape',role:'decoration',box:{x:260,y:360,w:500,h:260},z:this.maxZ()+1,shape:'roundRect',fill:this.deck.theme.colors[1],strokeColor:this.deck.theme.colors[1],strokeWidthPt:0,cornerRadiusPx:24}}]);break;
 case 'add-table':await this.apply([{...this.command('InsertNode'),node:{id:uid(),type:'table',role:'table',box:{x:200,y:300,w:1500,h:420},z:this.maxZ()+1,columns:[750,750],rows:[['项目','说明'],['示例一','可编辑内容'],['示例二','双列数据']],style:{fontFamily:this.deck.theme.bodyFont,fontSizePt:24,textColor:'#172033',headerFill:'#DDE8FC',bodyFill:'#FFFFFF',borderColor:'#9EAFC9',cellPaddingPx:18}}}]);break;
 case 'add-chart':await this.apply([{...this.command('InsertNode'),node:{id:uid(),type:'chart',role:'chart',box:{x:300,y:320,w:1300,h:560},z:this.maxZ()+1,chartType:'column',categories:['甲','乙','丙'],series:[{name:'示例数据',values:[30,60,45],color:this.deck.theme.colors[1]}],style:{fontFamily:this.deck.theme.bodyFont,fontSizePt:18,showLegend:false}}}]);break;
 case 'add-image':case 'replace-image':this.pickImage(a==='replace-image'?this.nodes[0]:undefined);break;
 case 'delete-node':if(this.nodes.length)await this.apply(this.nodes.map(n=>this.command('RemoveNode',n.id)));break;
 case 'duplicate-node':if(this.nodes.length){
  const selected=this.nodes,box=bounds(selected.map(n=>n.box)),dx=Math.min(24,this.deck.canvas.widthPx-box.x-box.w),dy=Math.min(24,this.deck.canvas.heightPx-this.deck.frame.footerHeightPx-box.y-box.h),ids=new Map(selected.map(n=>[n.id,uid()]));
  const commands:Command[]=selected.map((n,i)=>{const copy=structuredClone(n);copy.id=ids.get(n.id)!;copy.z=this.maxZ()+i+1;copy.box.x+=dx;copy.box.y+=dy;return {...this.command('InsertNode'),node:copy}});
  for(const group of this.slide.groups??[])if(group.nodeIds.every(id=>ids.has(id)))commands.push({...this.command('GroupNodes'),groupId:uid('group'),nodeIds:group.nodeIds.map(id=>ids.get(id)!)});
  await this.apply(commands);this.selected=new Set(ids.values());this.drawOverlay();this.renderInspector();
 }break;
 case 'front':case 'back-layer':if(this.nodes.length)await this.apply(this.nodes.map((n,i)=>{const next=structuredClone(n);next.z=a==='front'?this.maxZ()+i+1:Math.min(...this.slide.nodes.map(n=>n.z))-this.nodes.length+i;return {...this.command('ReplaceNode',n.id),node:next}}));break;
 case 'add-slide':{const slide:Slide={id:uid('slide'),revision:1,title:'新页面',background:'#FFFFFF',nodes:[]};await this.apply([{type:'InsertSlide',slide}]);this.index=this.deck.slides.length-1;this.selected.clear();this.render();break}
  case 'duplicate-slide':{const slide=structuredClone(this.slide);slide.id=uid('slide');slide.revision=1;slide.title+=' 副本';const ids=new Map<string,string>();slide.nodes.forEach(n=>{const id=uid();ids.set(n.id,id);n.id=id});slide.animations=slide.animations?.map(a=>({...a,id:uid('animation'),nodeId:ids.get(a.nodeId)!}));slide.groups=slide.groups?.map(g=>({id:uid('group'),nodeIds:g.nodeIds.map(id=>ids.get(id)!)}));await this.apply([{type:'InsertSlide',slide}]);this.index=this.deck.slides.length-1;this.selected.clear();this.render();break}
 case 'delete-slide':if(this.deck.slides.length===1)throw Error('至少保留一页');await this.apply([this.command('RemoveSlide')]);break;
 case 'up-slide':case 'down-slide':{const j=this.index+(a==='up-slide'?-1:1);if(j<0||j>=this.deck.slides.length)return;const order=this.deck.slides.map(s=>s.id);[order[this.index],order[j]]=[order[j],order[this.index]];await this.apply([{type:'ReorderSlides',order}]);this.index=j;this.render();break}
  case 'asset-recovery':this.assetRecovery();break;case 'reference-workspace':this.referenceSource();break;case 'layout-review':await this.layoutReview();break;case 'guide':this.guideDialog();break;case 'history':await this.history();break;case 'export':await this.exportDialog();break;case 'present':this.present();break;case 'table-data':this.tableData();break;case 'chart-data':this.chartData();break;case 'crop-image':this.cropImage();break;
 }}
 private async startEdit(){const prompt=this.root.querySelector<HTMLTextAreaElement>('#ai-prompt')?.value.trim()??'';if(!prompt)throw Error('请填写本页制作或修改要求');const selectedOnly=this.root.querySelector<HTMLSelectElement>('#ai-edit-scope')?.value==='selection',slide=this.slide,baseRevision=this.deck.revision,scope={slideIds:[slide.id],nodeIds:selectedOnly?[...this.selected]:[],wholeDeck:false},annotations=this.annotations.filter(a=>a.slideId===slide.id);if(selectedOnly&&!scope.nodeIds.length)throw Error('请先选择要修改的对象');const connections=await invoke<any[]>('Provider.List'),llm=connections.find(p=>p.id==='llm');dialog('确认本页 AI 修改范围',`<p>${e(prompt)}</p><div class="notice">范围：第 ${this.index+1} 页「${e(slide.title)}」 · ${selectedOnly?scope.nodeIds.length+' 个选中对象':'本页全部对象'}。<br>本页内容、修改要求与标注将发送给：${e(llm?.name??'未配置')} · ${e(llm?.baseURL)} · ${e(llm?.model)}。生成后先预览候选，再应用；失败可在任务页重试。</div><div class="dialog-footer"><button id="start-ai-edit" class="primary">生成本页候选</button></div><p id="page-ai-status" class="danger" role="alert"></p>`,d=>{const start=d.querySelector<HTMLButtonElement>('#start-ai-edit')!;start.onclick=()=>run(async()=>{start.disabled=true;try{await invoke('Run.Start',{projectId:this.project.id,kind:'edit',input:{prompt,baseRevision,scope,annotations},limits:{maxRequests:3,maxImages:0}});d.close();this.tasks()}catch(err){if(d.isConnected)d.querySelector('#page-ai-status')!.textContent=String((err as Error).message??err);throw err}finally{start.disabled=false}})})}
  private assetRecovery(){assetRecovery(this.project.id,this.deck,async deck=>{this.deck=deck;await this.loadAssets();this.render()},async asset=>{const available=this.deck.canvas.heightPx-this.deck.frame.headerHeightPx-this.deck.frame.footerHeightPx;const factor=Math.min(this.deck.canvas.widthPx*.45/asset.widthPx,available*.55/asset.heightPx);const w=asset.widthPx*factor,h=asset.heightPx*factor;await this.apply([{...this.command('InsertNode'),node:{id:uid(),type:'image',role:'illustration',assetId:asset.id,fit:'contain',alt:'恢复的局部素材',crop:{x:0,y:0,w:1,h:1},box:{x:(this.deck.canvas.widthPx-w)/2,y:this.deck.frame.headerHeightPx+(available-h)/2,w,h},z:this.maxZ()+1}}])})}
  private referenceActions(){return button('reference-workspace','▧ 参考图','reference-entry','aria-label="参考图：按图制作、页面对照、上传或生成"')}
  private referenceSource(){const previousFocus=document.activeElement;const d=referenceImage(this.project.id,this.deck,this.slide,async deck=>{this.deck=deck;await this.loadAssets();this.render()},this.tasks,{assets:this.assets});d.addEventListener('close',()=>{if(!previousFocus?.isConnected&&!this.destroyed)this.root.querySelector<HTMLButtonElement>('[data-action="reference-workspace"]')?.focus()},{once:true})}
 private async layoutReview(){
  const frozen=structuredClone(this.deck),assets={...this.assets},base=frozen.revision,slideId=this.slide.id,report=await reviewTextLayout(frozen,assets);
  const content='<p>基于本机实际 HTML 字体测量 · 修订 '+base+'。Office 排版另行验证。</p><p>'+report.issues.length+' 处可能裁切，'+report.commands.length+' 处可提出有限字号修正（最多缩小15%，不低于18pt）。</p>'+report.issues.map(i=>'<p>第 '+i.page+' 页 · '+e(i.text)+'<br><small>'+e(i.message)+(i.suggestedSize?'：'+i.originalSize+' → '+i.suggestedSize+' pt':'')+'</small></p>').join('')+'<p class="muted">需要视觉检查时，可发起当前页 AI 质检；下一步会显示发送目的地供你确认。</p><div class="dialog-footer"><button type="button" id="start-layout-ai-review">AI 当前页质检…</button><button type="button" id="apply-layout" class="primary" '+(report.commands.length?'':'disabled')+'>应用可修复项（可撤销）</button></div>';
  dialog('文字排版检查',content,d=>{
   d.querySelector<HTMLButtonElement>('#start-layout-ai-review')!.onclick=()=>run(async()=>{
    if(this.destroyed||this.saving||base!==this.deck.revision||slideId!==this.slide.id)throw Error('页面已变化，请重新检查当前页');
    d.close();await startSlideReview(this.project.id,frozen,slideId,assets,this.tasks,()=>!this.destroyed&&!this.saving&&base===this.deck.revision&&slideId===this.slide.id);
   });
   d.querySelector<HTMLButtonElement>('#apply-layout')!.onclick=()=>run(async()=>{if(base!==this.deck.revision)throw Error('页面已变化，请重新检查排版');await this.apply(report.commands);d.close();notify('排版修正已保存，其余问题需调整版式')});
  });
 }
 private maxZ(){return Math.max(0,...this.slide.nodes.map(n=>n.z))}
 private editText(n:SceneNode){dialog('编辑文字',`<form>${field('文字内容',`<textarea name="text" rows="8" autofocus>${e(n.text)}</textarea>`)}<button class="primary">保存文字</button></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=ev=>{ev.preventDefault();run(async()=>{const text=String(new FormData(ev.currentTarget as HTMLFormElement).get('text'));await this.apply([{...this.command('SetText',n.id),text}]);d.close()})}})}
 private pickImage(target?:SceneNode){const input=document.createElement('input');input.type='file';input.accept='image/png,image/jpeg';input.onchange=()=>run(async()=>{const f=input.files?.[0];if(!f)return;const a=await invoke('Asset.Import',{projectId:this.project.id,baseRevision:this.deck.revision,filename:f.name,data:bytesToBase64(new Uint8Array(await f.arrayBuffer()))});this.deck=await invoke('Project.Snapshot',{projectId:this.project.id});await this.loadAssets();if(target)await this.apply([{...this.command('ReplaceAsset',target.id),assetId:a.id,fit:target.fit}]);else await this.apply([{...this.command('InsertNode'),node:{id:uid(),type:'image',role:'illustration',box:{x:240,y:260,w:1000,h:600},z:this.maxZ()+1,assetId:a.id,fit:'contain',alt:f.name}}])});input.click()}
 private guideDialog(){dialog('参考线',`<form><div class="property-grid">${field('方向','<select name="axis"><option value="x">垂直线 X</option><option value="y">水平线 Y</option></select>')}${field('逻辑坐标','<input name="position" type="number" value="960" min="0" required>')}</div><button class="primary">添加</button> <button type="button" id="clear-guides">清除全部</button></form>`,d=>{const save=async()=>{await invoke('Record.Put',{projectId:this.project.id,kind:'guides',id:'default',value:{guides:this.guides}});d.close();this.drawOverlay()};d.querySelector<HTMLFormElement>('form')!.onsubmit=ev=>{ev.preventDefault();const f=new FormData(ev.currentTarget as HTMLFormElement),axis=String(f.get('axis')) as 'x'|'y',position=Number(f.get('position'));if(position>(axis==='x'?this.deck.canvas.widthPx:this.deck.canvas.heightPx)){notify('参考线坐标超出画布',true);return}this.guides.push({axis,position});run(save)};d.querySelector<HTMLButtonElement>('#clear-guides')!.onclick=()=>{this.guides=[];run(save)}})}
 private async history(){const rows=await invoke<any[]>('Scene.History',{projectId:this.project.id});dialog('版本历史',`<p class="muted">恢复会创建新修订，保留已有历史。</p><div class="history-list">${rows.map(r=>`<div><span><strong>修订 ${r.revision}</strong> · ${e(r.summary)}<small>${e(r.createdAt)}</small></span><button data-restore="${r.revision}" ${r.revision===this.deck.revision?'disabled':''}>恢复</button></div>`).join('')}</div>`,d=>{d.querySelectorAll<HTMLButtonElement>('[data-restore]').forEach(b=>b.onclick=()=>run(async()=>{this.deck=await invoke('Scene.Restore',{projectId:this.project.id,revision:Number(b.dataset.restore),mode:'restore'});this.index=Math.min(this.index,this.deck.slides.length-1);this.selected.clear();await this.loadAssets();d.close();this.render()}))})}
 private async exportDialog(){
  const deck=structuredClone(this.deck),assets={...this.assets};
  const preflight=await invoke('Export.Preflight',{projectId:this.project.id,revision:deck.revision}),imports:ImportReport[]=preflight.importReports??[];
  dialog('导出与交付',`<p>固定修订 <strong>${deck.revision}</strong> · ${deck.slides.length} 页</p><div class="evidence"><div>模型结构 <strong class="success">已通过</strong></div><div>HTML 视觉 <span>未人工验收</span></div><div>原生 PPTX 实图 <span>未检查</span></div><div>Office 可编辑性 <span>未检查</span></div></div><p class="muted">${e(preflight.fontNotice)}</p><div class="notice">PPTX 使用原生文字、形状、表格和图表。照片与插画保留为可替换图片。标注、选框和参考线不进入导出。</div>${preflight.issues.map((v:any)=>`<p class="danger">${e(v.message)}</p>`).join('')}${imports.length?`<details data-export-imports><summary>项目的导入报告（含历史记录）</summary><p class="muted">新文件根据当前页面重建，原文件中未导入的对象和功能不会自动恢复。</p>${imports.map(importReportHTML).join('')}</details>`:''}<div class="dialog-footer"><button data-format="html">保存便携 HTML</button><button data-format="pptx" class="primary">保存可编辑 PPTX</button></div><p id="export-progress" role="status"></p>`,d=>{
   d.querySelectorAll<HTMLButtonElement>('[data-format]').forEach(b=>b.onclick=()=>run(async()=>{
    if(preflight.issues.some((x:any)=>x.severity==='error'))throw Error('素材预检失败，请先修复');
    d.querySelectorAll<HTMLButtonElement>('button[data-format]').forEach(v=>v.disabled=true);
    const status=d.querySelector('#export-progress')!,progress=(s:string)=>status.textContent=s;
    try{
     const format=b.dataset.format!;progress('正在编译固定修订…');
     const bytes=format==='html'?new TextEncoder().encode(portableHTML(deck,assets)):await this.compile(deck,assets);
     const name=deck.title.replace(/[<>:"/\|?*]/g,'_')+(imports.length?' - 编辑版':'')+'.'+format;
     const report=await saveExport(this.project.id,deck.revision,format,name,bytes,progress);
     status.textContent='已保存：'+report.path;notify('导出已保存到本地');
    }finally{d.querySelectorAll<HTMLButtonElement>('button[data-format]').forEach(v=>v.disabled=false)}
   }));
  });
 }
 private compile(deck:Deck,assets:AssetMap){return new Promise<Uint8Array>((resolve,reject)=>{const worker=new Worker('./worker.js');const timeout=setTimeout(()=>{worker.terminate();reject(Error('PPTX 编译超时'))},120000);worker.onmessage=ev=>{clearTimeout(timeout);worker.terminate();if(ev.data.error)reject(Error(ev.data.error));else resolve(new Uint8Array(ev.data.bytes))};worker.onerror=ev=>{clearTimeout(timeout);worker.terminate();reject(Error(ev.message))};worker.postMessage({deck,assets})})}
  private present(){presentDeck(structuredClone(this.deck),{...this.assets},this.index)}
  private async animationAI(){const slideId=this.slide.id,baseRevision=this.deck.revision,scope={slideIds:[slideId],nodeIds:[...this.selected],wholeDeck:false};const connections=await invoke<any[]>('Provider.List'),llm=connections.find(p=>p.id==='llm');dialog('AI 设计动画',`<form>${field('动画要求','<textarea name="prompt" rows="4" required autofocus placeholder="例如：标题自动淡入，正文按阅读顺序单击出现。"></textarea>')}<div class="notice">范围：${scope.nodeIds.length?'选中的 '+scope.nodeIds.length+' 个对象':'当前页'}。只修改动画。当前页内容和要求将发送给 ${e(llm?.name??'未配置')} · ${e(llm?.baseURL)} · ${e(llm?.model)}。先预览候选，再应用；失败可在任务页重试。</div><div class="dialog-footer"><button class="primary">生成动画候选</button></div><p id="animation-ai-status" class="danger" role="alert"></p></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=event=>{event.preventDefault();const prompt=String(new FormData(event.currentTarget as HTMLFormElement).get('prompt')).trim();if(!prompt)return;run(async()=>{const b=d.querySelector<HTMLButtonElement>('button.primary')!;b.disabled=true;try{await invoke('Run.Start',{projectId:this.project.id,kind:'edit',input:{prompt,baseRevision,scope,annotations:[],animationOnly:true},limits:{maxRequests:3,maxImages:0}});d.close();this.tasks()}catch(err){d.querySelector('#animation-ai-status')!.textContent=String((err as Error).message??err);throw err}finally{b.disabled=false}})}})}
 private tableData(){const n=this.nodes[0];if(n?.type!=='table')return;dialog('编辑表格',`<form><p class="muted">每行一组，用 Tab 分隔列。列数保持 ${n.columns!.length} 列。</p><textarea name="data" rows="9">${e(n.rows!.map(r=>r.join(TAB)).join(NL))}</textarea><div class="dialog-footer"><button class="primary">保存表格</button></div></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=ev=>{ev.preventDefault();run(async()=>{const rows=String(new FormData(ev.currentTarget as HTMLFormElement).get('data')).split(NL).map(r=>r.split(TAB));await this.apply([{...this.command('SetTableCells',n.id),rows}]);d.close()})}})}
 private chartData(){const n=this.nodes[0];if(n?.type!=='chart')return;dialog('编辑图表数据',`<form><p class="muted">修改类别和系列数值，数组长度必须一致。</p><textarea name="data" rows="12" spellcheck="false">${e(JSON.stringify({categories:n.categories,series:n.series},null,2))}</textarea><div class="dialog-footer"><button class="primary">保存数据</button></div></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=ev=>{ev.preventDefault();run(async()=>{const data=JSON.parse(String(new FormData(ev.currentTarget as HTMLFormElement).get('data')));await this.apply([{...this.command('SetChartData',n.id),categories:data.categories,series:data.series}]);d.close()})}})}
 private cropImage(){const n=this.nodes[0];if(n?.type!=='image')return;const c=n.crop??{x:0,y:0,w:1,h:1};dialog('图片裁切',`<form><p class="muted">归一化图片区域（0–1），宽高与起点之和不可超过 1。</p><div class="property-grid">${(['x','y','w','h'] as const).map(k=>field(k.toUpperCase(),`<input type="number" name="${k}" min="0" max="1" step=".01" value="${c[k]}">`)).join('')}</div><button class="primary">应用裁切</button></form>`,d=>{d.querySelector<HTMLFormElement>('form')!.onsubmit=ev=>{ev.preventDefault();run(async()=>{const f=new FormData(ev.currentTarget as HTMLFormElement),crop={x:Number(f.get('x')),y:Number(f.get('y')),w:Number(f.get('w')),h:Number(f.get('h'))};await this.apply([{...this.command('ReplaceAsset',n.id),crop,fit:n.fit}]);d.close()})}})}
 private keydown(ev:KeyboardEvent){
  if(document.querySelector('dialog[open]')||ev.isComposing)return;const target=ev.target as HTMLElement;if(target.matches('input,textarea,select')||target.isContentEditable)return;
  const mod=ev.ctrlKey||ev.metaKey,key=ev.key.toLowerCase();
  if(ev.key==='Escape'){const menu=this.root.querySelector<HTMLDetailsElement>('#insert-image-menu');if(menu?.open){ev.preventDefault();menu.open=false;menu.querySelector('summary')!.focus();return}ev.preventDefault();if(this.cancelPointer){this.cancelPointer();return}this.selected.clear();this.annotationTool='';this.marqueeMode=false;this.drawOverlay();this.renderInspector();return}
  if(this.cancelPointer||this.saving)return;
  if(mod&&key==='a'){ev.preventDefault();this.selected=new Set(this.slide.nodes.map(n=>n.id));this.drawOverlay();this.renderInspector();return}
  if(mod&&key==='g'){ev.preventDefault();run(()=>this.action(ev.shiftKey?'ungroup':'group'));return}
  if(mod&&key==='z'){ev.preventDefault();run(()=>this.action(ev.shiftKey?'redo':'undo'));return}
  if(mod&&key==='y'){ev.preventDefault();run(()=>this.action('redo'));return}
  if(mod&&key==='d'){ev.preventDefault();run(()=>this.action('duplicate-node'));return}
  if(ev.key==='Delete'||ev.key==='Backspace'){ev.preventDefault();run(()=>this.action('delete-node'));return}
  const delta:Record<string,[number,number]>={ArrowLeft:[-1,0],ArrowRight:[1,0],ArrowUp:[0,-1],ArrowDown:[0,1]};
  if(delta[ev.key]&&this.nodes.length){
   ev.preventDefault();const [x,y]=delta[ev.key],step=ev.shiftKey?10:1,box=bounds(this.nodes.map(n=>n.box));
   const dx=Math.max(-box.x,Math.min(this.deck.canvas.widthPx-box.x-box.w,x*step)),dy=Math.max(this.deck.frame.headerHeightPx-box.y,Math.min(this.deck.canvas.heightPx-this.deck.frame.footerHeightPx-box.y-box.h,y*step));
   if(dx||dy)run(()=>this.apply(this.nodes.map(n=>({...this.command('MoveNode',n.id),box:{...n.box,x:n.box.x+dx,y:n.box.y+dy}}))));
  }
 }
}

