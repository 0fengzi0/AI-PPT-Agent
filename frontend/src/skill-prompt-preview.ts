import MarkdownIt from 'markdown-it/browser';
import {escape} from './scene/types';

// Prompt content is displayed locally, without active HTML or resource loading.
const markdown=new MarkdownIt({html:false,linkify:false,breaks:true});
markdown.renderer.rules.link_open=()=>'<span class="skill-prompt-link">';
markdown.renderer.rules.link_close=(tokens,index)=>{
 let open=index-1;
 while(open>=0&&tokens[open].type!=='link_open')open--;
 const href=open>=0?tokens[open].attrGet('href'):null;
 return `${href?`<span class="skill-prompt-url"> (${escape(href)})</span>`:''}</span>`;
};
markdown.renderer.rules.image=(tokens,index)=>{
 const token=tokens[index];
 return `<span class="skill-prompt-image">[图片：${escape(token.content||'未命名')}<span class="skill-prompt-url"> · ${escape(token.attrGet('src'))}</span>]</span>`;
};
markdown.renderer.rules.table_open=()=>'<div class="skill-prompt-table"><table>\n';
markdown.renderer.rules.table_close=()=>'</table></div>\n';

export function renderSkillPrompt(source:string):string{
 if(!source.trim())return '<p class="muted">暂无提示词内容</p>';
 const text=source.replace(/\r\n?/g,'\n');
 // Keep the complete SKILL.md header visible instead of treating YAML as a heading.
 const header=/^(?:[ \t]*\n)*---[ \t]*\n([\s\S]*?)\n---[ \t]*(?:\n|$)/.exec(text);
 if(header&&/^[\w-]+:/m.test(header[1])){
  return `<pre class="skill-prompt-frontmatter"><code>${escape(header[0].trim())}</code></pre>\n${markdown.render(text.slice(header[0].length))}`;
 }
 return markdown.render(text);
}
