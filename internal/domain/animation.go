package domain

import "fmt"

const SceneVersion = "0.2.0"

type Animation struct {
	ID         string `json:"id"`
	NodeID     string `json:"nodeId"`
	Effect     string `json:"effect"`
	Direction  string `json:"direction,omitempty"`
	Trigger    string `json:"trigger"`
	DurationMs int    `json:"durationMs"`
	DelayMs    int    `json:"delayMs"`
}

type Transition struct {
	Effect     string `json:"effect"`
	DurationMs int    `json:"durationMs"`
}

func validateAnimations(s Slide, nodes map[string]bool) error {
	ids, phases := map[string]bool{}, map[string]int{}
	lastEnd, lastGroup := map[string]int{}, map[string]int{}
	group, start, end := 0, 0, 0
	for i, a := range s.Animations {
		if !nodes[a.NodeID] || ids[a.ID] {
			return fmt.Errorf("ANIMATION_INVALID: 动画标识重复或目标对象不存在")
		}
		ids[a.ID] = true
		phase := 2
		if one(a.Effect, "fade-in", "wipe-in") {
			phase = 1
		}
		if one(a.Effect, "fade-out", "wipe-out") {
			phase = 3
		}
		if phase <= phases[a.NodeID] {
			return fmt.Errorf("ANIMATION_INVALID: 同一对象每阶段仅一个效果，顺序应为入场、强调、退场")
		}
		phases[a.NodeID] = phase
		if i == 0 || a.Trigger == "on-click" {
			group++
			start = a.DelayMs
		} else if a.Trigger == "after-previous" {
			start = end + a.DelayMs
		} else {
			start += a.DelayMs
		}
		end = start + a.DurationMs
		if lastGroup[a.NodeID] == group && start < lastEnd[a.NodeID] {
			return fmt.Errorf("ANIMATION_INVALID: 同一对象的动画不能同时重叠播放")
		}
		lastGroup[a.NodeID], lastEnd[a.NodeID] = group, end
	}
	return nil
}
