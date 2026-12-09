# 研究依据与资料来源

检索/阅读日期：2026-12-08。只用于设计判断，不代表已经在本项目中验证相关能力。库与工具的精确版本在 P0 锁定。

## 官方技术来源

| ID | 来源地址 | 本方案使用的结论 |
| --- | --- | --- |
| S1 | `https://github.com/wailsapp/wails`；`https://wails.io/` | Go + Web 桌面方案；本次官方 README 将 v2 和 v3.0.0 标记为稳定。该状态会变化，发布前重新核对 |
| S2 | `https://github.com/gitbrent/pptxgenjs`；`https://gitbrent.github.io/PptxGenJS/docs/api-text/`；`https://gitbrent.github.io/PptxGenJS/docs/api-charts/` | 原生对象生成与浏览器输出；HTML→PPTX 功能针对 HTML 表格，不能据此承诺任意网页转换 |
| S3 | `https://github.com/gitbrent/pptxgenjs/blob/master/src/pptxgen.ts` | 浏览器/Node 输出路径不同；浏览器结果可由应用自行处理，仍须验证桌面桥接 |
| S4 | `https://playwright.dev/docs/browsers`；`https://playwright.dev/docs/api/class-page#page-pdf` | 浏览器二进制与系统依赖需单独管理；PDF 能力不等于原生 PPTX 视觉验证 |
| S5 | `https://platform.openai.com/docs/guides/image-generation` | 图片尺寸/质量/编辑能力随服务商与模型而异；本项目不锁定具体模型或价格 |
| S6 | `https://platform.openai.com/docs/guides/structured-outputs` | 结构化输出可辅助约束格式，仍需本地业务与语义校验 |
| S7 | `https://learn.microsoft.com/en-us/office/open-xml/presentation/structure-of-a-presentationml-document` | PPTX 是包含 slide/layout/master/media 等关系的 OOXML 包；ZIP 存在不代表结构和布局正确 |
| S8 | `https://github.com/openai/openai-openapi` | 官方协议区分文本 Chat Completions/Responses 与 Images 生成/编辑端点；本次通过 Context7 查询，兼容供应商能力需独立实测 |

另通过 Context7 读取了 `/wailsapp/wails`、`/gitbrent/pptxgenjs`、`/microsoft/playwright` 的官方仓库文档/代码片段；相应信息以官方 owning source 为准。

## 项目参考

| ID | 来源 | 用途与边界 |
| --- | --- | --- |
| P1 | [arcsin1/oh-my-ppt，固定提交 dec49ccd](https://github.com/arcsin1/oh-my-ppt/tree/dec49ccd142746fbc7a345bc8a0f78a227813fd0) | 2026-12-09 按用户提供地址阅读技能、风格包、版式槽位、设计规范与生成/写入链路；[对照分析与建议](20-skill-design-reference.md)。未执行其生成、导入或导出，不将 README 数量和还原率作为本项目验收证据 |

## 用户和本地资料

| ID | 资料 | 用途与边界 |
| --- | --- | --- |
| L1 | `C:/Users/FSY/.codex/skills/slidepoise/SKILL.md` 及其 references、scripts、runtime 文件 | 分析质量机制、并行/批量预览和候选耗时；未做实测、未修改 |
| L2 | [用户流程图](assets/workflow-reference.png) | 输入、会话、规划、HTML、编辑、本地产物、导入与多格式导出 |
| L3 | 用户本次产品描述与对 SlidePoise 的反馈 | Go/HTML/桌面/本地 PPTX 是明确要求；其他默认值逐项标注 |
| L5 | 用户后续四点需求补充 | 模块 Skills、OpenAI 风格双配置、资料生成模板、吸附与标注编辑成为核心需求；详见需求对齐补充 |
| L4 | 项目已有 `.agents/skills/blue-cyan-conference` | 仅确认存在并保留；未执行该技能，也未自动采用其素材作为可分发资源 |

## 证据边界

文档没有包含真实运行的 API 兼容证明、费用测量、跨平台安装结果或 PPTX 效果验收。“支持”出现在需求/架构章节时描述目标；实际完成情况以开发任务和验收证据为准。SlidePoise 的慢速根因和平台的提速比例仍待基准实验。
