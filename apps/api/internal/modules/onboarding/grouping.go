package onboarding

import "sort"

// Group only unambiguous stars. A candidate may connect to one listing per
// account. Competing peers and contradictory bridges stay in manual review.
func catalogGroups(edges []ReviewCandidate, nodes []reviewNode) []ReviewGroup {
	by := map[string]reviewNode{}
	for _, n := range nodes {
		by[n.ID] = n
	}
	adj := map[string]map[string]bool{}
	for _, c := range edges {
		if c.Target == nil {
			continue
		}
		a, b := c.SourceID, c.Target.ID
		if adj[a] == nil {
			adj[a] = map[string]bool{}
		}
		if adj[b] == nil {
			adj[b] = map[string]bool{}
		}
		adj[a][b] = true
		adj[b][a] = true
	}
	ids := []string{}
	for k := range adj {
		ids = append(ids, k)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := ids[i], ids[j]
		if len(adj[a]) != len(adj[b]) {
			return len(adj[a]) > len(adj[b])
		}
		return a < b
	})
	used := map[string]bool{}
	groups := []ReviewGroup{}
	for _, id := range ids {
		if used[id] {
			continue
		}
		peers := []string{}
		for k := range adj[id] {
			peers = append(peers, k)
		}
		sort.Strings(peers)
		members := append([]string{id}, peers...)
		valid := len(members) <= 8
		channels := map[string]bool{}
		rules := []Snapshot{}
		for _, k := range members {
			n := by[k]
			if used[k] || channels[n.ChannelID] || !newProductListing(n) {
				valid = false
			}
			for other := range adj[k] {
				if other != id && !adj[id][other] {
					valid = false
				}
			}
			channels[n.ChannelID] = true
			rules = append(rules, n.Rule)
		}
		if !valid {
			continue
		}
		result, e := CompareGroup(rules, nil)
		if e != nil || result.HardConflict {
			continue
		}
		for _, k := range members {
			used[k] = true
		}
		groups = append(groups, ReviewGroup{Members: members, MetadataSourceID: id, RequiresReview: true, Reasons: result.ReasonCodes})
	}
	return groups
}

// Parent IDs only identify a family inside one connected account. Require
// every participating account to resolve to one parent, never chain parents.
func productFamilies(nodes []reviewNode, lines [][]string) [][][]string {
	parents := map[string]string{}
	byParent := map[string][]string{}
	account := map[string]string{}
	for _, n := range nodes {
		k := n.ChannelID + "\x00" + n.ProductID
		parents[n.ID] = k
		account[k] = n.ChannelID
		byParent[k] = append(byParent[k], n.ID)
	}
	links := map[string]map[string]bool{}
	byID := map[string][]string{}
	for _, line := range lines {
		for _, id := range line {
			p := parents[id]
			byID[id] = line
			if links[p] == nil {
				links[p] = map[string]bool{}
			}
			for _, other := range line {
				links[p][parents[other]] = true
			}
		}
	}
	keys := []string{}
	for k := range byParent {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	used := map[string]bool{}
	result := [][][]string{}
	for _, p := range keys {
		if used[p] {
			continue
		}
		group := []string{p}
		valid := true
		seen := map[string]bool{}
		for q := range links[p] {
			if seen[account[q]] || len(links[q]) != len(links[p]) {
				valid = false
			}
			seen[account[q]] = true
			for r := range links[q] {
				if !links[p][r] {
					valid = false
				}
			}
			if q != p {
				group = append(group, q)
			}
		}
		if !valid {
			group = []string{p}
		}
		sort.Slice(group, func(i, j int) bool {
			a, b := group[i], group[j]
			if len(byParent[a]) != len(byParent[b]) {
				return len(byParent[a]) > len(byParent[b])
			}
			return a < b
		})
		taken := map[string]bool{}
		rows := [][]string{}
		for _, q := range group {
			used[q] = true
			for _, id := range byParent[q] {
				if taken[id] {
					continue
				}
				row := []string{id}
				if valid {
					for _, other := range byID[id] {
						if other != id {
							row = append(row, other)
							taken[other] = true
						}
					}
				}
				rows = append(rows, row)
			}
		}
		result = append(result, rows)
	}
	return result
}
