# 接口与应用协议草案

以下为应用级设计，不是已生成的 Wails 绑定/API。具体语言类型与精确绑定方法在 P0 后落地；核心用例不依赖桌面框架。首版不开放局域网 HTTP 服务。

## 1. 应用命令

| 用例/拟议接口 | 关键输入 | 返回 |
| --- | --- | --- |
| Project.Create / Open / Copy | 名称、由保存选择器批准的目录句柄 | projectId、格式版本、状态 |
| Project.GetSnapshot | projectId、revision? | Deck 快照、能力和保存状态 |
| Project.Delete | projectId、deleteFiles? | filesDeleted、warning? |
| Source.Import | projectId、批准的文件句柄 | sourceId、解析状态 |
| Import.Start（已实现） | filename、data、pages?、title?、directory? | 新建 project 与本地 task |
| Session.Create / SendMessage | projectId、sessionId、文本、选中范围 | messageId、runId? |
| Outline.Update | projectId、baseRevision、内容与页序 | 新修订或冲突 |
| Scene.ApplyCommands | projectId、baseRevision、命令数组 | 新修订、受影响页 ID |
| Scene.RestoreRevision | projectId、revision | 新修订，历史不被改写 |
| Run.Start | projectId、workflow、scope、配置/预算引用 | runId |
| Run.Get / Cancel / Resume | runId、恢复策略? | 最新状态 |
| Run.List | projectId（必填） | 仅本项目的任务 |
| Run.RetryStep | runId、stepId、未知结果确认策略? | attemptId |
| Provider.GetCapabilities / Test | providerId、配置引用 | 能力、连接状态与诊断 |
| Provider.SaveConfig | 端点、模型、密钥写入请求 | 脱敏配置；不回传原密钥 |
| Skill.List / Get | 无参数 / id | 元信息列表 / 完整提示词、内置原文与摘要 |
| Skill.Save / Reset | id、instructions、expectedDigest / id、expectedDigest | 已保存详情或基础摘要冲突 |
| Template.Analyze / SaveVersion | 来源句柄、选择页 / 模板候选、基础版本 | runId / templateId 与新版本 |
| Template.List / Get / Apply | 模板版本、内容、目标项目修订 | 预览/模板 / 新实例候选 |
| Annotation.Create / Update / Delete | 页面、基础修订、逻辑几何、节点和文字 | 标注版本或冲突 |
| Edit.Propose | 文字、选中节点、标注 ID、基础修订 | 运行 ID、候选领域命令和差异 |
| Asset.Import / Resolve | 文件句柄 / assetId | 元数据 / 受限素材句柄 |
| Export.Preflight / Start | projectId、revision、格式、严格策略 | 诊断 / exportId |
| Export.BeginUpload / WriteChunk / Finish | exportId、序号、数据、摘要 | 已接收状态 / 落盘结果 |
| Event.ReadSince | projectId、afterSequence | 有序持久事件 |

2026-12-09 技能列表补充：`Skill.List` 为每项返回 `description`（中文用途简介）和 `builtin`（是否随应用内置），来源标记由加载器确定。现有版本、工具和摘要字段继续用于运行追踪；技能卡片仅展示名称、简介与内置标记。此变更不修改 Deck Scene 契约，也不增加用户插件安装接口。

2026-12-09 技能运行时合同补充：加载器启动时校验每项技能的元信息、输入/输出 Schema 引用、所需能力和允许工具，并编译引用的 JSON Schema；同时校验 SKILL.md 头信息与清单的 ID/名称/版本一致。每个步骤保存技能 ID、版本、摘要引用和内容 SHA-256。此阶段已在请求计数和费用预留前执行能力与工具授权，尚未把业务输入/输出送入严格契约校验；实际执行边界见以下2026-12-11补充。

### 2026-12-11 已实现：步骤契约与截图质检

