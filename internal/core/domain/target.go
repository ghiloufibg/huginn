package domain

// Target is where a link leads: one object to open, or a list of objects to
// show (the pods a service selects, the pods on a node).
type Target struct {
	// Ref is the object, when the link names one.
	Ref ObjectRef
	// List is true when the link leads to a list of Kind.
	List     bool
	Kind     ResourceKind
	Selector map[string]string
	// OnNode keeps the pods of this node (the list is read wide).
	OnNode string
	// Title says what the list is: "pods of payment-service".
	Title string
}

// TreeNode is one node of a dependency tree.
type TreeNode struct {
	Ref    ObjectRef
	Health Health
	// Note explains a node that is shown but not expanded or not readable
	// ("no access", "more").
	Note     string
	Children []TreeNode
	// Via says how the node is linked to its parent ("owns", "selects",
	// "runs on", "mounts"); empty for the root.
	Via string
}

// Walk calls f on every node, parents first, with its depth.
func (n TreeNode) Walk(f func(n TreeNode, depth int)) {
	var rec func(TreeNode, int)
	rec = func(n TreeNode, d int) {
		f(n, d)
		for _, c := range n.Children {
			rec(c, d+1)
		}
	}
	rec(n, 0)
}

// Count is how many nodes the tree holds.
func (n TreeNode) Count() int {
	c := 0
	n.Walk(func(TreeNode, int) { c++ })
	return c
}
