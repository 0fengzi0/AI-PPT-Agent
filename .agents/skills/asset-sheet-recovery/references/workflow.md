# 素材卡流程

## 输入与生成

按主体、风格和预期显示尺寸选择素材。尺寸差异明显或输入参考难以区分时拆成多张卡。记录每个输入的语义 ID、来源图裁切框、实际顺序和摘要。

当前 GPT Image 参考图请求最多上传 4 张，每张图的总像素数按“宽 × 高”计算且不得超过 40,000。超出时用 `scripts/prepare_references.py` 对该图等比缩小，不放大未超限图片；脚本拒绝超出数量的输入，输出有序 PNG 和 JSON 清单，记录源图/输出尺寸、像素数与 SHA-256。调用时严格沿用清单顺序，最多将这 4 张处理后图片作为参考图。此限制针对每张输入参考图，不代表素材卡输出画布也只能有 40,000 像素。

示例：

    python .agents/skills/asset-sheet-recovery/scripts/prepare_references.py `
      --out .local/acceptance/asset-sheet-v1/references `
      .local/acceptance/asset-sheet-v1/inputs/gold-brush.png `
      .local/acceptance/asset-sheet-v1/inputs/red-brush.png `
      .local/acceptance/asset-sheet-v1/inputs/wine-bowl.png `
      .local/acceptance/asset-sheet-v1/inputs/mountains.png

Windows PowerShell 使用反引号续行；其他 shell 可将命令写成单行。若服务限制变化，应同步调整脚本常量和本说明，再重新运行预处理，不要沿用旧清单。

提示词说明要输出一张素材卡，并逐项给出主体、目标位置、需要清除的内容及允许重建的遮挡部分。约定每个素材有独立区域、足够的空白隔离带、完整轮廓和统一背景。明确禁止文字、标签、边框、网格线、重复主体、重叠、共享阴影及额外装饰。保持主体、主要轮廓、主色、媒介和视觉作用。说明细节与纹理允许轻微改变，不要求像素相同。

以下模板中的尺寸、排列和间隔要根据目标素材、输入数量及服务能力调整，不视为固定标准。

    Use case: background-extraction and compositing.
    Asset type: one clean asset sheet, not a slide.
    Inputs in order: Image 1 = [asset ID, subject, unwanted overlay].
    Image 2 = [asset ID, subject, unwanted overlay].
    Create one [width] by [height] image with exactly [count] separate assets
    in [layout and per-cell subject order].
    Give every asset a complete silhouette, clear margins and [gutter] spacing.
    The grid is imaginary. Add no lines, labels, borders or numbers.
    Remove the named text, frames and unrelated strokes.
    Reconstruct only portions hidden by those overlays.
    Preserve subject identity, main silhouette, medium, colors and visual role.
    Minor texture, small contour and hidden-area differences are acceptable.
    Background: [verified transparent output, or one flat color].
    Add no overlap, shared shadows, duplicate subjects or watermark.
    Output the image only.

透明度要以 PNG alpha 实际检查。棋盘格不代表透明。浅色素材和白色底色难以区分时，避免用自动白色阈值删除背景。需要透明素材时，单独处理并在浅色和深色背景上检查边缘。裁切卡片本身不推断主体边缘。

## 根据成图裁切

先查看卡片，测量真实像素尺寸。逐项确定包围主体的整数矩形。对照输入顺序检查遗漏、重复、碰边及互相接触。裁切坐标以实际生成卡左上角为原点，右侧和下侧坐标不包含在范围内。不要把来源图裁切框当成素材卡坐标。

裁切表 JSON 示例

    {
      "sheetSizePx": [1536, 1024],
      "assets": [
        {"id": "gold-brush", "boxPx": [40, 40, 720, 470]},
        {"id": "red-brush", "boxPx": [810, 40, 1490, 470]}
      ]
    }

执行命令

    python .agents/skills/asset-sheet-recovery/scripts/crop_sheet.py --sheet .local/acceptance/asset-sheet-v1/generated/sheet.png --map .local/acceptance/asset-sheet-v1/crops.json --out .local/acceptance/asset-sheet-v1/cropped

脚本要求 Pillow。它检查卡片尺寸、ID、坐标范围和矩形互不相交，输出 PNG 裁片及 JSON 摘要。它不识别内容、不删除背景、不判断视觉质量。输出目录必须不存在，以免覆盖其他素材。

记录来源图摘要和来源裁切框、素材 ID、提示词、服务返回的模型名、请求状态与计数、输入顺序和摘要、输出卡尺寸与摘要、卡片裁切框、输出素材摘要、背景处理方法、目标页面位置及实际视觉检查结论。供应商失败时准确记录状态。未知结果不能计作确定失败或零计费。后续重试遵循用户已给出的授权和预算。

## 放回页面

保存生成卡裁切框到来源图裁切框以及目标 Scene box 的对应关系。裁片可能包含额外留白，因此先依据可见主体比例选择 contain 与锚点，避免拉伸或偏移。文字仍使用原生文字对象。独立图片资产可以重复用于相关页面。再次导出和修改位置不需要重新生图。

验收检查包括主体语义、主要轮廓、比例、颜色、完整性、残留旧字或线条、背景接缝、相邻素材污染以及页面中的层级和对齐。允许不会影响主体辨识与设计效果的细微笔触差异。素材卡和输出文件本身不能证明页面已视觉验收。应用入口限制资产登记时，记录这一接入缺口。