- 11个运行时技能分别引用 skillpacks 内独立的0.2.0输入/输出 Schema。Registry 只解析内置登记资源，复用权威 Scene Schema，拒绝外部文件和网络引用。新增 contractDigest 绑定元信息及依赖 Schema 的内容；提示词 digest 与 expectedDigest 继续独立工作，Scene 保持0.3.0。
- 现有大纲、生图、重建、AI编辑、动画、模板分析及新增质检路径使用 StepWithContract。输入在请求计数前验证，已计费响应在保存成功检查点前验证；失败保留响应证据和真实计数。恢复时重新验证成功输出，输入、工具、提示词或契约绑定变化会拒绝旧检查点。未接入的制作辅助、模板应用和导出技能仍不能仅因 Schema 存在算作已执行。
- [截图质检请求契约0.1.0](../schemas/presentation-review.schema.json)独立于 Scene。Review.Stage 接收 projectId、baseRevision、slideId、纯PNG base64的data及sha256，完整解码PNG，检查8MiB上限、画布尺寸和摘要。本地不可变素材及内部capture记录绑定页面、修订、Scene摘要和截图摘要；暂存不增加Scene修订。
- Run.Start 的 kind=review 接收[输入示例](../examples/presentation-review/run.input.json)所示的 baseRevision、可选prompt、review.screenshots及review.providerRevision；首版只接受当前页1张已暂存截图。示例全零摘要是虚构占位，实际必须使用Stage返回值。providerRevision使用确认窗口展示的视觉连接版本；创建任务时再次比较，配置变化须重新确认。后端重新验证截图绑定并冻结视觉服务配置；任务输入不持久保存base64。界面先展示服务名称、地址、模型和发送内容，点击“开始质检”后才启动。发送的场景内容排除隐藏备注、素材本地路径与来源引用。
- presentation-review 的 AnalyzeImage 每轮最多调用一次，结果保存摘要及具体问题（severity、code、message、nodeIds、suggestion），引用节点限于该页。复用原Harness预算、取消、结果未知确认和手动重试。无自动修复或隐式改页；Run.Apply 对质检返回 RUN_NOT_APPLICABLE。
- Run.Preview 对质检返回 report、currentRevision和stale，报告固定基础修订及截图身份；当前修订或页面变化后标记过期。HTML状态为ai-reviewed，原生PPTX实图及Office编辑始终unchecked。没有发现问题也不等于人工视觉验收通过。

### 2026-12-11 已实现：技能提示词编辑

请求采用[技能提示词契约0.1.0](../schemas/skill-prompt.schema.json)，独立于 Scene 和运行时技能输入/输出合同。

- `Skill.List` 继续省略完整提示词，增加可选 `customized` 来源状态；卡片可点击。
- `Skill.Get` 接收 `{id}`，返回技能元信息、当前完整 `instructions`、应用内置 `originalInstructions`、当前内容 `digest` 和 `customized`。[查看示例](../examples/skill-prompts/get.request.json)。
- `Skill.Save` 接收 `{id,instructions,expectedDigest}`。完整内容须非空白，UTF-8 字节数不超过256 KiB；精确保留提交的换行与文字。保存前比较基础摘要，返回 `SKILL_PROMPT_CONFLICT` 时不覆盖较新内容。[保存示例](../examples/skill-prompts/save.request.json)中的全零摘要为虚构值，实际须使用 Get 返回的 digest。
- `Skill.Reset` 接收 `{id,expectedDigest}`，经同一冲突检查后删除本机覆盖，返回内置原文与原始摘要；即时持久生效。[还原示例](../examples/skill-prompts/reset.request.json)也须替换基础摘要。
- 保存/还原先提交本机 settings 表，再更新内存；持久化失败保持已保存提示词，编辑框保留草稿。应用启动从各技能独立的设置记录加载覆盖。内置原文来自编译进应用的技能包，权限、工具、ID与版本仍使用经过验证的清单；文字中的类似元信息内容只是提示词。
- `Skills.Prompt` 在同一次读取中绑定有效正文与摘要。后续模型请求使用保存后的正文，步骤保留摘要且省略全文；提示词变化使已有步骤输入绑定变化，旧检查点继续拒绝复用。保存与还原不发起模型调用。

输入 Schema 使用完整 JSON Schema 标准验证，其他业务错误包括 `SKILL_NOT_FOUND`、`SKILL_PROMPT_EMPTY`、`SKILL_PROMPT_TOO_LARGE` 与 `SKILL_PROMPT_SAVE_FAILED`。

### 2026-12-11 已实现：已有 PPTX 原稿导入

