import test from 'node:test';
import assert from 'node:assert/strict';
import {renderSkillPrompt} from '../../.local/test-modules/skill-prompt-preview.cjs';

test('prompt preview formats Markdown headings, lists, emphasis, quotes, code and tables',()=>{
 const html=renderSkillPrompt('# 需求解析\n\n**准确**与*清晰*，`request`。\n\n- 第一项\n- 第二项\n\n1. 检查\n2. 交付\n\n> 来源保留\n\n```json\n{"中文":true}\n```\n\n| 内容 | 要求 |\n| --- | --- |\n| 事实 | 核对 |');
 for(const tag of ['h1','strong','em','code','ul','ol','blockquote','pre','table','th','td'])assert.match(html,new RegExp('<'+tag+'(?:>| )'));
 assert.match(html,/<div class="skill-prompt-table"><table>/);
 assert.match(html,/\{&quot;中文&quot;:true\}/);
});

test('complete built-in YAML headers remain visible and are not interpreted as headings',()=>{
 const source='\n---\r\nid: requirement-analysis\r\nname: 需求解析\r\nversion: 0.1.0\r\n---\r\n\r\n# 工作方法\r\n完整正文';
 const html=renderSkillPrompt(source);
 assert.match(html,/<pre class="skill-prompt-frontmatter"><code>---\nid: requirement-analysis\nname: 需求解析\nversion: 0.1.0\n---<\/code><\/pre>/);
 assert.match(html,/<h1>工作方法<\/h1>/);
 assert.match(html,/完整正文/);
 assert.match(renderSkillPrompt('---\n\n普通内容\n\n---'),/<hr>/);
 assert.equal((renderSkillPrompt('---\n\n普通内容\n\n---').match(/skill-prompt-frontmatter/g)||[]).length,0);
});

test('untrusted HTML, links and images produce no executable markup or resource attributes',()=>{
 const html=renderSkillPrompt('<script>window.pwned=true</script>\n<img src="https://example.invalid/pixel" onerror="window.pwned=true">\n<iframe srcdoc="<script>alert(1)</script>"></iframe>\n<svg onload="alert(1)"></svg>\n\n[说明](https://example.invalid/docs)\n![参考图](https://example.invalid/image.png)\n[危险](javascript:alert%281%29)\n[文件](file:///C:/Users/FSY/private)\n\n```html\n<img onerror="alert(1)">\n```');
 assert.doesNotMatch(html,/<(?:script|img|iframe|svg|a)\b/i);
 assert.doesNotMatch(html,/<[^>]*\s(?:src|srcdoc|href|on\w+)\s*=/i);
 assert.match(html,/&lt;script&gt;window.pwned=true&lt;\/script&gt;/);
 assert.match(html,/https:\/\/example.invalid\/docs/);
 assert.match(html,/参考图/);
 assert.match(html,/https:\/\/example.invalid\/image.png/);
});

test('long prompts retain the final paragraph and blank drafts have a readable empty state',()=>{
 const source=Array.from({length:1500},(_,i)=>`第${i+1}项：完整中文内容。`).join('\n')+'\n\n最后一段：END-OF-PROMPT';
 const html=renderSkillPrompt(source);
 assert.match(html,/第1500项/);
 assert.match(html,/最后一段：END-OF-PROMPT/);
 assert.match(renderSkillPrompt(' \n\t'),/暂无提示词内容/);
});
