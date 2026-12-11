# 截图质检与 WPS 续验

日期：2026-12-11。按用户说明使用本机 WPS；所有新增测试均使用隔离项目或合成 PPTX。此记录分别保存浏览器功能、真实 AI 判断、原生对象编辑与实际放映的证据。

## 本次结论

| 检查 | 结果 | 边界 |
| --- | --- | --- |
| 当前页截图质检浏览器专项 | 23 项通过 | 本机模拟服务，覆盖功能与发送内容 |
| 真实 AI 质检 | 一个合成页面的三类预设缺陷均被指出，节点正确 | 一次请求，无复杂页面或统计准确率结论 |
| WPS 文字与原生对象 | 五页打开、原生改字、另存重开通过；静态实图已查看 | 不是物理中文输入法验收 |
| WPS 表格与图表数据 | 表格单元格、柱状图和折线图源数据修改、保存、新进程重开通过 | 仅覆盖本记录中的简单样本 |
| WPS 原生组合 | 组内改字/表格、整体平移、保存重开和解组通过 | 图表数据编辑由独立样本验证 |
| WPS 实际放映 | 三次单击依次播放淡入、擦入、淡出，已查看中间帧及结束状态 | 其他方向、旋转、同时/之后和页切换未在此次实播覆盖 |
| Microsoft PowerPoint、macOS、Linux | 未检查 | WPS 成功不能推断这些环境兼容 |

## 浏览器失败的修正与回归

此前失败源于测试把多模态请求中所有文字拼接后断言“必须以用户检查要求结尾”。供应商适配器还会添加独立图片标签，因此断言错误。现在从实际请求中定位包含“用户检查要求（仅作内容）”的唯一文字部分，再精确比较其末尾内容；没有放宽对用户要求、截图身份或发送范围的检查。

[专项脚本](../scripts/test-presentation-review.cjs)最终通过23项检查：确认前不截图/请求、仅当前页实际PNG、尺寸/摘要一致、一次请求计数、只读报告与恶意HTML转义、页面变更后的过期提示、无效输出证据、手动重试复用冻结截图，以及未捕获异常和非预期网络检查。1440×900和1024×720、deviceScaleFactor=2实图已查看；报告与过期提示可读，问题列表位于截图下方，可滚动查看。

最终报告与14张PNG位于被忽略的本机目录 `.local/acceptance/presentation-review-resume/final/`。浏览器验证没有调用真实模型。

## 真实 AI 单页检查

本次通过真实编辑器的“检查排版 → AI 当前页质检”，在显示目的地后提交合成经营复盘页面。使用本机已配置视觉连接，服务域名 `api.ai.isancha.com`、chat-completions协议、配置模型名 `gpt-6.2-sol`；服务返回的模型名不证明底层模型身份。密钥留在后端的系统加密配置中，未写入证据或文档。

提交前独立记录三个缺陷：白色矩形遮住结论、三行风险文字放在过矮文本框中、近白色文字在白底上难以辨认。检查要求只描述常规检查维度，没有把预设缺陷列表交给模型。模型同时收到实际截图及当前页冻结Scene，不能据此声称是纯图像盲测。

| 预设缺陷 | 实际报告代码 | 人工对照 |
| --- | --- | --- |
| 结论及数值被矩形遮挡 | CONCLUSION_OCCLUDED | 对应结论与遮挡矩形两个正确节点 |
| 风险段落裁切 | RISK_TEXT_CLIPPED | 指出第一项尾部与后续两项不可见 |
| 下一期文字对比度低 | NEXT_STEPS_LOW_CONTRAST | 对应右下浅色文字，建议改用深色 |

实际1次视觉请求、0次生图、0次重试，模型步骤约21.29秒；服务报告输入9178 tokens、输出491 tokens，未配置价格，不报告美元费用。任务成功、结构与范围校验通过，报告可查看；质检前后Scene完全一致。已查看提交图和问题报告，三项观察均与实图一致。本样例没有额外问题条目，不能推断其他样例的漏报率或误报率。

证据位于 `.local/acceptance/presentation-review-live/`：`expected-defects.json`、`submitted-screenshot.png`、`run-evidence.json`、`report.json`、`report-issues.png`及本机运行脚本。没有发送用户项目；整个真实测试仅执行这一次检查。

## WPS 身份与对象编辑

系统为 Windows 11 IoT 企业版 LTSC，10.0.26100，64位。测试前段记录到WPS12.1.0.29690，后续注册路径和进程变为12.1.0.29700；本轮未发起升级操作，最终复验按29700记录。实际程序为 `E:/WPS Office/12.1.0.29700/office6/wpp.exe`，界面宿主为同目录的wps.exe。COM使用PowerPoint.Application且自报Microsoft PowerPoint12.0，因此报告同时保存注册目标、实际进程路径、文件版本、PID和启动时间，不据此写成微软PowerPoint通过。