- `Import.Start` 使用独立[请求契约0.1.0](../schemas/pptx-import.schema.json)，拒绝未知字段。`filename` 为 `.pptx`，`data` 为原文件的纯 base64，文件最多64MiB；`pages` 省略或空数组为全部页，否则为1起始、唯一有效页码，按源页序处理，最多500页。`title` 可省略，`directory` 沿用 Project.Create 的目录规则。[请求示例](../examples/pptx-import/start.request.json)的 data 只有 ZIP 签名占位，实际调用必须替换为完整有效文件；应用另做包、关系和选页检查。
- 输入预检后创建空白修订1项目，原稿保存到 `sources/sha256/<digest>.pptx`，以 `source` 记录绑定摘要。返回 `{project,task}`，任务 kind=`import-pptx`、local=true，输入只持久保存来源引用、摘要、导入器版本、选页和基础快照。逐页 `import.page.<源页码>` 与最终 `import.validate` 是本地步骤；请求数、生图数、估算费用均为0，支持取消及检查点恢复。暂存失败可能留下空项目，错误中明确说明；不会改写上传的原文件。
- `Run.Preview({id})` 返回 `{deck,importReport,currentRevision,conflict}`。报告含源文件名/摘要、总页数/选页、源对象映射、对象计数及逐项 `issues`（源页、部件、对象、code、kind、message、可提取文字）。kind为simplified/unsupported时 requiresConsent=true，HTML/原生视觉及Office状态初始为not_checked。
- `Run.Apply({id,allowLossy})` 对有损候选要求显式 `allowLossy:true`；未确认返回 `IMPORT_LOSS_CONFIRMATION_REQUIRED`。应用前重查原稿/素材摘要；基础修订变化返回 `REVISION_CONFLICT`。Scene与 `pptx-import` 报告在同一事务保存为可撤销的新修订。Scene 保持0.3.0；导入后沿用人工/AI命令、候选和撤销。
- `Export.Preflight` 增加持久化 `importReports` 与导入限制提示；`Export.Begin` 固定报告，`Export.Finish` 将其写入输出报告。禁止导出到项目 `sources` 目录。导出仍从Scene重建所有页面，保留原稿副本不表示未修改对象能无损往返。

文件格式、损坏包、缺页、超限、缺失来源/素材和输入变化分别返回 `IMPORT_FORMAT`、`PPTX_INVALID`、`PPTX_PAGE_INVALID`、相应限额错误、`IMPORT_SOURCE_MISSING`/`IMPORT_ASSET_MISSING` 与检查点输入变化错误。基础导入不安装Office或调用模型；外链不访问，惰性附件只诊断，宏/ActiveX拒绝。模板读取器原有外链/嵌入附件拒绝策略继续独立保留。

## 2. 编辑命令与模型补丁

### 2026-12-10 已实现：框选与组合

`Scene.Apply` 的统一命令新增 `GroupNodes {slideId,groupId,nodeIds}` 和 `UngroupNodes {slideId,groupId}`。前者至少两个节点，选中已有组合时必须含其全部成员，合并成单层组；后者只解除关系，保留节点坐标、文案和层级。两者检查 baseRevision，一批命令只保存一次、撤销一次。对象范围 AI 不允许这两类整组命令，避免通过图层重排越过授权节点；已有编辑命令仍可修改指定节点，删除时同步清理组引用。

框选和选区预览只在前端暂存，不写修订；移动使用 MoveNode 批次，多选缩放使用 ReplaceNode 批次并同步字体、线宽及表格列宽。Scene 因新增持久组合字段升至0.3.0，详见[数据模型](05-data-model.md)。

### 2026-12-09 已实现：项目文件夹设置

- `Settings.Get`：无输入，返回 `{projectsDirectory}`，为当前默认项目文件夹的绝对路径；未设置时使用应用数据目录下的 `projects`。
- `Settings.Save`：输入 `{projectsDirectory}`。要求完整绝对路径，创建缺少的目录并检查临时文件写入/清理成功后持久保存；失败不替换旧设置。此配置与模型密钥分开，返回值不含密钥。
- `Project.Create`：`directory` 为空时在默认项目文件夹下按项目 ID 创建独立子目录；显式目录直接作为本次项目目录，不修改默认设置。移除 `lesson-fixture` 产品创建模式，非空 `mode` 返回 `INVALID_INPUT`。已有项目路径与修订不变。
- `Project.PickDirectory`：桌面版使用原生目录选择器，返回 `{directory}`；取消时路径为空，前端保留当前输入。浏览器开发版输入完整路径。

此变更不修改 Deck Scene 或素材处理 Schema。

