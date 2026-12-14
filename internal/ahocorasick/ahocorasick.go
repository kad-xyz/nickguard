// Package ahocorasick implements a rune-based Aho-Corasick automaton for
// finding all occurrences of many patterns in a text in a single pass.
package ahocorasick

// root is the index of the trie root in Automaton.nodes.
const root = 0

type node struct {
	next map[rune]int32 // trie transitions; nil when the node is a leaf
	fail int32          // failure link: longest proper suffix that is a trie node
	out  []int32        // indices of patterns ending here, merged along failure links
}

// Automaton matches a fixed set of rune patterns. It is immutable after
// Build and safe for concurrent use by multiple goroutines.
type Automaton struct {
	nodes []node
	lens  []int32 // pattern length by pattern index; 0 for skipped empty patterns
}

// Build constructs an automaton for patterns. Empty patterns are skipped;
// every reported pattern index is the pattern's position in patterns.
func Build(patterns [][]rune) *Automaton {
	a := &Automaton{
		nodes: []node{{}},
		lens:  make([]int32, len(patterns)),
	}
	for i, p := range patterns {
		if len(p) == 0 {
			continue
		}
		a.lens[i] = int32(len(p))
		cur := int32(root)
		for _, r := range p {
			n := &a.nodes[cur]
			nxt, ok := n.next[r]
			if !ok {
				if n.next == nil {
					n.next = make(map[rune]int32)
				}
				nxt = int32(len(a.nodes))
				n.next[r] = nxt
				a.nodes = append(a.nodes, node{})
			}
			cur = nxt
		}
		a.nodes[cur].out = append(a.nodes[cur].out, int32(i))
	}
	a.link()
	return a
}

// link computes failure links breadth-first and merges each node's output
// list with the output list of its failure target.
func (a *Automaton) link() {
	queue := make([]int32, 0, len(a.nodes))
	for _, child := range a.nodes[root].next {
		a.nodes[child].fail = root
		queue = append(queue, child)
	}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for r, child := range a.nodes[cur].next {
			f := a.nodes[cur].fail
			for {
				if t, ok := a.nodes[f].next[r]; ok {
					a.nodes[child].fail = t
					break
				}
				if f == root {
					a.nodes[child].fail = root
					break
				}
				f = a.nodes[f].fail
			}
			if inherited := a.nodes[a.nodes[child].fail].out; len(inherited) > 0 {
				own := a.nodes[child].out
				merged := make([]int32, 0, len(own)+len(inherited))
				merged = append(merged, own...)
				merged = append(merged, inherited...)
				a.nodes[child].out = merged
			}
			queue = append(queue, child)
		}
	}
}

// Find reports every occurrence of every pattern in text by calling fn with
// the pattern index and the half-open rune range [start, end). Occurrences
// are reported in order of end position; the order among occurrences sharing
// an end position is unspecified. Find stops as soon as fn returns false.
func (a *Automaton) Find(text []rune, fn func(pattern, start, end int) bool) {
	if a == nil || fn == nil || len(a.nodes) == 0 {
		return
	}
	nodes := a.nodes
	cur := int32(root)
	for i, r := range text {
		for {
			if nxt, ok := nodes[cur].next[r]; ok {
				cur = nxt
				break
			}
			if cur == root {
				break
			}
			cur = nodes[cur].fail
		}
		end := i + 1
		for _, p := range nodes[cur].out {
			if !fn(int(p), end-int(a.lens[p]), end) {
				return
			}
		}
	}
}
