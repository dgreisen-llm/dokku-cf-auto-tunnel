package sync

import "sort"

// sortPlans orders removals before adds so DNS is dropped before new gates go up.
func sortPlans(plans []hostPlan) {
	sort.Slice(plans, func(i, j int) bool {
		pi, pj := plans[i], plans[j]
		if (pi.want == nil) != (pj.want == nil) {
			return pi.want == nil
		}
		return pi.hostname < pj.hostname
	})
}

// sortPlansPhase3 runs desired hosts before removals so new DNS exists before old gates come down.
func sortPlansPhase3(plans []hostPlan) {
	sort.Slice(plans, func(i, j int) bool {
		pi, pj := plans[i], plans[j]
		if (pi.want == nil) != (pj.want == nil) {
			return pi.want != nil
		}
		return pi.hostname < pj.hostname
	})
}
