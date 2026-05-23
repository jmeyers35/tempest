package tempest

import (
	"fmt"
)

type Trace struct {
	ActivityCalls []ActivityCall
	Faults        []FaultRecord
	Events        []EventRecord
}

type RunResult struct {
	ScenarioName  string
	RunIndex      int
	BaseSeed      uint64
	Seed          uint64
	Args          []any
	WorkflowName  string
	WorkflowError error
	Trace         Trace

	workflowResult func(valuePtr any) error
}

func (r RunResult) WorkflowResult(valuePtr any) error {
	if r.workflowResult == nil {
		return fmt.Errorf("workflow result is unavailable")
	}
	return r.workflowResult(valuePtr)
}

type TypedRunResult[T any] struct {
	RunResult
	Result T
}

type Property interface {
	Name() string
	Check(run RunResult) error
}

type propertyFunc struct {
	name  string
	check func(RunResult) error
}

func RunProperty(name string, check func(RunResult) error) Property {
	if name == "" {
		panic("property name must not be empty")
	}
	if check == nil {
		panic("property check must not be nil")
	}
	return propertyFunc{name: name, check: check}
}

func ResultProperty[T any](name string, check func(TypedRunResult[T]) error) Property {
	if check == nil {
		panic("property check must not be nil")
	}
	return RunProperty(name, func(run RunResult) error {
		if run.WorkflowError != nil {
			return fmt.Errorf("workflow returned error before result property %q could run: %w", name, run.WorkflowError)
		}

		var result T
		if err := run.WorkflowResult(&result); err != nil {
			return err
		}

		return check(TypedRunResult[T]{RunResult: run, Result: result})
	})
}

func (p propertyFunc) Name() string {
	return p.name
}

func (p propertyFunc) Check(run RunResult) error {
	return p.check(run)
}

func defaultNoWorkflowErrorProperty() Property {
	return RunProperty("workflow completes without error", func(run RunResult) error {
		if run.WorkflowError != nil {
			return run.WorkflowError
		}
		return nil
	})
}
