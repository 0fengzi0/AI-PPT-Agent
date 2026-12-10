# AI PPT Agent 图标 v1

设计日期：2026-12-09。方向：沿用应用主色 `#2864E8`，以两张叠放的幻灯片表达演示文稿，以青色四角星表达 AI 创作；不依赖文字或字体。

![图标预览](icon-preview.png)

## 文件

| 文件 | 用途 |
| --- | --- |
| [ai-ppt-agent-icon.svg](ai-ppt-agent-icon.svg) | 可编辑矢量主图标，1024 × 1024 逻辑画布，外侧透明 |
| [ai-ppt-agent-icon-1024.png](ai-ppt-agent-icon-1024.png) | 透明 PNG 主图标；同目录另含 16、24、32、48、64、128、256、512 像素版本 |
| [ai-ppt-agent.ico](ai-ppt-agent.ico) | Windows 图标，包含 16、24、32、48、64、128、256 像素的 PNG 编码图层 |
| [ai-ppt-agent-mark.svg](ai-ppt-agent-mark.svg) | 透明背景的单色标记，主色为 `#2864E8`；可编辑填充与描边以制作反白版本 |
| [ai-ppt-agent-mark-1024.png](ai-ppt-agent-mark-1024.png) | 单色标记的透明 PNG |
| [preview.html](preview.html) | 离线设计预览，含浅色、深色、单色、反白与实际小尺寸对照 |
| [icon-preview.png](icon-preview.png) | 1440 × 1080 设计预览图 |

## 交付状态

矢量源文件由几何对象直接绘制，PNG 由本机 Edge 渲染导出。最初的生图请求因服务凭证无效失败，本交付没有依赖生成图。

已人工查看主图及设计预览中的浅色、深色、单色、反白和 16–96 像素效果；16 像素下内部布局细节减弱。已检查所有 PNG 的尺寸与透明边角，以及 ICO 的尺寸目录和嵌入图像一致性。

2026-12-09 已接入应用：导航区使用 38 像素 SVG，编辑器标题区使用 29 像素 SVG；网页图标提供 SVG 和 ICO。前端构建直接复制本目录的源文件，Windows 构建通过 [资源配置](../../build/windows/winres.json) 和 [go generate](../../cmd/desktop/generate.go) 嵌入资源 ID 3，包含七档尺寸。推荐运行 [构建脚本](../../scripts/build-desktop.ps1)，避免修改源图后遗漏重新生成。

已查看隔离浏览器中两档尺寸和两倍设备像素比例的首页/编辑器图标，检查 EXE 资源与源图逐个一致，并从实际窗口图标句柄导出核对。原生整窗截图未有效取得；安装包、Explorer/任务栏实际显示、macOS 与 Linux 桌面显示未检查。验证记录见 [运行说明](../../docs/19-running-and-testing.md)。

2026-12-10 修复任务栏图标资源：除小图标资源3外，同一 ICO 现同时嵌入 Wails 窗口类使用的 `IDI_APPLICATION`（32512）。桌面构建在资源生成后执行原生加载回归，阻止只带小图标的产物出包。已核对两个资源组的全部尺寸、真实窗口类图标句柄及导出的品牌图标；任务栏/Alt+Tab实际画面仍未单独验收。
