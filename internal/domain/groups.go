package domain

import (
	"fmt"
	"sort"
)

// Groups refer to native nodes in canvas coordinates. Groups have one level,
// disjoint membership and contiguous layers so HTML and PPTX stack identically.
type NodeGroup struct {
	ID      string   `json:"id"`
	NodeIDs []string `json:"nodeIds"`
}

func validateGroups(s Slide, nodes map[string]bool) error {
	ids, members := map[string]bool{}, map[string]bool{}
	ordered := append([]Node{}, s.Nodes...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Z < ordered[j].Z })
	positions := map[string]int{}
	for i, n := range ordered {
		positions[n.ID] = i
	}
	for _, group := range s.Groups {
		if !validID.MatchString(group.ID) || ids[group.ID] || nodes[group.ID] || len(group.NodeIDs) < 2 {
			return fmt.Errorf("GROUP_INVALID: 组合标识无效或成员不足")
		}
		ids[group.ID] = true
		first, last := len(ordered), -1
		for _, id := range group.NodeIDs {
			if !nodes[id] || members[id] {
				return fmt.Errorf("GROUP_INVALID: 成员不存在、重复或属于多个组合")
			}
			members[id] = true
			if positions[id] < first {
				first = positions[id]
			}
			if positions[id] > last {
				last = positions[id]
			}
		}
		if last-first+1 != len(group.NodeIDs) {
			return fmt.Errorf("GROUP_INVALID: 组合成员必须处于连续图层")
		}
	}
	return nil
}

func groupNodes(s *Slide, id string, nodeIDs []string) error {
	if !validID.MatchString(id) || len(nodeIDs) < 2 {
		return fmt.Errorf("GROUP_INVALID: 成组至少需要两个对象及有效组合标识")
	}
	members := map[string]bool{}
	for _, member := range nodeIDs {
		if members[member] {
			return fmt.Errorf("GROUP_INVALID: 成员重复")
		}
		members[member] = true
	}
	remaining := []NodeGroup{}
	for _, group := range s.Groups {
		if group.ID == id {
			return fmt.Errorf("GROUP_INVALID: 组合标识重复")
		}
		count := 0
		for _, member := range group.NodeIDs {
			if members[member] {
				count++
			}
		}
		if count != 0 && count != len(group.NodeIDs) {
			return fmt.Errorf("GROUP_INVALID: 请选中整个组合后重新成组")
		}
		if count == 0 {
			remaining = append(remaining, group)
		}
	}
	ordered := append([]Node{}, s.Nodes...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Z < ordered[j].Z })
	selected, last := []Node{}, -1
	for i, n := range ordered {
		if members[n.ID] {
			selected = append(selected, n)
			last = i
		}
	}
	if len(selected) != len(nodeIDs) {
		return fmt.Errorf("GROUP_INVALID: 对象不存在或不属于当前页")
	}
	// Place the group at its frontmost member, retaining internal order.
	next := []Node{}
	for i, n := range ordered {
		if !members[n.ID] {
			next = append(next, n)
		}
		if i == last {
			next = append(next, selected...)
		}
	}
	for i := range next {
		next[i].Z = i
	}
	s.Nodes = next
	s.Groups = append(remaining, NodeGroup{ID: id, NodeIDs: append([]string{}, nodeIDs...)})
	return nil
}

func removeGroupMember(s *Slide, id string) {
	groups := []NodeGroup{}
	for _, group := range s.Groups {
		members := []string{}
		for _, member := range group.NodeIDs {
			if member != id {
				members = append(members, member)
			}
		}
		if len(members) >= 2 {
			group.NodeIDs = members
			groups = append(groups, group)
		}
	}
	s.Groups = groups
}
