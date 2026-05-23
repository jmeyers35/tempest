package tempest

import sim "github.com/jmeyers35/tempest/pkg/simulator"

type ActivityBehavior = sim.ActivityBehavior
type ActivityCall = sim.ActivityCall
type EventRecord = sim.EventRecord
type EventType = sim.EventType
type FaultConfig = sim.FaultConfig
type FaultRecord = sim.FaultRecord
type FaultType = sim.FaultType
type Simulator = sim.Simulator
type SimulatorConfig = sim.SimulatorConfig

const MAX_TICKS = sim.MAX_TICKS

func DefaultConfig() SimulatorConfig {
	return sim.DefaultConfig()
}
