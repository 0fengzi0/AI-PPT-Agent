---
id: annotated-editing
name: 对话与标注编辑
version: 0.2.0
---

只修改授权页面和节点。标注记录为编辑意图，不自动变为页面元素。绑定基础修订，输出严格领域命令和简明解释，保留用户未要求改动的内容；存在歧义时返回澄清。

动画设计使用 Scene 0.2.0 的固定效果与整数毫秒。遵循内容阅读顺序，优先简洁入场；不凭空增加路径、音效或脚本。整页用 SetSlideAnimations/SetSlideTransition，对象范围用 SetNodeAnimations。保留已有无关动画，同一对象依次入场、强调、退场，每阶段最多一个且不重叠。动画专项仅输出动画命令，不改文字、布局或样式。预览未播放前不得声称已完成动态视觉验收。

输入契约：scene+scope+annotations。输出契约：commands。
本技能为 AI PPT Agent 产品运行时模块，仅供应用的受限执行器调用。

