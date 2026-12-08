# AI PPT Agent

一个以 Go 为后端、HTML 为编辑界面的跨平台桌面 AI 演示文稿创作平台。平台通过可恢复、可观察的 Harness 编排 LLM、视觉理解和图片生成 API，将用户想法与资料转化为设计参考图、可编辑网页幻灯片和本地 PPTX。

**当前状态：需求与架构设计 v0.2，2026-12-08。已补充模块 Skills、OpenAI 风格模型配置、资料生成模板、辅助吸附和标注 AI 编辑。已有文档、协议草案、数据示例和目录骨架，应用尚未实现。**

## 产品流程

```mermaid
flowchart LR
    A[主题 / 文档 / 对话] --> B[项目与创作会话]
    B --> C[大纲与统一视觉规范]
    C --> D[逐页生成设计参考图]
    D --> E[视觉理解与结构化页面模型]
    E --> F[HTML 幻灯片]
    F --> G[预览 / 吸附辅助编辑 / 对话与标注 AI 编辑]
    G --> E
    E --> H[确定性 PPTX 导出]
    H --> I[本地保存与导出报告]
    J[上传 PPTX / PDF / 图片] --> T[模板分析与模板库]
    T --> C
    T --> E
    F -.后续阶段.-> K[演示 / PDF / 图片 / 视频]
```

这里的 Harness 是管理 AI 工作流的应用运行层：负责上下文、工具能力、步骤调度、状态持久化、预算、重试、质量检查和人工反馈。它不是一次性把提示词发送给模型的包装器。

## 设计原则

- 图片是视觉目标，原始文本和数据是内容依据；图片中的错字不能覆盖用户确认的内容。
- `Deck Scene` 是页面的统一结构化模型，HTML 与 PPTX 都从它生成。AI 编辑和人工编辑都写回该模型。
- 导出采用确定性映射，不在每次导出时重新调用 AI 猜测布局。
- 文字、基本形状、简单表格和支持的图表保留原生编辑能力；照片和复杂插画保留为可替换图片对象。
- 对照 SlidePoise 的优秀效果建立质量基线，采用逐页流水线、缓存、增量修改和批量检查改善速度。
- 本地优先，密钥由用户提供；用户可以查看、取消、恢复任务，并知道资料何时会发送给外部 API。
- 核心模块对应版本化 Skills，按需加载；LLM 与生图采用统一风格的连接配置。
- 用户上传的 PPTX/PDF/图片可提炼为模板，新内容通过槽位复用版式；人工辅助与标注 AI 编辑共享页面版本。

## 建议技术方向

| 层 | 设计建议 | 决策状态 |
| --- | --- | --- |
| 桌面壳 | Wails，优先验证当前稳定主线 | 待 P0 锁定版本与系统矩阵 |
| 后端 | Go，模块化单体、持久任务执行器 | 用户指定，已纳入设计 |
| 前端 | HTML/CSS + TypeScript；建议 React + Vite | 设计默认，可替换 UI 框架 |
| 页面模型 | JSON Schema 约束的 Deck Scene | 核心架构决策 |
| PPTX 导出 | 浏览器侧 PptxGenJS 适配层，Go 负责安全落盘 | 待 P0 验证 WebView/Worker/中文排版 |
| 存储 | 项目内 SQLite + 内容寻址素材目录 | 设计默认，尚未实现 |
| 强化渲染 | 可选 Chromium 工具包；原生 PPTX 预览适配器 | 按需启用，独立评估安装包成本 |

前端使用 TypeScript 并不改变 HTML 前端这一定位。首选方案的核心 PPTX 导出不要求用户另外安装 Node.js；Node.js 用于开发构建。可选工具包和 SlidePoise 适配器另有依赖，不能视为已内置。

## 文档入口

| 文档 | 用途 |
| --- | --- |
| [项目说明](docs/01-project-overview.md) | 产品定位、范围、默认假设与待确认事项 |
| [需求规格](docs/02-requirements.md) | 功能需求、编辑边界、用户故事 |
| [系统架构](docs/03-architecture.md) | 桌面技术选型、模块职责、运行依赖 |
| [Harness 工作流](docs/04-harness-workflow.md) | 任务状态、恢复、重试、预算、缓存 |
| [数据模型](docs/05-data-model.md) | 统一模型、坐标、版本、磁盘与数据库 |
| [PPTX 导出](docs/06-pptx-export.md) | 可编辑定义、映射、字体和降级规则 |
| [接口设计](docs/07-interfaces.md) | Go 与前端、模型供应商、事件和错误 |
| [目录结构](docs/08-directory-layout.md) | 已建骨架、目标布局、职责边界 |
| [阶段计划](docs/09-roadmap.md) | 技术验证、MVP、后续版本与依赖 |
| [开发任务](docs/10-task-backlog.md) | 可领取、可验收的开发任务清单 |
| [验收与风险](docs/11-acceptance-and-risks.md) | 质量验收、兼容矩阵和风险处理 |
| [SlidePoise 与性能](docs/12-slidepoise-and-performance.md) | 参考技能分析、质量基线和提速实验 |
| [技术决策](docs/13-decisions.md) | 已知约束、建议决策、替代方案 |
| [研究依据](docs/14-references.md) | 官方文档、本地技能和用户流程图 |
| [需求对齐补充](docs/15-confirmed-requirements.md) | 模块 Skills、OpenAI 风格配置、模板分析、吸附与标注编辑 |

机器可读草案：[Deck Scene Schema](schemas/deck.schema.json)；不依赖外部素材的三页示例：[minimal.deck.json](examples/decks/minimal.deck.json)。这两个文件描述拟议契约，不代表已经存在渲染器。

## 下一步

先完成 [P0 技术验证](docs/09-roadmap.md)，通过三页“HTML 预览 → 原生对象 PPTX → 本地保存 → Office 实测”的闭环后，再建设完整编辑器和 AI 生成链路。当前没有可执行的安装、启动或构建命令。

可用 Python 标准库运行文档检查：

```powershell
python scripts/check_project_docs.py
```

检查范围：本地文档链接、Schema 内部引用、JSON 解析与三页示例的必要字段/几何/数据一致性。它不替代完整 JSON Schema 标准验证器，也不验证应用、视觉效果或真实 PPTX。
