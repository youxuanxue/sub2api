package service

// tkKiroCandidateSafeBodyBytes leaves ~15% headroom below Kiro's 900 KiB
// serialized wire body ceiling (internal/integration/kiro maxPayloadBytes) so
// oversized requests prefer non-Kiro peers before hitting history truncation or
// HTTP 400 "prompt is too long".
const tkKiroCandidateSafeBodyBytes = 768 * 1024

// candidateKiroPayloadRank demotes Kiro accounts behind non-Kiro peers once the
// raw request body exceeds tkKiroCandidateSafeBodyBytes. Requests at or below
// the threshold return 0 for every account (no routing change), and when only
// Kiro accounts are eligible they remain selectable so Kiro's existing truncation
// and actionable 400 behavior is preserved.
func candidateKiroPayloadRank(bodyLen int, account *Account) int {
	if account != nil && account.IsKiro() && bodyLen > tkKiroCandidateSafeBodyBytes {
		return 1
	}
	return 0
}

// sortCandidatePoolByKiroPayloadRank stably partitions rank-0 (non-Kiro) paths
// strictly ahead of rank-1 (Kiro) paths when the request body exceeds
// tkKiroCandidateSafeBodyBytes. It runs immediately after candidatePathLess so
// payload safety outranks compatibility, count_tokens, preference, traffic
// profile, model routing, priority, and sticky affinity while preserving the
// existing candidatePathLess sentinel signature and relative order within each
// rank band.
func sortCandidatePoolByKiroPayloadRank(bodyLen int, pool []*candidateExecutionPath) {
	if bodyLen <= tkKiroCandidateSafeBodyBytes || len(pool) <= 1 {
		return
	}
	nonKiro := make([]*candidateExecutionPath, 0, len(pool))
	kiro := make([]*candidateExecutionPath, 0, len(pool))
	for _, path := range pool {
		if path != nil && candidateKiroPayloadRank(bodyLen, path.account) > 0 {
			kiro = append(kiro, path)
		} else {
			nonKiro = append(nonKiro, path)
		}
	}
	if len(nonKiro) == 0 || len(kiro) == 0 {
		return
	}
	copy(pool, nonKiro)
	copy(pool[len(nonKiro):], kiro)
}
