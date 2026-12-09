package providers

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"strings"
)

// Application limits, not claims about any provider's maximum input capacity.
const MaxVisionImages = 17
const MaxVisionBytes = 32 << 20
const MaxVisionPixels = 32_000_000

type ImageInput struct {
	Label   string
	DataURL string
}

func ValidateImageInputs(images []ImageInput) error {
	if len(images) > MaxVisionImages {
		return fmt.Errorf("VISION_INPUT_LIMIT: 最多%d张视觉输入图片", MaxVisionImages)
	}
	total := 0
	for _, input := range images {
		if len(input.Label) > 1024 {
			return fmt.Errorf("VISION_INPUT_INVALID: 图片标识过长")
		}
		header, encoded, ok := strings.Cut(input.DataURL, ",")
		if !ok || (header != "data:image/png;base64" && header != "data:image/jpeg;base64") {
			return fmt.Errorf("VISION_INPUT_INVALID: 仅接受本地PNG/JPEG数据")
		}
		// Account for base64 padding before allocation.
		size := base64.StdEncoding.DecodedLen(len(encoded)) - (len(encoded) - len(strings.TrimRight(encoded, "=")))
		if size < 1 || size > MaxVisionBytes-total {
			return fmt.Errorf("VISION_INPUT_LIMIT: 图片原始数据合计最多32MiB")
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return fmt.Errorf("VISION_INPUT_INVALID: 图片编码无效")
		}
		total += len(data)
		if total > MaxVisionBytes {
			return fmt.Errorf("VISION_INPUT_LIMIT: 图片原始数据合计最多32MiB")
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || (format != "png" && format != "jpeg") || header != "data:image/"+format+";base64" {
			return fmt.Errorf("VISION_INPUT_INVALID: 图片格式与声明不符")
		}
		if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > MaxVisionPixels {
			return fmt.Errorf("VISION_INPUT_LIMIT: 单张图片最多3200万像素且每边不超过16384像素")
		}
	}
	return nil
}