### 2026-12-09 已实现：项目内任务与删除

- `Run.List` 必须传 `{projectId}` 并验证项目存在；缺少项目返回 `PROJECT_REQUIRED`，不再通过应用桥获取全局列表。任务仍保存在本机 Harness 数据库，界面按项目呈现。`Run.Resume` 复核项目仍在列表且可打开。
- `Project.Delete` 输入 `{projectId,deleteFiles}`。deleteFiles缺省/false仅删除最近项目记录并释放本进程句柄；源文件与任务保留，重新打开原目录恢复。true清除项目数据库（含历史、标注等记录）、内容寻址图片，以及该项目全部任务和事件；已导出文件和未识别文件保留。只接受已登记项目ID，删除目标由后端查出，不接收任意路径。
- 删除与前台项目操作互斥，并锁定 Harness 启动/恢复；存在实际执行或排队 worker 返回 `PROJECT_BUSY`，不依赖最多100条列表或已写出的终态判断。有效导出会话也返回 `PROJECT_BUSY`。后台其他项目不受删除范围影响。
- 删除前校验目录真实路径、项目身份及普通文件；拒绝路径链接/磁盘根目录或被替换的项目。关闭数据库后把源文件移动到相邻临时目录，移动/目录事务失败则恢复文件并回滚任务与项目记录。成功提交后清理临时文件；清理失败返回 warning及保留路径，filesDeleted=false，界面显示该结果。进程在暂存与提交之间崩溃时尚无自动恢复机制，需要依据暂存目录恢复，不能宣称覆盖任意断电场景。
- 成功返回 `{filesDeleted:true}` 或 `{filesDeleted:false}`（仅移除记录）；清理异常附warning。不修改 Scene 或其他 JSON Schema。

### 2026-12-09 已实现：当前页上传与提示词参考图

输入使用[参考图契约0.1.0](../schemas/reference-image.schema.json)；参考图功能未改变 Scene，当前 Scene 版本因后续组合功能升至0.3.0。

- `Reference.Import` 输入 `{projectId,baseRevision,slideId,filename,data}`，data 为 PNG/JPEG 的 base64；[上传示例](../examples/reference-image/upload.request.json)。校验目标页、基础修订、格式、32MiB文件上限和3200万像素上限（每边不超过16384），先落盘不可变素材，再通过统一页面命令绑定 referenceImageAssetId、清除旧 referenceRegion。素材登记与绑定在同一修订中提交，返回新 Deck，支持一次撤销；失败不部分修改 Scene。
- `Run.Start(kind=reference)` 的 input 为 `{baseRevision,slideId,prompt}`；[生成示例](../examples/reference-image/generate.input.json)。只冻结并验证 image 连接及 visual-design 技能，发送用户提示词和目标画布尺寸。界面预算为 maxRequests=1、maxImages=1，使用现有计数、取消、检查点和未知结果恢复规则。
- 生成图片先暂存为任务候选，`Run.Preview` 返回含参考图的候选 Deck 与当前修订/冲突状态；`Run.Apply` 经基础修订检查后一次提交、一次撤销。候选只绑定目标页参考图，原生节点保持原内容；不调用文本/视觉连接，不隐式执行图片重建。更换参考图复用同一流程。

参考图对照标签兼容手动上传，不把上传图片标记成 AI 生图产物。实际图片生成质量与 Office 编辑另行验收。

### 2026-12-09 已实现：本地素材处理接口

Asset.PrepareReferences 和 Asset.CropSheet 共用[0.1.0 请求 Schema](../schemas/asset-recovery.schema.json)，[示例](../examples/asset-recovery/crop-sheet.request.json)不包含真实项目或素材。输入含 projectId、baseRevision、assetId、sha256、sheetSizePx，以及有序 regions；每个区域含唯一 key 和 boxPx=[左,上,宽,高]，单位为实际源图像素。右侧和下侧边界不包含在范围内。不同于开发助手裁切脚本的 [左,上,右,下]，两种格式不能直接混用。