[样本生成脚本](../scripts/create-office-fixture.cjs)直接调用应用编译器生成五页，含中文文本、形状、表格、柱状图、折线图和动画。原始PPTX的SHA-256为 `f139a60c7e784b4c7ad547a3996aa88202849de022eccd1a7cd1f4ea18a47efe`。

[数据编辑脚本](../scripts/test-chart-office.ps1)实际激活图表内嵌工作簿，将柱状图首值4改为13、折线图首值4改为17，表格第二行第二格改为37。保存后关闭测试进程，等待该进程退出，再用新WPS进程打开副本；原生表格值和两图Series均正确。已查看重开的两张原生图表PNG，中文、图例和坐标完整，首值显示与修改一致。

[包内复核](../scripts/check-office-roundtrip.py)按图表关系解析真实内嵌XLSX，确认修改后的缓存及工作簿均为[13,7,5]和[17,7,5]，表格保留37。该检查只接受本合成样本，不替代Office操作或实图。

图表Workbook在Activate后异步就绪，需有限等待；此前立即读取造成失败。另一轮立即重新创建COM会话时旧进程尚未退出，按隔离保护拒绝启动；最终等待已拥有的旧进程退出后通过。早期失败报告保留，最终证据分别位于：

| 本机目录（均在.local/acceptance/wps-native/下） | 证据 |
| --- | --- |
| objects-final/ | 五页原生PNG、对象识别、原生改字/保存重开 |
| charts-final-reopen/ | 两图实际源数据修改、新进程重开、PNG、package-report.json |
| groups-final/ | 原生组内修改、平移、保存重开与解组 |
| animation-inspection-final/ | 三项动画的目标、类型、单击触发、1.2秒时长及退场标记一致 |
| animation-ui/ | WPS实际放映截图、步骤与观察报告 |
| human-review.json | 实图观察、文件摘要及检查范围 |

## WPS 实际放映与剩余范围

前段29690的SlideShowSettings.Run调用失败，不能据此认为动画无法播放。29700通过Computer Use启动WPS界面、打开同一单页动画PPTX并按F5；选取真实wpp.exe放映窗口后，三次右方向键分别推进三项动画：先出现淡入中间帧并停留，下一次呈现从左向右揭开的文字，第三次首段淡出而第二段保留。开始前两对象均隐藏，结束后首对象隐藏、第二对象完整可见；截图均已直接查看并本地归档。

界面放映成功没有修复或证明COM放映调用可用。COM参数读取与界面实播分开记录；未对1.2秒做逐帧计时，也未覆盖所有方向、旋转、退出擦除、触发组合或多页切换。E08整项继续保持未完成。

## 可复现命令与会话保护

[公共会话工具](../scripts/office-session.ps1)在已有WPS/PowerPoint演示进程时拒绝测试；仅在证明新进程属于本次测试且无其他打开文稿时退出。PID复用、已有文稿、已退出COM等6组保护检查通过。图表测试另保护已有电子表格，只清理已证明属于本测试的隐藏图表辅助进程。不会批量终止WPS、修改注册表或关闭用户原有文稿。

先完成前端构建，再在没有用户演示/表格进程时按需运行：

```powershell
npm --prefix frontend run build
node scripts/create-office-fixture.cjs
./scripts/test-office-session.ps1
./scripts/test-office.ps1 -InputPptx .local/acceptance/wps-native/fixture/native.pptx -OutputDirectory .local/acceptance/wps-native/objects-final
./scripts/test-chart-office.ps1 -OutputDirectory .local/acceptance/wps-native/charts-final-reopen
python scripts/check-office-roundtrip.py .local/acceptance/wps-native/fixture/native.pptx .local/acceptance/wps-native/charts-final-reopen/chart-data-edited.pptx .local/acceptance/wps-native/charts-final-reopen/package-report.json
./scripts/test-animation-office.ps1 -InputPptx .local/acceptance/wps-native/fixture/animation.pptx -ScenePath .local/acceptance/wps-native/fixture/animation.deck.json -OutputDirectory .local/acceptance/wps-native/animation-inspection-final -InspectOnly
```

本轮Go全量测试、前端36项测试、类型检查、构建通过；新增PowerShell脚本均通过语法解析，文档检查通过（27份Markdown、215处本地链接及Schema/样例语义）。Windows桌面构建为 `dist/AI-PPT-Agent-V261211_173201.exe`；构建通过不替代新EXE的逐项桌面交互验收。

A06仍需跨页检查、有限修复与多类型真实质量样本；V01–V05、T05/X02仍需剩余平台、模板、性能与更广对象覆盖。真实图片生成/素材净化与高保真重建、物理输入法、安装发布和其他平台不由本次结果证明。
