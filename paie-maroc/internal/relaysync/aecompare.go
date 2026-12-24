package relaysync

import (
	"context"
	"encoding/hex"
	"time"
)

// DomainDigests returns the anti-entropy digest root of every entity of the
// given key domains held here ("domain/entity" → hex root): two postes that
// agree on a domain return the same map (no repair round starts).
func DomainDigests(ctx context.Context, state StoreState, domains ...string) (map[string]string, error) {
	wanted := map[string]bool{}
	for _, domain := range domains {
		wanted[domain] = true
	}
	set, err := computeDigest(ctx, state, 0, func(domain string) bool { return wanted[domain] }, time.Now())
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for domain, byEntity := range set.tree {
		for entity, digest := range byEntity {
			out[domain+"/"+entity] = hex.EncodeToString(digest.root[:])
		}
	}
	return out, nil
}
