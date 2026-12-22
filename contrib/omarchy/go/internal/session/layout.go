package session

// The dwindle layout is a binary tree of splits. It is rebuilt from the saved
// rectangles: a set of tiled windows is cut in two by a line that crosses none.

import "sort"

// Node is a leaf (Leaf >= 0, index into the rectangles) or a split.
type Node struct {
	Leaf     int
	Vertical bool // vertical cut: A is left, B is right; else A top, B bottom
	A, B     *Node
}

// Rect is x, y, width, height.
type Rect [4]int

// First is the top-left-most leaf of a subtree.
func (n *Node) First() int {
	for n.Leaf < 0 {
		n = n.A
	}
	return n.Leaf
}

// BuildTree returns nil when the rectangles are not a tiling made of splits.
func BuildTree(rects []Rect) *Node {
	all := make([]int, len(rects))
	for i := range all {
		all[i] = i
	}
	if len(all) == 0 {
		return nil
	}
	return build(rects, all)
}

func build(rects []Rect, set []int) *Node {
	if len(set) == 1 {
		return &Node{Leaf: set[0]}
	}
	for _, axis := range []int{0, 1} {
		s := append([]int{}, set...)
		sort.SliceStable(s, func(i, j int) bool { return rects[s[i]][axis] < rects[s[j]][axis] })
		end := 0
		for i := 0; i < len(s)-1; i++ {
			r := rects[s[i]]
			end = max(end, r[axis]+r[axis+2])
			if end <= rects[s[i+1]][axis] {
				a, b := build(rects, s[:i+1]), build(rects, s[i+1:])
				if a == nil || b == nil {
					return nil
				}
				return &Node{Leaf: -1, Vertical: axis == 0, A: a, B: b}
			}
		}
	}
	return nil
}

// Extent is the width (vertical cut) or height covered by a subtree.
func (n *Node) Extent(rects []Rect, vertical bool) int {
	axis := 1
	if vertical {
		axis = 0
	}
	lo, hi := 1<<30, -1<<30
	var walk func(*Node)
	walk = func(x *Node) {
		if x.Leaf >= 0 {
			lo, hi = min(lo, rects[x.Leaf][axis]), max(hi, rects[x.Leaf][axis]+rects[x.Leaf][axis+2])
			return
		}
		walk(x.A)
		walk(x.B)
	}
	walk(n)
	return hi - lo
}
