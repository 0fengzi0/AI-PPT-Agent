import {Deck,Slide} from '../scene/types';
import {AssetMap,slideDocument} from '../renderer/render';
import {createAnimationPlayer} from '../scene/animation';
import {dialog} from '../ui';
import {fitPreview} from '../preview';

export function presentDeck(deck:Deck,assets:AssetMap,index:number,preview=false){
 let reduced=matchMedia('(prefers-reduced-motion: reduce)').matches;
 const d=dialog(preview?'动画预览':'演示预览',
  '<div id="presentation"><iframe sandbox="allow-same-origin" title="动画演示页面"></iframe></div>'+
  '<div class="presentation-controls"><button id="prev">← 上一页</button><button id="replay">重播本页</button><button id="play-all" aria-pressed="false">自动播放本页</button><span id="counter" role="status"></span><button id="next">下一步 →</button></div>'+
  '<p class="muted presentation-hint">单击页面、空格或 → 按设置逐步播放；自动播放本页可连续预览所有步骤。播放中再次推进可完成当前步。Esc 退出。</p>'+
  '<p id="motion-notice" class="muted presentation-hint" '+(reduced?'':'hidden')+'>系统已开启减少动态效果，当前只逐步显示和隐藏内容。<button id="full-motion">播放完整动画</button></p>');
 d.classList.add('presentation-dialog');
 const frame=d.querySelector<HTMLIFrameElement>('iframe')!,counter=d.querySelector<HTMLElement>('#counter')!,next=d.querySelector<HTMLButtonElement>('#next')!,playAll=d.querySelector<HTMLButtonElement>('#play-all')!;
 let player:ReturnType<typeof createAnimationPlayer>|undefined,automatic=false,timer:ReturnType<typeof setTimeout>|undefined;
 const stopAutomatic=()=>{automatic=false;clearTimeout(timer);timer=undefined;playAll.textContent='自动播放本页';playAll.setAttribute('aria-pressed','false')};
 const update=()=>{
  if(!player)return;
  const state=frame.contentDocument?.querySelector<HTMLElement>('.deck-slide')?.dataset.animationState;
  const status=state==='transitioning'?'页面切换中':player.playing?'播放中':!player.total?'本页无对象动画':player.step<player.total?'等待单击':'本页动画已完成';
  counter.textContent=(index+1)+' / '+deck.slides.length+' 页 · 动画 '+player.step+' / '+player.total+' · '+status;
  next.textContent=player.step<player.total||player.playing?(player.step===0&&!player.playing?'开始动画 →':'下一步 →'):preview?'重播本页 ↻':'下一页 →';
  next.disabled=preview&&!player.total&&!player.playing;
  playAll.disabled=!player.total;
  clearTimeout(timer);timer=undefined;
  if(automatic&&!player.playing){
   if(player.step>=player.total)stopAutomatic();
   else timer=setTimeout(()=>{timer=undefined;if(automatic&&d.open)player?.next()},250);
  }
 };
 const show=()=>{
  stopAutomatic();player?.destroy();player=undefined;
  const slide:Slide=deck.slides[index];
  frame.onload=()=>{
   if(!d.open)return;
   const root=frame.contentDocument?.querySelector<HTMLElement>('.deck-slide');if(!root)return;
   player=createAnimationPlayer(root,slide.animations??[],reduced,update,slide.transition);update();
   root.onclick=advance;
   frame.contentDocument!.onkeydown=keyboard;
  };
  frame.srcdoc=slideDocument(slide,deck,assets,index);
 };
 function advance(){if(!player)return;stopAutomatic();if(player.next())return;if(preview)player.reset();else{index=(index+1)%deck.slides.length;show()}}
 next.onclick=advance;
 playAll.onclick=()=>{
  if(!player)return;
  if(automatic){stopAutomatic();update();return}
  automatic=true;playAll.textContent='停止自动播放';playAll.setAttribute('aria-pressed','true');
  if(player.step>=player.total&&!player.playing)player.reset();
  else if(!player.playing)player.next();
  update();
 };
 const previous=d.querySelector<HTMLButtonElement>('#prev')!;previous.disabled=preview;previous.onclick=()=>{index=(index-1+deck.slides.length)%deck.slides.length;show()};
 d.querySelector<HTMLButtonElement>('#replay')!.onclick=()=>{stopAutomatic();player?.reset()};
 d.querySelector<HTMLButtonElement>('#full-motion')!.onclick=()=>{reduced=false;d.querySelector<HTMLElement>('#motion-notice')!.hidden=true;show();next.focus()};
 function keyboard(event:KeyboardEvent){
  if(event.isComposing)return;
  if(event.key==='Escape'){event.preventDefault();d.close();return}
  if((event.target as Element)?.closest('button')&&[' ','Enter'].includes(event.key))return;
  if(['ArrowRight','PageDown',' '].includes(event.key)){event.preventDefault();advance()}
  if(['ArrowLeft','PageUp'].includes(event.key)){event.preventDefault();if(preview){stopAutomatic();player?.reset()}else{index=(index-1+deck.slides.length)%deck.slides.length;show()}}
 }
 d.addEventListener('keydown',keyboard);
 d.addEventListener('close',()=>{stopAutomatic();player?.destroy();frame.onload=null;if(frame.contentDocument)frame.contentDocument.onkeydown=null},{once:true});
 fitPreview(frame,deck);show();
}
