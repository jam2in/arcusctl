package zk

func countHealthyServers(
	members map[int]member,
	probes []serverProbe,
) int {
	count := 0
	for _, probe := range probes {
		if _, inMembership := members[probe.MyID]; inMembership && probe.Err == nil {
			count++
		}
	}
	return count
}
