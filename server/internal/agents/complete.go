package agents

// complete turns an agent's almost valid choice of requests into a valid one: it
// keeps the order and as many picks as possible, and fills up or swaps from the pool.
func complete(ids []string, pool []Candidate, n, minBad, maxBad int) []string {
	sound, used, out, bad := map[string]bool{}, map[string]bool{}, []string{}, 0
	known := map[string]bool{}
	for _, p := range pool {
		known[p.ID], sound[p.ID] = true, p.Sound
	}
	add := func(id string) {
		used[id], out = true, append(out, id)
		if !sound[id] {
			bad++
		}
	}
	for _, id := range ids {
		if known[id] && !used[id] && len(out) < n && (sound[id] || bad < maxBad) {
			add(id)
		}
	}
	next := func(wantSound bool) string {
		for _, p := range pool {
			if !used[p.ID] && p.Sound == wantSound {
				return p.ID
			}
		}
		return ""
	}
	for len(out) < n {
		id := next(bad >= minBad)
		if id == "" {
			if id = next(bad < minBad); id == "" || !sound[id] && bad >= maxBad {
				return nil
			}
		}
		add(id)
	}
	for i := len(out) - 1; i >= 0 && bad < minBad; i-- {
		if id := next(false); sound[out[i]] && id != "" {
			used[id], out[i] = true, id
			bad++
		}
	}
	if bad < minBad {
		return nil
	}
	return out
}
