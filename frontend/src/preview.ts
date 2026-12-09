import {Deck} from "./scene/types";
export function fitPreview(frame:HTMLIFrameElement,deck:Deck){
 const box=frame.parentElement!;const resize=()=>{const scale=Math.min(box.clientWidth/deck.canvas.widthPx,box.clientHeight/deck.canvas.heightPx);Object.assign(frame.style,{width:deck.canvas.widthPx+"px",height:deck.canvas.heightPx+"px",transform:`scale(${scale})`,left:(box.clientWidth-deck.canvas.widthPx*scale)/2+"px",top:(box.clientHeight-deck.canvas.heightPx*scale)/2+"px"})};const observer=new ResizeObserver(resize);observer.observe(box);resize();const dialog=frame.closest("dialog");dialog?.addEventListener("close",()=>observer.disconnect(),{once:true});return ()=>observer.disconnect();
}
