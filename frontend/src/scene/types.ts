export interface Box {x:number;y:number;w:number;h:number}
export interface Style {fontFamily:string;fontSizePt:number;color?:string;bold?:boolean;italic?:boolean;align?:'left'|'center'|'right';verticalAlign?:'top'|'middle'|'bottom';paddingPx?:number[];lineHeight?:number;textColor?:string;headerFill?:string;bodyFill?:string;borderColor?:string;cellPaddingPx?:number;showLegend?:boolean}
export interface Series {name:string;values:number[];color:string}
export interface SceneNode {id:string;type:'text'|'shape'|'image'|'table'|'chart';role:string;box:Box;z:number;sourceRefs?:string[];text?:string;style?:Style;shape?:'rect'|'roundRect'|'ellipse';fill?:string;strokeColor?:string;strokeWidthPt?:number;cornerRadiusPx?:number;assetId?:string;fit?:'cover'|'contain';alt?:string;crop?:Box;rows?:string[][];columns?:number[];chartType?:'column'|'line';categories?:string[];series?:Series[]}
export interface AnimationEffect {id:string;nodeId:string;effect:'fade-in'|'wipe-in'|'spin'|'fade-out'|'wipe-out';direction?:'left'|'right'|'up'|'down';trigger:'on-click'|'with-previous'|'after-previous';durationMs:number;delayMs:number}
export interface SlideTransition {effect:'fade';durationMs:number}
export interface NodeGroup {id:string;nodeIds:string[]}
export interface Slide {id:string;revision:number;title:string;background:string;referenceImageAssetId?:string;referenceRegion?:Box;notes?:string[];nodes:SceneNode[];groups?:NodeGroup[];animations?:AnimationEffect[];transition?:SlideTransition}
export interface Theme {id:string;revision:number;name:string;bodyFont:string;displayFont:string;colors:string[]}
export interface Asset {id:string;path:string;mime:string;sha256:string;widthPx:number;heightPx:number;provenance?:string}
export interface Deck {schemaVersion:'0.1.0'|'0.2.0'|'0.3.0';id:string;revision:number;title:string;canvas:{widthPx:number;heightPx:number;widthIn:number;heightIn:number};theme:Theme;frame:{headerHeightPx:number;footerHeightPx:number;headerText?:string;footerText?:string;showPageNumber:boolean};assets:Asset[];slides:Slide[]}
export interface Command {type:string;slideId?:string;nodeId?:string;nodeIds?:string[];groupId?:string;text?:string;box?:Box;node?:SceneNode;slide?:Slide;style?:Partial<Style>;fill?:string;background?:string;assetId?:string;fit?:string;crop?:Box;rows?:string[][];columns?:number[];categories?:string[];series?:Series[];order?:string[];theme?:Theme;animations?:AnimationEffect[];transition?:SlideTransition|null}
export interface Annotation {id:string;slideId:string;baseRevision:number;type:'rect'|'circle'|'arrow'|'text';geometry:Box;nodeIds:string[];comment:string;screenshotHash:string}
export interface Project {id:string;title:string;directory:string;revision:number;pages:number;updatedAt:string;available:boolean}
export const uid=(prefix='node')=>prefix+'-'+crypto.randomUUID().replaceAll('-','').slice(0,20);
export const escape=(v:unknown)=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]!));
