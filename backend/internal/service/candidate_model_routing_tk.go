package service

import (
	"slices"
	"strings"
)

// candidateModelRoutingRank applies explicit group-level model_routing rules
// (Group.ModelRoutingEnabled + Group.ModelRouting) on the CandidateRequest path.
//
// When the path's group enables model routing and a pattern matches the
// requested model, accounts explicitly listed for that pattern rank in tier 0
// while non-listed healthy accounts stay in tier 1 as seamless automatic
// fallback when all routed accounts are full or unavailable.
//
// When routing is disabled, empty, or no rule matches the model, all paths
// return 0 so normal priority and load-balance ordering is preserved unchanged.
func candidateModelRoutingRank(path *candidateExecutionPath) int {
	if path == nil || path.group == nil || path.account == nil {
		return 0
	}
	if !path.group.ModelRoutingEnabled || len(path.group.ModelRouting) == 0 {
		return 0
	}
	model := strings.TrimSpace(path.model)
	if model == "" {
		return 0
	}
	routedIDs := path.group.GetRoutingAccountIDs(model)
	if len(routedIDs) == 0 {
		return 0
	}
	if slices.Contains(routedIDs, path.account.ID) {
		return 0
	}
	return 1
}
