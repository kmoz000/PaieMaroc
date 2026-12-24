package relaysync

import "sort"

// KnownMembers returns the group's members as of the engine's last refresh
// (made by the sync itself: session start, unknown author...), without any
// relay request. False when the engine is busy in a network round (the
// caller keeps what it had) or has not read the list yet.
func (engine *Engine) KnownMembers() ([]Member, bool) {
	if !engine.mu.TryLock() {
		return nil, false
	}
	defer engine.mu.Unlock()
	if len(engine.members) == 0 {
		return nil, false
	}
	out := make([]Member, 0, len(engine.members))
	for _, member := range engine.members {
		if verified, ok := engine.roster.Members[member.Kid]; ok {
			member = verified
		} else if member.Status != StatusPending {
			member.Status = "unverified"
		}
		out = append(out, member)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].JoinedAt < out[j].JoinedAt })
	return out, true
}
