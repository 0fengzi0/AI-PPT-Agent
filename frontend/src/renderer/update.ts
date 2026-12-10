import {Deck,Slide} from '../scene/types';
import {AssetMap,slideHTML} from './render';

// Patch trusted renderer output in place. In particular, keep unchanged images
// mounted so editing another object does not restart their decoding/painting.
function syncElement(current:Element,next:Element){
 for(const attribute of Array.from(current.attributes))if(!next.hasAttribute(attribute.name))current.removeAttribute(attribute.name);
 for(const attribute of Array.from(next.attributes))if(current.getAttribute(attribute.name)!==attribute.value)current.setAttribute(attribute.name,attribute.value);
 const children=Array.from(next.childNodes);
 children.forEach((child,index)=>{
  const previous=current.childNodes[index];
  if(previous?.nodeType===1&&child.nodeType===1&&(previous as Element).tagName===(child as Element).tagName&&(previous as Element).namespaceURI===(child as Element).namespaceURI)syncElement(previous as Element,child as Element);
  else if(previous?.nodeType===3&&child.nodeType===3){if(previous.nodeValue!==child.nodeValue)previous.nodeValue=child.nodeValue}
  else if(previous)current.replaceChild(child,previous);
  else current.appendChild(child);
 });
 while(current.childNodes.length>children.length)current.lastChild!.remove();
}

export function updateSlide(host:HTMLElement,slide:Slide,deck:Deck,assets:AssetMap={},index?:number){
 const template=host.ownerDocument.createElement('template');template.innerHTML=slideHTML(slide,deck,assets,index);
 const next=template.content.firstElementChild!,current=host.querySelector('.deck-slide');
 if(!current){host.appendChild(next);return}
 if(current.getAttribute('style')!==next.getAttribute('style'))current.setAttribute('style',next.getAttribute('style')!);
 const nodes=new Map(Array.from(current.children).filter(child=>child.hasAttribute('data-node')).map(child=>[child.getAttribute('data-node')!,child]));
 const frame=Array.from(current.children).filter(child=>!child.hasAttribute('data-node'));
 const children=Array.from(next.children);
 children.forEach((child,i)=>{
  const id=child.getAttribute('data-node'),previous=id?nodes.get(id):frame.shift();
  const target=previous??child;
  if(previous)syncElement(previous,child);
  if(current.children[i]!==target)current.insertBefore(target,current.children[i]??null);
 });
 while(current.children.length>children.length)current.lastElementChild!.remove();
}