- PrepareReferences 最多4个区域，保持顺序，超限图片等比缩小至每张40,000像素以内，不放大小图。输出为项目内暂存素材及来源清单，不写 Scene 修订，不调用或上传给模型。
- CropSheet 最多16个互不重叠区域，保留原尺寸和 alpha，以一个基础修订检查的可撤销操作登记到 Deck.assets。插入页面是另外一次可撤销命令。不识别主体、去字、去背景或自动判定视觉质量。
- 两者均校验真实尺寸、文件摘要、整数坐标、范围与解码像素总量（最多3200万）。完整批次先校验及编码，再保存不可变文件；落盘或提交失败时不部分修改 Scene。可能保留未引用的暂存文件和 derived-assets 清单，清单不代表 Scene 提交成功。
- 返回 id、mode、baseRevision、assets、reviewStatus=unchecked；每项保存 key、源图ID/摘要/尺寸、boxPx 和输出素材摘要。CropSheet 成功另返回新 Deck。清单可通过 Record.List(kind=derived-assets) 查询。

Run.Start(kind=reconstruct) 接收[重建输入契约0.1.0](../schemas/reconstruction-input.schema.json)，[示例](../examples/asset-recovery/reconstruct.input.json)只含虚构素材标识。recoveredAssets 最多16个、须已存在冻结 Scene，且不能重复或包含原始参考图。新增显式布尔 sendRecoveredImages：缺省/false 保持旧任务只传独立素材元信息；true 按原始图、recoveredAssets 顺序发送完整 PNG/JPEG 像素，每张前附序号、assetId、SHA-256、尺寸和 MIME。界面提供发送开关、目标服务和图片数说明。

多图发送要求当前连接分别通过 vision 和 multi-image。Provider.Test(kind=multi-image) 使用两张本地随机色块图并核对有序 JSON 答案，只证明此次两张图测试，不推断16张服务容量。测试期间配置变化时，迟到结果不能写入新配置；保存连接后能力状态仍全部失效。两种文本协议均实现多图序列化，不自动重试为单图。

应用输入上限为原图加最多16张独立素材、原始图片数据合计32MiB、单张3200万像素且每边不超过16384像素；这是本地保护值，服务自身限制需另行确认。启动前验证、执行前复核被冻结素材摘要及尺寸，拒绝未经授权引用、远程URL/非PNG-JPEG数据和超限输入。步骤证据记录有序 visualInputs 摘要，任务输入与输入清单不嵌入 base64。未发送的独立素材不出现在 visualInputs 中。

输出 image 节点仅能引用原始参考图或显式批准的独立素材，其他项目素材亦拒绝。独立裁片可使用完整 crop，原参考图的大面积截图限制保持有效。候选仍经 Schema、内容、基础修订和原有预算/检查点通道处理；输入图片不增加生图计数，但会产生视觉服务用量。任务仍最多3次请求、0次生图；未知远端结果不自动重试。图片传输测试不证明视觉质量，reviewStatus 保持 unchecked。该功能不新增 Scene 字段，当前版本另见动画契约。

### 2026-12-09 已实现：动画命令与专项 AI

`Scene.Apply` 新增 `SetSlideAnimations {slideId,animations}`、`SetNodeAnimations {slideId,nodeId,animations}` 和 `SetSlideTransition {slideId,transition}`。空列表清除效果，transition=null清除页面切换。字段及枚举见[Scene 0.2.0](../schemas/deck.schema.json)与[动画设计](23-animation-design.md)。对象范围只允许 SetNodeAnimations 且每项目标等于命令 nodeId；整页列表和切换需要页面范围。所有命令带 baseRevision，整批提交一次修订，可撤销。

`Run.Start(kind=edit)` 的 input 增加可选 `animationOnly`，缺省为false。true只接受上述三类命令，后端拒绝内容、位置和样式修改；界面请求数上限3、生图上限0。复用 annotated-editing 0.2.0、持久检查点、取消/恢复、Run.Preview、候选动画播放与 Run.Apply；基础修订变化时拒绝应用。效果设计不发送图片给模型；内容与提示词发送前展示文本连接。

MVP 使用领域命令，而不是允许任意 JSON 指针修改数据库。允许列表包括：`SetText`、`SetNodeStyle`、`MoveNode`、`ResizeNode`、`ReorderNodes`、`ReplaceAsset`、`SetTableCells`、`SetChartData`、`InsertSlide`、`RemoveSlide`、`ReorderSlides`、`UpdateTheme` 及上述动画命令。

AI 和人工编辑使用相同入口。提交前检查项目、页面、节点、字段范围、基础版本、内容义务和能力；所有命令在同一事务内成功或全部拒绝。

