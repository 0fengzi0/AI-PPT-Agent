package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func inputParts(t *testing.T, body map[string]any, mode string) []any {
	t.Helper()
	field := "messages"
	if mode == "responses" {
		field = "input"
	}
	return body[field].([]any)[0].(map[string]any)["content"].([]any)
}

func imageURLs(parts []any) []string {
	var urls []string
	for _, entry := range parts {
		part := entry.(map[string]any)
		switch part["type"] {
		case "input_image":
			urls = append(urls, part["image_url"].(string))
		case "image_url":
			urls = append(urls, part["image_url"].(map[string]any)["url"].(string))
		}
	}
	return urls
}

func probeColors(t *testing.T, urls []string) []string {
	t.Helper()
	var colors []string
	for _, u := range urls {
		data, err := base64.StdEncoding.DecodeString(strings.SplitN(u, ",", 2)[1])
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		c := color.RGBAModel.Convert(img.At(10, 10)).(color.RGBA)
		switch {
		case c.R > 200 && c.G > 150:
			colors = append(colors, "yellow")
		case c.R > 200:
			colors = append(colors, "red")
		case c.B > 150:
			colors = append(colors, "blue")
		default:
			colors = append(colors, "green")
		}
	}
	return colors
}

func replyText(w http.ResponseWriter, mode, text string) {
	if mode == "responses" {
		json.NewEncoder(w).Encode(map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text}}}}, "usage": map[string]int{"input_tokens": 12, "output_tokens": 3}})
	} else {
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}, "usage": map[string]int{"prompt_tokens": 12, "completion_tokens": 3}})
	}
}

func TestOrderedImageInputsBothProtocols(t *testing.T) {
	for _, mode := range []string{"chat-completions", "responses"} {
		t.Run(mode, func(t *testing.T) {
			first, _ := visionProbeAt(0)
			second, _ := visionProbeAt(2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				expectedPath := "/proxy/v1/chat/completions"
				if mode == "responses" {
					expectedPath = "/proxy/v1/responses"
				}
				if r.URL.Path != expectedPath {
					t.Error(r.URL.Path)
				}
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				parts := inputParts(t, body, mode)
				urls := imageURLs(parts)
				if len(parts) != 5 || len(urls) != 2 || urls[0] != first || urls[1] != second {
					t.Errorf("image order/payload changed")
				}
				if parts[1].(map[string]any)["text"] != "asset-first hash-first" || parts[3].(map[string]any)["text"] != "asset-second hash-second" {
					t.Error("image labels detached")
				}
				replyText(w, mode, "checked")
			}))
			defer server.Close()
			m := testManager()
			_, err := m.Save(Config{ID: "vision", BaseURL: server.URL + "/proxy/v1", Model: "mock", Mode: mode, Timeout: 5}, "", false)
			if err != nil {
				t.Fatal(err)
			}
			text, usage, err := m.TextImages(context.Background(), "vision", "inspect", []ImageInput{{"asset-first hash-first", first}, {"asset-second hash-second", second}})
			if err != nil || text != "checked" || usage.Input != 12 || usage.Output != 3 {
				t.Fatal(text, usage, err)
			}
		})
	}
}

func TestVisionInputValidationBeforeNetwork(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		replyText(w, "chat-completions", "unexpected")
	}))
	defer server.Close()
	m := testManager()
	m.Save(Config{ID: "vision", BaseURL: server.URL, Model: "mock", Mode: "chat-completions", Timeout: 5}, "", false)
	u, _ := visionProbeAt(0)
	tooMany := make([]ImageInput, MaxVisionImages+1)
	for i := range tooMany {
		tooMany[i].DataURL = u
	}
	oversize := "data:image/png;base64," + strings.Repeat("A", base64.StdEncoding.EncodedLen(MaxVisionBytes)+4)
	for name, images := range map[string][]ImageInput{
		"count": tooMany, "bytes": {{DataURL: oversize}}, "remote": {{DataURL: "https://example.invalid/image.png"}},
		"base64": {{DataURL: "data:image/png;base64,???"}}, "mime": {{DataURL: strings.Replace(u, "image/png", "image/jpeg", 1)}},
		"script": {{DataURL: "data:image/svg+xml;base64,PHN2Zz4="}}, "label": {{Label: strings.Repeat("x", 1025), DataURL: u}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := m.TextImages(context.Background(), "vision", "inspect", images); err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatal("invalid input reached network")
	}
	var jpegData bytes.Buffer
	jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 20, 10)), nil)
	if err := ValidateImageInputs([]ImageInput{{DataURL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegData.Bytes())}}); err != nil {
		t.Fatal(err)
	}
	// A compressed large header must be rejected without decoding its pixels.
	var huge bytes.Buffer
	png.Encode(&huge, image.NewGray(image.Rect(0, 0, 6000, 6000)))
	if err := ValidateImageInputs([]ImageInput{{DataURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(huge.Bytes())}}); err == nil {
		t.Fatal("pixel ceiling bypassed")
	}
}

func TestMultiImageCapabilityDoesNotImplySingleImageOrSurviveConfigSave(t *testing.T) {
	for _, mode := range []string{"chat-completions", "responses"} {
		t.Run(mode, func(t *testing.T) {
			m := testManager()
			bad := false
			change := false
			cfg := Config{ID: "vision", Model: "mock", Mode: mode, Timeout: 5}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				colors := probeColors(t, imageURLs(inputParts(t, body, mode)))
				if len(colors) != 2 || colors[0] == colors[1] {
					t.Error("probe must contain two distinct random targets")
				}
				if bad {
					colors[1] = colors[0]
				}
				if change {
					cfg.Model = "changed"
					if _, err := m.Save(cfg, "", false); err != nil {
						t.Error(err)
					}
				}
				answer, _ := json.Marshal(colors)
				replyText(w, mode, string(answer))
			}))
			defer server.Close()
			cfg.BaseURL = server.URL
			m.Save(cfg, "", false)
			r, err := m.Test(context.Background(), "vision", "multi-image")
			if err != nil || r.Status != "passed" {
				t.Fatal(r, err)
			}
			c, _ := m.Config("vision")
			if c.Tests["vision"].Status == "passed" || c.Tests["multi-image"].Status != "passed" {
				t.Fatal("capabilities conflated")
			}
			bad = true
			r, _ = m.Test(context.Background(), "vision", "multi-image")
			if r.Status != "failed" {
				t.Fatal("ignored second image accepted")
			}
			bad = false
			change = true
			r, _ = m.Test(context.Background(), "vision", "multi-image")
			if r.Status != "failed" {
				t.Fatal("late result verified different config")
			}
			c, _ = m.Config("vision")
			if len(c.Tests) != 0 {
				t.Fatal("late test polluted new configuration")
			}
		})
	}
}
