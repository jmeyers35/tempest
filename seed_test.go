package tempest

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeriveRunSeedIsDeterministic(t *testing.T) {
	seed := deriveRunSeed(12345, 7)

	require.Equal(t, seed, deriveRunSeed(12345, 7))
}

func TestDeriveRunSeedVariesByRunIndex(t *testing.T) {
	seed0 := deriveRunSeed(12345, 0)
	seed1 := deriveRunSeed(12345, 1)

	require.NotEqual(t, seed0, seed1)
}

func TestDeriveRunSeedVariesByBaseSeed(t *testing.T) {
	seed0 := deriveRunSeed(12345, 0)
	seed1 := deriveRunSeed(67890, 0)

	require.NotEqual(t, seed0, seed1)
}

func TestDefaultConfigIsAvailableFromRootPackage(t *testing.T) {
	config := DefaultConfig()

	require.NotZero(t, config.TickIncrement)
	require.NotZero(t, config.MaxTicks)
}
