import {Deck,Slide} from '../scene/types';
import {AssetMap,slideDocument} from '../renderer/render';
import {createAnimationPlayer} from '../scene/animation';
import {dialog} from '../ui';
import {fitPreview} from '../preview';

export function presentDeck(deck:Deck,assets:AssetMap,index:number,preview=false){
 const d=dialog(preview?'动画预览':'演示预览',`<div id="presentation"><iframe sandbox="allow-same-origin" title="动画演示页面"></iframe></div><div class="presentation-controls"><button id="prev">← 上一页</button><button id="replay">重播本页</button><span id="counter" role="status"></span><button id="next">下一步 →</button></div><p class="muted presentation-hint">单击页面、空格或 → 播放下一步；播放中再次推进可完成当前步。Esc 退出。</p>`);
 d.classList.add('presentation-dialog');
 const frame=d.querySelector<HTMLIFrameElement>('iframe')!,counter=d.querySelector<HTMLElement>('#counter')!,next=d.querySelector<HTMLButtonElement>('#next')!;
 let player:ReturnType<typeof createAnimationPlayer>|undefined,transition:Animation|undefined;
 const reduced=matchMedia('(prefers-reduced-motion: reduce)').matches;
 const update=()=>{if(!player)return;counter.textContent=`${index+1} / ${deck.slides.length} 页 · 动画 ${player.step} / ${player.total}${player.playing?' · 播放中':''}`;next.textContent=player.step<player.total||player.playing?'下一步 →':preview?'重播本页 ↻':'下一页 →'};
 const show=()=>{
  player?.destroy();player=undefined;transition?.cancel();
  const slide:Slide=deck.slides[index];
  frame.onload=()=>{
   if(!d.open)return;
   const root=frame.contentDocument?.querySelector<HTMLElement>('.deck-slide');if(!root)return;
   player=createAnimationPlayer(root,slide.animations??[],reduced,update);update();
   if(slide.transition&&!reduced)transition=root.animate([{opacity:0},{opacity:1}],{duration:slide.transition.durationMs});
   root.onclick=advance;
   frame.contentDocument!.onkeydown=keyboard;
  };
  frame.srcdoc=slideDocument(slide,deck,assets,index);
 };
 function advance(){if(!player)return;if(transition?.playState==='running'){transition.finish();return}if(player.next())return;if(preview)player.reset();else{index=(index+1)%deck.slides.length;show()}}
 next.onclick=advance;
 const previous=d.querySelector<HTMLButtonElement>('#prev')!;previous.disabled=preview;previous.onclick=()=>{index=(index-1+deck.slides.length)%deck.slides.length;show()};
 d.querySelector<HTMLButtonElement>('#replay')!.onclick=()=>{transition?.cancel();player?.reset()};
 function keyboard(event:KeyboardEvent){if(event.isComposing)return;if(event.key==='Escape'){event.preventDefault();d.close();return}if((event.target as Element)?.closest('button')&&[' ','Enter'].includes(event.key))return;if(['ArrowRight','PageDown',' '].includes(event.key)){event.preventDefault();advance()}if(['ArrowLeft','PageUp'].includes(event.key)){event.preventDefault();if(preview){transition?.cancel();player?.reset()}else{index=(index-1+deck.slides.length)%deck.slides.length;show()}}}
 d.addEventListener('keydown',keyboard);
 d.addEventListener('close',()=>{player?.destroy();transition?.cancel();frame.onload=null;if(frame.contentDocument)frame.contentDocument.onkeydown=null},{once:true});
 fitPreview(frame,deck);show();
}
