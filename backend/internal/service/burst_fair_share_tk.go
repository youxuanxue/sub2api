package service

import "sort"

const (
	tkBurstTierPrimaryShard = 0
	tkBurstTierSecondary    = 1
	tkBurstTierReserve      = 2
)

// tkBurstPartition is the shared tier assignment for a burst peer pool:
//   - Tier 0 (primary burst shard): ~half of burst subset rotated per caller
//   - Tier 1 (secondary burst subset): remaining burst accounts
//   - Tier 2 (interactive reserve band): accounts kept free of burst noise
//     unless all burst accounts are full/cooling/excluded (Fail-Open).
type tkBurstPartition struct {
	tiers map[int64]int
}

func (p *tkBurstPartition) tier(accountID int64) int {
	if p == nil {
		return tkBurstTierPrimaryShard
	}
	if tier, ok := p.tiers[accountID]; ok {
		return tier
	}
	return tkBurstTierSecondary
}

type tkBurstPartitionParams struct {
	minPoolSize     int
	reserveDivisor  int
	minReserveCount int
	minShardSize    int
}

func tkComputeBurstPartition(accountIDs []int64, callerID int64, params tkBurstPartitionParams) *tkBurstPartition {
	if len(accountIDs) < params.minPoolSize || callerID <= 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(accountIDs))
	unique := make([]int64, 0, len(accountIDs))
	for _, id := range accountIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) < params.minPoolSize {
		return nil
	}

	sort.Slice(unique, func(i, j int) bool {
		hi, hj := tkSplitMix64(uint64(unique[i])), tkSplitMix64(uint64(unique[j]))
		if hi != hj {
			return hi < hj
		}
		return unique[i] < unique[j]
	})

	reserveCount := (len(unique) + params.reserveDivisor - 1) / params.reserveDivisor
	if reserveCount < params.minReserveCount {
		reserveCount = params.minReserveCount
	}
	if reserveCount >= len(unique) {
		return nil
	}

	burstIDs := unique[:len(unique)-reserveCount]
	reserveIDs := unique[len(unique)-reserveCount:]

	shardSize := (len(burstIDs) + 1) / 2
	if shardSize < params.minShardSize {
		shardSize = params.minShardSize
	}
	if shardSize > len(burstIDs) {
		shardSize = len(burstIDs)
	}
	startIdx := int(tkSplitMix64(uint64(callerID)) % uint64(len(burstIDs)))

	tiers := make(map[int64]int, len(unique))
	for _, id := range reserveIDs {
		tiers[id] = tkBurstTierReserve
	}
	for _, id := range burstIDs {
		tiers[id] = tkBurstTierSecondary
	}
	for offset := range shardSize {
		id := burstIDs[(startIdx+offset)%len(burstIDs)]
		tiers[id] = tkBurstTierPrimaryShard
	}
	return &tkBurstPartition{tiers: tiers}
}

// tkSplitMix64 mixes an integer deterministically so account hashing is uniform,
// stateless across processes, and avoids ordering bias from auto-increment IDs.
func tkSplitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
