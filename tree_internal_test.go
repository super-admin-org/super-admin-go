package admin

import (
	"strings"
	"testing"
)

type branch struct {
	ID       int64
	ParentID int64
	Order    int64
	Title    string
	Rank     float64
	Owner    string
}

func TestTreeMistakesStopTheApplication(t *testing.T) {
	for want, res := range map[string]*ResourceOf[branch]{
		`parent field "Up" isn't`: NewResource[branch]("branches", "Branches").Tree(func(tree *Tree[branch]) { tree.Parent("Up") }),
		"parent field \"Owner\" has a type": NewResource[branch]("branches", "Branches").Tree(func(tree *Tree[branch]) {
			tree.Parent("Owner")
		}),
		"order field \"Rank\" has a type": NewResource[branch]("branches", "Branches").Tree(func(tree *Tree[branch]) {
			tree.Order("Rank")
		}),
		`title field "Name" isn't`: NewResource[branch]("branches", "Branches").Tree(func(tree *Tree[branch]) { tree.Title("Name") }),
		"MaxDepth must be":         NewResource[branch]("branches", "Branches").Tree(func(tree *Tree[branch]) { tree.MaxDepth(-1) }),
		"needs the resource's Tree": NewResource[branch]("branches", "Branches").Form(func(f *Form[branch]) {
			f.TreeParent("ParentID")
			f.Text("Title")
		}),
		"must be the tree's parent field": NewResource[branch]("branches", "Branches").Tree(func(*Tree[branch]) {}).Form(func(f *Form[branch]) {
			f.TreeParent("Order")
			f.Text("Title")
		}),
	} {
		if err := res.check(Config{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}

	ok := NewResource[branch]("branches", "Branches").Tree(func(tree *Tree[branch]) {
		tree.Title("Nope").Branch(func(b branch) any { return b.Title })
	})
	if err := ok.check(Config{}); err != nil {
		t.Errorf("a tree with Branch needs no title field: %v", err)
	}
}
