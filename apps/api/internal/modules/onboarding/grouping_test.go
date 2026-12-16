package onboarding

import "testing"

func TestCatalogFamilyEdges(t *testing.T) {
	var nodes []reviewNode
	for _, ch := range []string{"shopify", "lazada", "woocommerce"} {
		n := matcherFixtureNode(ch, "snapshot", ch, ch+"-42", "EU 42")
		n.ProductID = "shoes"
		n.VariantID = "42"
		nodes = append(nodes, n)
	}
	var pairs []ReviewCandidate
	for _, n := range nodes[1:] {
		pairs = append(pairs, ReviewCandidate{SourceID: nodes[0].ID, Target: &ReviewTarget{"snapshot", n.ID}, Outcome: "CANDIDATES"})
	}
	check := func(want int) {
		t.Helper()
		g := catalogGroups(newProductSuggestions(pairs, nodes), nodes)
		if len(g) != 1 || len(g[0].Members) != want {
			t.Fatalf("want %d members: %+v", want, g)
		}
	}
	check(3)
	nodes[2].Title = "another model"
	check(2)
	nodes[2].Title = nodes[1].Title
	nodes[2].ChannelID = "lazada"
	if len(catalogGroups(newProductSuggestions(pairs, nodes), nodes)) != 0 {
		t.Fatal("ambiguous same account")
	}
}

func TestGroupingRequestBudget(t *testing.T) {
	nodes := []reviewNode{matcherFixtureNode("anchor", "snapshot", "shopify", "one", "M")}
	for i := 0; i < 40; i++ {
		nodes = append(nodes, matcherFixtureNode(newSessionID(), "snapshot", "lazada", "two", "M"))
	}
	tasks := groupingTasks(nodes)
	if len(tasks) != 4 {
		t.Fatal(len(tasks))
	}
	seen := map[string]bool{}
	for _, task := range tasks {
		if len(task.targets) > 8 {
			t.Fatal("too large")
		}
		for _, n := range task.targets {
			seen[n.ID] = true
		}
	}
	if len(seen) != 32 {
		t.Fatal("retrieval budget changed")
	}
}
