# AI PPT Agent

一个以 Go 为后端、HTML 为编辑界面的跨平台桌面 AI 演示文稿创作平台。平台通过可恢复、可观察的 Harness 编排 LLM、视觉理解和图片生成 API，将用户想法与资料转化为设计参考图、可编辑网页幻灯片和本地 PPTX。

**当前状态（2026-12-09）：已有可运行 Windows 开发版，包含项目/设置、持久 Harness、多模块 Skills、逐页生图重建、可视化编辑、对话/标注修改、动画设计与逐步演示、基础模板分析复用、HTML/PPTX 导出。真实 AI 与 Office 验收进行中；已实现不等于全部验收通过。启动、使用、预算和检查说明见 [运行与验收](docs/19-running-and-testing.md)。**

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
    F --> P[动画设计 / 网页演示]
    P -.后续阶段.-> K[PDF / 图片 / 视频]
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
| 前端 | HTML/CSS + TypeScript；当前原生 TypeScript 模块与 esbuild | 已实现，见运行说明 |
| 页面模型 | JSON Schema 约束的 Deck Scene | 核心架构决策 |
| PPTX 导出 | 浏览器侧 PptxGenJS 适配层，Go 负责安全落盘 | 待 P0 验证 WebView/Worker/中文排版 |
| 存储 | 项目内 SQLite + 内容寻址素材目录 | 已实现，持续验证恢复与安全保存 |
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
| [App 界面设计](docs/16-app-ui-design.md) | 12 个页面的信息架构、布局、控件、流程与异常状态 |
| [编辑器交互规范](docs/17-editor-interactions.md) | 选择、坐标、吸附、标注、AI 差异、快捷键与界面验收 |
| [运行与验收](docs/19-running-and-testing.md) | 构建、操作流程、可选预算、离线与真实验证 |
| [App 界面设计图](docs/18-ui-visual-design.md) | gpt-image 生成的编辑器与项目首页、提示词和落地修正 |
| [PPT 画面精美程度分级](docs/19-ppt-grading-rules.md) | 五档案例分析、视觉判定规则与后续生成选项草案 |
| [单页图片还原 HTML 实测](docs/21-image-html-reconstruction-test.md) | 真实模型、原图/HTML 对照、还原缺口与提示词修订；独立于 PPTX |
| [多素材卡恢复验证](docs/22-asset-sheet-recovery-test.md) | 被遮挡或污染的局部素材参考重建、素材卡、本地裁切与技能更新 |
| [动画设计与实现](docs/23-animation-design.md) | 对象效果、触发顺序、预览/演示、原生 PPTX 动画与验证边界 |
| [oh-my-ppt 与 Skills 设计参考](docs/20-skill-design-reference.md) | 固定源码对照、技能/风格/版式分工、设计规范与实施建议；尚未改造运行时 |

界面预览：[离线可点击线框稿](docs/ui/app-wireframes.html)。用浏览器打开即可切换首页、新建、大纲、生成、编辑器、模板、任务、设置、导出与差异等页面；无需安装依赖。原型只演示导航、面板和部分状态，不连接 API、不保存项目、不生成 PPTX。

高保真视觉参考：[主编辑器](docs/assets/ui/ui05-editor-gpt-image-v1.png)、[项目首页](docs/assets/ui/ui01-projects-gpt-image-v1.png)。两张由 gpt-image 生成，属于设计草案；交互和准确状态以界面文档为准。

机器可读草案：[Deck Scene Schema](schemas/deck.schema.json)；不依赖外部素材的三页示例：[minimal.deck.json](examples/decks/minimal.deck.json)。契约由 Go Schema 校验器约束，HTML/PPTX 适配器已实现；示例不是完整功能验收。

## 下一步

2026-12-09 任务入口移入各 PPT 项目，只显示当前项目的运行记录并支持返回编辑；首页项目卡片新增删除，可仅移除列表记录或同时删除源数据与任务，保留导出和其他文件。运行中任务及导出会话会阻止删除，详见[运行与验收](docs/19-running-and-testing.md)。

2026-12-09 移除首页测试样稿入口，并增加“设置 → 项目文件夹”：可保存默认目录，新项目创建独立子目录，也可在新建时单独指定位置。已有项目保留原路径。

2026-12-09 增加编辑器“局部素材”和“图片重建”：本地裁切、参考图预处理、独立素材登记、显式图片发送授权与多图视觉输入已接入，并新增独立多图能力检测。素材卡参考生图、自动净化及真实高保真验收仍未完成，详见[操作与验证边界](docs/19-running-and-testing.md)。

2026-12-09 无参考图的页面可从“添加参考图”手动上传，或输入提示词生成参考图；已有图可更换并与页面对照。生成结果先在任务中预览再使用，绑定支持撤销与版本冲突检查，图片重建单独操作。

2026-12-09 编辑器新增“动画”：选择对象后添加淡入、四向擦入、旋转、淡出或四向擦出，设置触发顺序、时长和延迟，也可按阅读顺序编排或让 AI 生成候选。网页预览与便携 HTML 逐步播放；PPTX 输出原生 timing，实际 PowerPoint 放映仍待验证。设计先行记录见[动画设计](docs/23-animation-design.md)。

按照 [运行与验收](docs/19-running-and-testing.md) 构建桌面版或启动隔离开发服务。完整测试结果以逐项证据为准，后续继续落实 [阶段计划](docs/09-roadmap.md) 的验收缺口。

可用 Python 标准库运行文档检查：

```powershell
python scripts/check_project_docs.py
```

检查范围：本地文档链接、Schema 内部引用、JSON 解析与三页示例的必要字段/几何/数据一致性。它不替代完整 JSON Schema 标准验证器，也不验证应用、视觉效果或真实 PPTX。