```json
{
  "projectId": "project-demo",
  "baseRevision": 12,
  "origin": "ai",
  "commands": [
    {
      "type": "SetText",
      "slideId": "s01",
      "nodeId": "s01-title",
      "text": "从想法到可编辑演示文稿"
    }
  ]
}
```

模型不能自行提升 `origin` 的可信等级；后端根据调用通道标记。预览补丁不提交数据库；用户确认或自动执行策略允许后才应用。

## 3. 事件

事件包含 `projectId`、单调 `sequence`、`eventId`、`timestamp`、`type`、关联 ID 与 `payload`。前端断开后按序重放；客户端按 eventId 去重，不假设事件只投递一次。事件不能包含密钥或未脱敏请求头。

主要事件：`run.started`、`step.started`、`step.progress`、`step.completed`、`step.failed`、`run.waiting_user`、`budget.updated`、`slide.revision_committed`、`export.completed`。

进度报告实际完成的步骤/页面，不给无法预测的外部生成任务虚构精确百分比。可展示“已完成 3/10 页，2 页生成中”。

## 4. Provider 能力接口

LLM/视觉和生图均采用 OpenAI 风格连接配置：baseURL、后端密钥引用、model、apiMode、参数、超时与并发。可共用或分开连接；文本协议与图片协议分别适配。URL 拼接保留自定义路径前缀，防止重复 v1；具体请求在集成时验证，不能仅凭“兼容”标签推定能力。

统一能力：`GenerateText`、`GenerateStructured`、`AnalyzeImage`、`GenerateImage`、`EditImage`、`PollJob`、`CancelJob`。每个供应商只实现真实支持的子集。结构化输出即使由 API 约束，也必须经过本地 Schema 和语义校验。

能力描述包含图片输入、结构化输出、异步作业、请求幂等、取消、尺寸集合、并发限制与 usage 来源。不要通过模型名字符串猜测能力。

统一结果保留 providerRequestId、模型、内容/素材引用、usage、耗时和原始响应的脱敏工件引用。Image API 的尺寸、质量、透明背景和编辑端点分别映射，不强迫所有服务接受同一参数。

## 5. 错误契约

错误结构：`code`、`message`、`retryable`、`requestId?`、`details`、`nextAction?`。

| code | 含义/处理 |
| --- | --- |
| REVISION_CONFLICT | 返回当前修订和候选差异，禁止覆盖 |
| SCHEMA_INVALID / CONTENT_MISSING | 返回字段/内容义务，有限修复 |
| PROVIDER_AUTH / PROVIDER_RATE_LIMIT | 修改配置 / 按供应商策略退避 |
| PROVIDER_OUTCOME_UNKNOWN | 保留请求记录，查询或显式选择重试 |
| BUDGET_EXCEEDED | 等待用户调整预算或终止 |
| CAPABILITY_UNAVAILABLE | 展示缺失的视觉/渲染/导入能力 |
| ASSET_MISSING / FONT_SUBSTITUTED | 阻止关键缺失 / 显示排版影响 |
| EXPORT_UNSUPPORTED | 返回具体节点和可选降级方式 |
| PROJECT_LOCKED / DISK_FULL / FILE_IN_USE | 显示当前条件和可执行处理 |

## 6. 导出通道约束

`exportId` 绑定固定输入修订、预期格式、最大字节数和后端管理的临时文件。`WriteChunk` 校验连续序号、重复片段的一致性及总量；`Finish` 校验完整摘要后才进入落盘步骤。桥接编码与片段大小由 P0 实测，不能假设可直接传任意大 ArrayBuffer。

过期/取消作业不接收新片段。前端不能提交任意目标路径，也不能借素材路径绕过用户选择的导出位置。

## 7. 标注与模板接口约束

标注几何以页面逻辑坐标传递，关联页面/节点、baseRevision 和截图摘要。Edit.Propose 读取相应修订后生成候选，只有 Scene.ApplyCommands 才能提交修改；标注本身不直接变成页面对象。临时吸附由前端计算，拖拽结束提交一次命令。

模板分析接收批准的来源句柄和页选择，产出可修订候选，不直接覆盖模板。SaveVersion 保存来源与分析版本；Apply 绑定模板版本并产生 Scene 候选。旧 .ppt 缺少转换适配器时返回 CAPABILITY_UNAVAILABLE。
