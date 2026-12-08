# 接口与应用协议草案

以下为应用级设计，不是已生成的 Wails 绑定/API。具体语言类型与精确绑定方法在 P0 后落地；核心用例不依赖桌面框架。首版不开放局域网 HTTP 服务。

## 1. 应用命令

| 用例/拟议接口 | 关键输入 | 返回 |
| --- | --- | --- |
| Project.Create / Open / Copy | 名称、由保存选择器批准的目录句柄 | projectId、格式版本、状态 |
| Project.GetSnapshot | projectId、revision? | Deck 快照、能力和保存状态 |
| Source.Import | projectId、批准的文件句柄 | sourceId、解析状态 |
| Session.Create / SendMessage | projectId、sessionId、文本、选中范围 | messageId、runId? |
| Outline.Update | projectId、baseRevision、内容与页序 | 新修订或冲突 |
| Scene.ApplyCommands | projectId、baseRevision、命令数组 | 新修订、受影响页 ID |
| Scene.RestoreRevision | projectId、revision | 新修订，历史不被改写 |
| Run.Start | projectId、workflow、scope、配置/预算引用 | runId |
| Run.Get / Cancel / Resume | runId、恢复策略? | 最新状态 |
| Run.RetryStep | runId、stepId、未知结果确认策略? | attemptId |
| Provider.GetCapabilities / Test | providerId、配置引用 | 能力、连接状态与诊断 |
| Provider.SaveConfig | 端点、模型、密钥写入请求 | 脱敏配置；不回传原密钥 |
| Skill.List / Resolve | module、skillId、version? | 技能元信息、契约、允许工具与版本摘要 |
| Template.Analyze / SaveVersion | 来源句柄、选择页 / 模板候选、基础版本 | runId / templateId 与新版本 |
| Template.List / Get / Apply | 模板版本、内容、目标项目修订 | 预览/模板 / 新实例候选 |
| Annotation.Create / Update / Delete | 页面、基础修订、逻辑几何、节点和文字 | 标注版本或冲突 |
| Edit.Propose | 文字、选中节点、标注 ID、基础修订 | 运行 ID、候选领域命令和差异 |
| Asset.Import / Resolve | 文件句柄 / assetId | 元数据 / 受限素材句柄 |
| Export.Preflight / Start | projectId、revision、格式、严格策略 | 诊断 / exportId |
| Export.BeginUpload / WriteChunk / Finish | exportId、序号、数据、摘要 | 已接收状态 / 落盘结果 |
| Event.ReadSince | projectId、afterSequence | 有序持久事件 |

## 2. 编辑命令与模型补丁

MVP 使用领域命令，而不是允许任意 JSON 指针修改数据库。允许列表包括：`SetText`、`SetNodeStyle`、`MoveNode`、`ResizeNode`、`ReorderNodes`、`ReplaceAsset`、`SetTableCells`、`SetChartData`、`InsertSlide`、`RemoveSlide`、`ReorderSlides`、`UpdateTheme`。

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
