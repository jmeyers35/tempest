package tempest

func deriveRunSeed(baseSeed uint64, runIndex int) uint64 {
	x := baseSeed + 0x9e3779b97f4a7c15 + uint64(runIndex)*0xbf58476d1ce4e5b9
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	if x == 0 {
		return 0x9e3779b97f4a7c15
	}
	return x
}
