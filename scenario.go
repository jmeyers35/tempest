package tempest

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"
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
	t          ScenarioT
	workflow   any
	name       string
	seed       uint64
	runs       int
	args       []any
	config     SimulatorConfig
	hasConfig  bool
	activities []activityRegistration
	behaviors  []activityBehaviorRegistration
	properties []Property
	registers  []func(*Simulator)
}

func NewScenario(t ScenarioT, workflow any) *Scenario {
	t.Helper()
	if workflow == nil {
		panic("workflow must not be nil")
	}

	return &Scenario{
		t:        t,
		workflow: workflow,
		name:     workflowName(workflow),
		runs:     1,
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
	s.t.Fatalf("scenario Run is implemented in a later task")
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
