# 目录结构与职责

> 实现进展（2026-12-09）：已进入可运行 Windows 开发版与真实验收阶段。原文中的“尚未实现/未来任务”是设计时状态；当前构建、模块能力及测试边界见 [运行与验收](19-running-and-testing.md)。任务未勾选不能推断完全没有源码，也不能仅因源码存在改为验收通过。

## 1. 当前实际内容

当前有 README、协作约定、docs 文档集、docs/ui/app-wireframes.html 离线界面线框稿、schemas/deck.schema.json、examples/decks/minimal.deck.json 和模块空目录。既有 `.agents/skills/blue-cyan-conference` 保留原样，可在授权和许可明确后作为测试案例来源。

下方是目标结构：主体目录已经建立，标注为“后续新增”的目录和后续代码/配置文件尚不存在。不要因为出现文件名就认为能运行构建命令。

## 2. 目标源码结构

```text
AI-PPT-Agent/
├── README.md
├── AGENTS.md
├── .gitignore
├── .agents/                    # 现有项目技能，不等于产品运行依赖
├── cmd/desktop/                # 桌面进程入口；后续 main.go
├── internal/
│   ├── desktop/                # Wails 绑定、窗口与文件选择器
│   ├── application/            # 项目、编辑、运行、导出用例
│   ├── domain/                 # Deck、Node、主题、修订与规则
│   ├── harness/                # 执行器、DAG、检查点、预算、缓存
│   ├── skills/                 # 模块技能注册、契约、版本与按需加载
│   ├── templates/              # 样式、版式、槽位、模板版本和实例化
│   ├── providers/
│   │   ├── llm/                # 文本与视觉适配器
│   │   └── image/              # 生图、编辑、异步任务适配器
│   ├── tools/                  # 受约束工具与能力注册
│   ├── storage/                # SQLite、素材、迁移、锁、备份
│   ├── exports/                # 导出预检、快照、报告和落盘
│   └── imports/                # 文档/PPTX 读取适配器
├── frontend/
│   ├── src/
│   │   ├── app/                # 窗口与路由
│   │   ├── features/
│   │   │   ├── projects/
│   │   │   ├── outline/
│   │   │   ├── editor/
│   │   │   │   ├── snapping/   # 辅助线、吸附、等距与坐标转换
│   │   │   │   └── annotations/ # 标注叠加、节点绑定和 AI 编辑上下文
│   │   │   ├── templates/      # 上传、分析候选、模板库与预览
│   │   │   ├── conversation/
│   │   │   ├── runs/
│   │   │   ├── settings/
│   │   │   ├── exports/        # 后续新增：导出配置、预检与报告界面
│   │   │   ├── history/        # 后续新增：版本恢复与 AI 候选差异
│   │   │   └── presentation/   # 后续新增：只读演示与翻页
│   │   ├── scene/              # 生成类型、补丁、能力矩阵
│   │   ├── renderer/           # 隔离的 HTML 渲染
│   │   ├── export-pptx/        # Scene→原生对象编译器与 Worker
│   │   ├── bridge/             # 应用协议适配
│   │   └── components/
│   └── public/                 # 应用静态资源，不存用户私密素材
├── schemas/
│   └── deck.schema.json
├── examples/decks/
│   └── minimal.deck.json
├── prompts/                    # 后续带版本的规划/生图/重建/编辑提示词
├── skillpacks/                 # 产品运行时技能；各包后续含 SKILL.md/元信息/契约
│   ├── requirement-analysis/
│   ├── outline-content/
│   ├── template-analysis/
│   ├── template-application/
│   ├── visual-design/
│   ├── scene-reconstruction/
│   ├── layout-assistance/
│   ├── annotated-editing/
│   ├── animation-design/
│   ├── presentation-review/
│   └── export-delivery/
├── resources/                  # 后续字体清单、合法示例素材与模板
├── adapters/slidepoise/         # 可选集成；不复制全局技能
├── tests/
│   ├── fixtures/               # 后续许可清晰的中英混排与复杂页面样本
│   ├── contract/               # Schema、Provider、编辑与事件契约
│   └── e2e/                    # 桌面操作与导出闭环
├── benchmarks/                 # 后续基线、阶段 trace 与性能对照
├── build/                      # 后续平台打包资源与签名说明
├── scripts/                    # 当前文档/契约校验，后续开发辅助
└── docs/
    ├── 01-project-overview.md
    ├── 02-requirements.md
    ├── 03-architecture.md
    ├── 04-harness-workflow.md
    ├── 05-data-model.md
    ├── 06-pptx-export.md
    ├── 07-interfaces.md
    ├── 08-directory-layout.md
    ├── 09-roadmap.md
    ├── 10-task-backlog.md
    ├── 11-acceptance-and-risks.md
    ├── 12-slidepoise-and-performance.md
    ├── 13-decisions.md
    ├── 14-references.md
    ├── 15-confirmed-requirements.md
    ├── 16-app-ui-design.md
    ├── 17-editor-interactions.md
    ├── 18-ui-visual-design.md
    ├── ui/app-wireframes.html  # 当前已有：离线界面线框稿，不是运行应用
    └── assets/
        ├── workflow-reference.png
        └── ui/                # 两张 gpt-image 界面设计图及 generation-prompts.json
```

## 3. 模块依赖

`domain` 不引用桌面、SQLite、HTTP 客户端或供应商 SDK；`application` 依赖领域与接口；具体适配器由桌面入口组装。Harness 调用用例/工具接口，不直接操作 UI。

前端 `renderer` 不负责保存，`editor` 不直接调用模型，`export-pptx` 不读取用户 API Key。导入器产生候选 Scene 后交给统一验证/提交路径。

## 4. 源码与用户数据分离

用户项目目录见数据模型文档。开发缓存和测试输出使用 `.local/` 或 `out/`，不得把用户图片、密钥、收费请求原始日志和生成的个人项目提交到源码仓库。空目录表示规划边界，实际编码可按实现合并，避免为目录而创建空接口层。

skillpacks/ 是本产品的运行时技能开发区，当前仅建目录、未编写或加载技能；.agents/skills/ 是开发助手技能。两者不互相隐式安装。本机模板库存放在应用数据目录，项目复制所用版本与素材；标注保存在用户项目内，不写入产品技能包。
