package desklist

import "slices"

// Hold is fresh as the person sees it while they use the list: inside each
// group, the rows that were drawn in that group keep their drawn order and
// take the places those rows have in fresh. A new row, or one that changed
// group, takes its place in fresh: a session that starts asking still
// moves to NEEDS YOU at once. A chain's rows move as one.
func Hold(shown, fresh []Row) []Row {
	type unitKey struct {
		group int
		chain ChainKey
		key   Key
	}
	keyOf := func(r Row) unitKey {
		if r.Chain != "" {
			return unitKey{group: r.Group, chain: ChainKey{r.Key.Host, r.Chain}}
		}
		return unitKey{group: r.Group, key: r.Key}
	}
	drawn := map[unitKey]int{}
	for i, r := range shown {
		if _, ok := drawn[keyOf(r)]; !ok {
			drawn[keyOf(r)] = i
		}
	}
	// fresh's units, in order: a chain's rows are one unit.
	type unit struct {
		k    unitKey
		rows []Row
	}
	var units []unit
	for _, r := range fresh {
		k := keyOf(r)
		if n := len(units); n > 0 && r.Chain != "" && units[n-1].k == k {
			units[n-1].rows = append(units[n-1].rows, r)
			continue
		}
		units = append(units, unit{k, []Row{r}})
	}
	// The drawn units fill their own places in fresh, in drawn order.
	var slots []int
	var kept []unit
	for i, u := range units {
		if _, ok := drawn[u.k]; ok {
			slots = append(slots, i)
			kept = append(kept, u)
		}
	}
	// Groups keep their order, so the drawn order keeps each unit in its
	// own group's places.
	slices.SortFunc(kept, func(a, b unit) int { return drawn[a.k] - drawn[b.k] })
	for j, i := range slots {
		units[i] = kept[j]
	}
	out := make([]Row, 0, len(fresh))
	for _, u := range units {
		out = append(out, u.rows...)
	}
	return out
}
