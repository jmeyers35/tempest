package tempest

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	sim "github.com/jmeyers35/tempest/pkg/simulator"
)

type ScenarioT interface {
	testing.TB
	Run(name string, f func(*testing.T)) bool
}

type activityRegistration struct {
	activity any
}

type activityBehaviorRegistration struct {
	activity any
	behavior ActivityBehavior
}

type Scenario struct {
	t            ScenarioT
	workflow     any
	name         string
	workflowName string
	seed         uint64
	runs         int
	args         []any
	config       SimulatorConfig
	hasConfig    bool
	activities   []activityRegistration
	behaviors    []activityBehaviorRegistration
	properties   []Property
	registers    []func(*Simulator)
}

func NewScenario(t ScenarioT, workflow any) *Scenario {
	t.Helper()
	if workflow == nil {
		panic("workflow must not be nil")
	}

	wfName := workflowName(workflow)
	return &Scenario{
		t:            t,
		workflow:     workflow,
		name:         wfName,
		workflowName: wfName,
		runs:         1,
	}
}

func (s *Scenario) WithName(name string) *Scenario {
	s.t.Helper()
	if name == "" {
		panic("scenario name must not be empty")
	}
	s.name = name
	return s
}

func (s *Scenario) WithSeed(seed uint64) *Scenario {
	s.t.Helper()
	s.seed = seed
	return s
}

func (s *Scenario) WithRuns(runs int) *Scenario {
	s.t.Helper()
	if runs <= 0 {
		panic("scenario runs must be greater than zero")
	}
	s.runs = runs
	return s
}

func (s *Scenario) WithArgs(args ...any) *Scenario {
	s.t.Helper()
	s.args = append([]any(nil), args...)
	return s
}

func (s *Scenario) WithConfig(config SimulatorConfig) *Scenario {
	s.t.Helper()
	s.config = config
	s.hasConfig = true
	return s
}

func (s *Scenario) WithActivity(activity any) *Scenario {
	s.t.Helper()
	if activity == nil {
		panic("activity must not be nil")
	}
	s.activities = append(s.activities, activityRegistration{activity: activity})
	return s
}

func (s *Scenario) WithActivityBehavior(activity any, behavior ActivityBehavior) *Scenario {
	s.t.Helper()
	if activity == nil {
		panic("activity must not be nil")
	}
	s.behaviors = append(s.behaviors, activityBehaviorRegistration{activity: activity, behavior: behavior})
	return s
}

func (s *Scenario) WithProperty(property Property) *Scenario {
	s.t.Helper()
	if property == nil {
		panic("property must not be nil")
	}
	s.properties = append(s.properties, property)
	return s
}

func (s *Scenario) WithRegister(register func(*Simulator)) *Scenario {
	s.t.Helper()
	if register == nil {
		panic("register function must not be nil")
	}
	s.registers = append(s.registers, register)
	return s
}

func (s *Scenario) Run() {
	s.t.Helper()
	baseSeed := scenarioBaseSeed(s.seed)
	properties := s.properties
	if len(properties) == 0 {
		properties = []Property{defaultNoWorkflowErrorProperty()}
	}

	for runIndex := 0; runIndex < s.runs; runIndex++ {
		runIndex := runIndex
		runSeed := deriveRunSeed(baseSeed, runIndex)
		subtestName := fmt.Sprintf("run-%03d_seed-%d", runIndex, runSeed)

		ok := s.t.Run(subtestName, func(t *testing.T) {
			t.Helper()
			runResult, err := s.executeRun(t, runIndex, baseSeed, runSeed)
			if err != nil {
				t.Fatalf("%s", formatFailureReport(runResult, err))
			}

			for _, property := range properties {
				if err := property.Check(runResult); err != nil {
					wrapped := fmt.Errorf("property %q failed: %w", property.Name(), err)
					t.Fatalf("%s", formatFailureReport(runResult, wrapped))
				}
			}
		})
		if !ok {
			return
		}
	}
}

func (s *Scenario) executeRun(t *testing.T, runIndex int, baseSeed uint64, runSeed uint64) (RunResult, error) {
	t.Helper()

	config := DefaultConfig()
	if s.hasConfig {
		config = s.config
	}
	config.Seed = runSeed

	simulator, err := sim.NewWithConfig(config)
	if err != nil {
		return s.emptyRunResult(runIndex, baseSeed, runSeed), err
	}

	simulator.RegisterWorkflow(s.workflow)
	for _, activity := range s.activities {
		simulator.RegisterActivity(activity.activity)
	}
	for _, behavior := range s.behaviors {
		if err := simulator.RegisterActivityWithBehavior(behavior.activity, behavior.behavior); err != nil {
			return s.runResultFromSimulator(simulator, runIndex, baseSeed, runSeed), err
		}
	}
	for _, register := range s.registers {
		register(simulator)
	}

	runErr := simulator.Run(s.workflow, s.args...)
	workflowErr := simulator.WorkflowError()
	if runErr != nil {
		if workflowErr == nil || workflowErrorIsHarnessFailure(workflowErr) {
			return s.runResultFromSimulator(simulator, runIndex, baseSeed, runSeed), runErr
		}
	}

	return s.runResultFromSimulator(simulator, runIndex, baseSeed, runSeed), nil
}

func (s *Scenario) emptyRunResult(runIndex int, baseSeed uint64, runSeed uint64) RunResult {
	return RunResult{
		ScenarioName: s.name,
		RunIndex:     runIndex,
		BaseSeed:     baseSeed,
		Seed:         runSeed,
		Args:         append([]any(nil), s.args...),
		WorkflowName: s.workflowName,
	}
}

func (s *Scenario) runResultFromSimulator(simulator *Simulator, runIndex int, baseSeed uint64, runSeed uint64) RunResult {
	result := s.emptyRunResult(runIndex, baseSeed, runSeed)
	result.WorkflowError = simulator.WorkflowError()
	result.Trace = Trace{
		ActivityCalls: simulator.GetActivityCalls(),
		Faults:        simulator.GetFaultHistory(),
		Events:        simulator.GetEventHistory(),
	}
	result.workflowResult = simulator.WorkflowResult
	return result
}

func workflowErrorIsHarnessFailure(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "no activity is registered for taskqueue")
}

func workflowName(workflow any) string {
	value := reflect.ValueOf(workflow)
	if !value.IsValid() || value.Kind() != reflect.Func {
		return fmt.Sprintf("%T", workflow)
	}
	if fn := runtime.FuncForPC(value.Pointer()); fn != nil {
		return fn.Name()
	}
	return value.Type().String()
}

func scenarioBaseSeed(seed uint64) uint64 {
	if seed != 0 {
		return seed
	}
	return uint64(time.Now().UnixNano())
}
