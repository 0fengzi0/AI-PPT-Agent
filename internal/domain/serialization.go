package domain

import "encoding/json"

// MarshalJSON emits only the selected union variant and preserves required zero values.
func (n Node) MarshalJSON() ([]byte, error) {
	m := map[string]any{"id": n.ID, "type": n.Type, "role": n.Role, "box": n.Box, "z": n.Z}
	if len(n.SourceRefs) > 0 {
		m["sourceRefs"] = n.SourceRefs
	}
	switch n.Type {
	case "text":
		m["text"] = n.Text
		if n.Style != nil {
			s := n.Style
			m["style"] = map[string]any{"fontFamily": s.FontFamily, "fontSizePt": s.FontSizePt, "color": s.Color, "bold": s.Bold, "italic": s.Italic, "align": s.Align, "verticalAlign": s.VerticalAlign, "paddingPx": s.PaddingPx}
			if s.LineHeight > 0 {
				m["style"].(map[string]any)["lineHeight"] = s.LineHeight
			}
		}
	case "shape":
		m["shape"] = n.Shape
		m["fill"] = n.Fill
		m["strokeColor"] = n.StrokeColor
		m["strokeWidthPt"] = n.StrokeWidthPt
		if n.CornerRadiusPx > 0 {
			m["cornerRadiusPx"] = n.CornerRadiusPx
		}
	case "image":
		m["assetId"] = n.AssetID
		m["fit"] = n.Fit
		m["alt"] = n.Alt
		if n.Crop != nil {
			m["crop"] = n.Crop
		}
	case "table":
		m["columns"] = n.Columns
		m["rows"] = n.Rows
		if n.Style != nil {
			s := n.Style
			m["style"] = map[string]any{"fontFamily": s.FontFamily, "fontSizePt": s.FontSizePt, "textColor": s.TextColor, "headerFill": s.HeaderFill, "bodyFill": s.BodyFill, "borderColor": s.BorderColor, "cellPaddingPx": s.CellPaddingPx}
		}
	case "chart":
		m["chartType"] = n.ChartType
		m["categories"] = n.Categories
		m["series"] = n.Series
		if n.Style != nil {
			m["style"] = map[string]any{"fontFamily": n.Style.FontFamily, "fontSizePt": n.Style.FontSizePt, "showLegend": n.Style.ShowLegend}
		}
	}
	return json.Marshal(m)
}
