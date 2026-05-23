package simulator

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"sync"
	"time"

	"github.com/stretchr/testify/mock"
	enumspb "go.temporal.io/api/enums/v1"
	sdkactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// MAX_TICKS sets an upper bound on the number of ticks we'll execute in our main loop
// so we don't simulate unnecessarily long for infinitely-running workflows.
const MAX_TICKS = 1_000_000

// FaultConfig configures fault injection behavior
type FaultConfig struct {
	Type        FaultType
	Probability float64
	MinDelay    time.Duration
	MaxDelay    time.Duration
	ErrorMsg    string
}

// SimulatorConfig holds configuration for the simulator
type SimulatorConfig struct {
	Seed               uint64
	TickIncrement      time.Duration
	MaxTicks           int
	FailureProbability float64       // Probability of random failures
	EnableEventJitter  bool          // Add small random delays to events
	FaultConfigs       []FaultConfig // Fault injection configurations
}

// DefaultConfig returns a default configuration
func DefaultConfig() SimulatorConfig {
	return SimulatorConfig{
		Seed:               0, // Will use current time if 0
		TickIncrement:      1 * time.Minute,
		MaxTicks:           MAX_TICKS,
		FailureProbability: 0.0,
		EnableEventJitter:  false,
		FaultConfigs:       []FaultConfig{},
	}
}

// ActivityBehavior defines how an activity should behave during simulation
type ActivityBehavior struct {
	Name         string
	FailureRate  float64
	TimeoutRate  float64
	MinLatency   time.Duration
	MaxLatency   time.Duration
	CustomErrors []error
	ShouldPanic  bool
	ReturnValue  any
	ErrorOnly    bool // If true, activity returns only error; if false, returns (result, error)
}

// ActivityCall represents a call to an activity during simulation
type ActivityCall struct {
	Name      string
	Args      []any
	Timestamp time.Time
	Result    any
	Error     error
	Latency   time.Duration
}

type Simulator struct {
	prng        *rand.Rand
	testenv     *testsuite.TestWorkflowEnvironment
	wfTestSuite testsuite.WorkflowTestSuite

	config        SimulatorConfig
	tickIncrement time.Duration
	invariants    map[string][]Invariant
	eventQueue    *EventQueue
	currentTime   time.Time
	startTime     time.Time
	ticks         int
	runErr        error
	seed          uint64
	wfStarted     chan struct{}
	wfCompleted   chan struct{}

	// Reproducibility tracking
	randomCallCount uint64
	eventHistory    []EventRecord

	// Activity management
	activityBehaviors       map[string]ActivityBehavior
	activityImplementations map[string]any
	activityMocksSetup      bool
	activityCalls           []ActivityCall
	activityCallsMu         sync.Mutex

	// Fault injection
	faultInjector *FaultInjector
}

// EventRecord tracks events for reproducibility
type EventRecord struct {
	Tick      int
	Timestamp time.Time
	Type      EventType
	Details   string
}

// FaultRecord tracks injected faults for analysis
type FaultRecord struct {
	Tick      int
	Timestamp time.Time
	Type      FaultType
	Target    string // Activity name, workflow ID, etc.
	Details   string
}

func New(seed uint64) (*Simulator, error) {
	return NewWithConfig(SimulatorConfig{
		Seed:          seed,
		TickIncrement: 1 * time.Minute,
		MaxTicks:      MAX_TICKS,
	})
}

// NewWithConfig creates a new simulator with custom configuration
func NewWithConfig(config SimulatorConfig) (*Simulator, error) {
	if config.Seed == 0 {
		config.Seed = uint64(time.Now().UnixNano())
	}
	if config.TickIncrement == 0 {
		config.TickIncrement = 1 * time.Minute
	}
	if config.MaxTicks == 0 {
		config.MaxTicks = MAX_TICKS
	}
	rng := rand.New(rand.NewPCG(config.Seed, config.Seed))
	sim := &Simulator{
		prng:                    rng,
		config:                  config,
		invariants:              make(map[string][]Invariant),
		eventQueue:              NewEventQueue(),
		startTime:               time.Unix(0, 0).UTC(),
		currentTime:             time.Unix(0, 0).UTC(),
		seed:                    config.Seed,
		tickIncrement:           config.TickIncrement,
		wfStarted:               make(chan struct{}),
		wfCompleted:             make(chan struct{}),
		randomCallCount:         0,
		eventHistory:            make([]EventRecord, 0),
		activityBehaviors:       make(map[string]ActivityBehavior),
		activityImplementations: make(map[string]any),
		activityCalls:           make([]ActivityCall, 0),
	}

	// Initialize fault injector after sim is created to avoid circular reference
	sim.faultInjector = NewFaultInjector(&simulatorRNG{rng: rng, counter: &sim.randomCallCount})
	sim.testenv = sim.wfTestSuite.NewTestWorkflowEnvironment()
	sim.testenv.SetStartTime(sim.startTime)
	// main test loop will timeout if it's blocked for 3s by default; that may happen as we're ticking time
	// so we bump it. See: internal_workflow_testsuite.go:944 in temporal go-sdk
	sim.testenv.SetTestTimeout(1 * time.Hour)
	// Add fault configs from the simulator config
	for _, faultConfig := range config.FaultConfigs {
		if err := sim.faultInjector.AddFaultConfig(faultConfig); err != nil {
			return nil, fmt.Errorf("failed to initialize simulator with fault config: %w", err)
		}
	}

	return sim, nil
}

// simulatorRNG wraps the simulator's RNG to implement RandomGenerator interface
type simulatorRNG struct {
	rng     *rand.Rand
	counter *uint64
}

func (s *simulatorRNG) Float64() float64 {
	*s.counter++
	return s.rng.Float64()
}

func (s *simulatorRNG) IntN(n int) int {
	*s.counter++
	return s.rng.IntN(n)
}

func (s *simulatorRNG) Int64N(n int64) int64 {
	*s.counter++
	return s.rng.Int64N(n)
}

func (s *Simulator) RegisterWorkflow(wf any) {
	s.testenv.RegisterWorkflow(wf)
}

func (s *Simulator) RegisterActivity(activity any) {
	s.testenv.RegisterActivity(activity)
}

// RegisterActivityBehavior defines how an activity should behave during simulation
func (s *Simulator) RegisterActivityBehavior(behavior ActivityBehavior) {
	s.activityBehaviors[behavior.Name] = behavior
}

// RegisterActivityWithBehavior registers an activity with specific failure behavior
func (s *Simulator) RegisterActivityWithBehavior(activity any, behavior ActivityBehavior) error {
	// The behavior.Name should match what the workflow calls (e.g., "ValidateCustomer")
	if behavior.Name == "" {
		return fmt.Errorf("behavior.Name must be set to match the string used in workflow.ExecuteActivity()")
	}

	// Validate activity function signature
	if err := s.validateActivitySignature(activity); err != nil {
		return fmt.Errorf("invalid activity signature for %s: %w", behavior.Name, err)
	}

	if err := validateActivityBehaviorLatency(behavior); err != nil {
		return err
	}

	activityType := reflect.TypeOf(activity)
	if behaviorHasPositiveLatency(behavior) && !activityFirstParameterIsContextContext(activityType) {
		return fmt.Errorf("virtual activity latency requires context.Context as first argument for %s, got %s", behavior.Name, activityType.In(0))
	}

	if err := s.validateActivityReturns(behavior.Name, activityType); err != nil {
		return err
	}

	// Register behavior for simulation.
	s.activityBehaviors[behavior.Name] = behavior
	s.activityImplementations[behavior.Name] = activity
	s.activityMocksSetup = false

	// Register the activity under the behavior name. This allows workflows to call
	// string activity names that differ from the Go function name while still using
	// the upstream SDK's public test-environment mocking seam. The matching mock is
	// installed later, immediately before Run, so callers can register multiple
	// behavior activities before any OnActivity calls are created.
	s.testenv.RegisterActivityWithOptions(activity, sdkactivity.RegisterOptions{Name: behavior.Name})

	return nil
}

// validateActivitySignature ensures the activity function has a valid signature
func (s *Simulator) validateActivitySignature(activity any) error {
	activityType := reflect.TypeOf(activity)
	if activityType.Kind() != reflect.Func {
		return fmt.Errorf("activity must be a function, got %s", activityType.Kind())
	}

	if activityType.NumIn() == 0 {
		return fmt.Errorf("activity must accept at least context.Context as first parameter")
	}

	// First parameter should be context-like
	firstParam := activityType.In(0)
	if !s.isContextType(firstParam) {
		return fmt.Errorf("first parameter must be context.Context or workflow.Context, got %s", firstParam)
	}

	return nil
}

func validateActivityBehaviorLatency(behavior ActivityBehavior) error {
	if behavior.MinLatency < 0 || behavior.MaxLatency < 0 {
		return fmt.Errorf("activity latency must be non-negative")
	}

	if behavior.MinLatency > behavior.MaxLatency {
		return fmt.Errorf("minimum activity latency (%v) cannot be greater than maximum activity latency (%v)", behavior.MinLatency, behavior.MaxLatency)
	}

	if behaviorHasPositiveLatency(behavior) && behavior.ShouldPanic {
		return fmt.Errorf("virtual activity latency for %s does not support ShouldPanic", behavior.Name)
	}

	if behaviorHasPositiveLatency(behavior) && !behaviorHasGuaranteedModeledOutcome(behavior) {
		return fmt.Errorf("virtual activity latency for %s requires modeled behavior; real activity fallback with latency is unsupported", behavior.Name)
	}

	return nil
}

func behaviorHasPositiveLatency(behavior ActivityBehavior) bool {
	return behavior.MinLatency > 0 || behavior.MaxLatency > 0
}

func behaviorHasGuaranteedModeledOutcome(behavior ActivityBehavior) bool {
	return behavior.ReturnValue != nil ||
		behavior.ErrorOnly ||
		behavior.FailureRate >= 1 ||
		behavior.TimeoutRate >= 1
}

func activityFirstParameterIsContextContext(activityType reflect.Type) bool {
	contextType := reflect.TypeOf((*context.Context)(nil)).Elem()
	firstParam := activityType.In(0)
	return firstParam.AssignableTo(contextType) || firstParam.Implements(contextType)
}

func (s *Simulator) isContextType(t reflect.Type) bool {
	// Check for context.Context or workflow.Context
	return t.String() == "context.Context" ||
		t.String() == "workflow.Context" ||
		(t.Kind() == reflect.Interface && t.Name() == "Context")
}

// setupDynamicActivityMock creates a type-safe mock based on the activity signature.
func (s *Simulator) setupDynamicActivityMock(activityName string, behavior ActivityBehavior, activity any) error {
	activityType := reflect.TypeOf(activity)
	if err := s.validateActivityReturns(activityName, activityType); err != nil {
		return err
	}

	// Create mock arguments based on function signature.
	mockArgs := make([]any, activityType.NumIn())
	for i := range mockArgs {
		mockArgs[i] = mock.Anything
	}

	replacement := reflect.MakeFunc(activityType, func(args []reflect.Value) []reflect.Value {
		call := ActivityCall{
			Name:      activityName,
			Args:      activityArgs(args),
			Timestamp: s.testenv.Now().UTC(),
			Latency:   s.simulatedActivityLatency(behavior),
		}
		if call.Latency == 0 {
			defer func() {
				s.recordActivityCall(call)
			}()
		}

		returns := s.activityBehaviorReturns(activityName, behavior, activity, args, &call)
		if call.Latency > 0 {
			return s.delayedActivityCompletion(activityType, args, returns, &call)
		}
		return returns
	})

	call := s.testenv.OnActivity(activityName, mockArgs...)
	call.Return(replacement.Interface())

	return nil
}

func (s *Simulator) validateActivityReturns(activityName string, activityType reflect.Type) error {
	numOut := activityType.NumOut()
	if numOut == 0 {
		return fmt.Errorf("activity %s must return at least error", activityName)
	}

	if !activityType.Out(numOut - 1).Implements(reflect.TypeOf((*error)(nil)).Elem()) {
		return fmt.Errorf("activity %s must return error as last return value", activityName)
	}

	return nil
}

func activityArgs(args []reflect.Value) []any {
	if len(args) <= 1 {
		return nil
	}

	activityArgs := make([]any, 0, len(args)-1)
	for _, arg := range args[1:] {
		activityArgs = append(activityArgs, arg.Interface())
	}
	return activityArgs
}

func (s *Simulator) simulatedActivityLatency(behavior ActivityBehavior) time.Duration {
	if behavior.MinLatency == 0 && behavior.MaxLatency == 0 {
		return 0
	}
	return s.RandomDuration(behavior.MinLatency, behavior.MaxLatency)
}

func (s *Simulator) delayedActivityCompletion(activityType reflect.Type, args []reflect.Value, returns []reflect.Value, call *ActivityCall) []reflect.Value {
	ctx, ok := args[0].Interface().(context.Context)
	if !ok {
		panic(fmt.Sprintf("virtual activity latency requires context.Context as first argument, got %s", args[0].Type()))
	}

	activityInfo := sdkactivity.GetInfo(ctx)
	taskToken := activityInfo.TaskToken
	result := activityResult(returns)
	err := returnedError(returns)
	recordOnce := &sync.Once{}

	s.schedulePendingActivityTimeoutEmulation(activityInfo, taskToken, call, recordOnce)

	s.testenv.RegisterDelayedCallback(func() {
		recordOnce.Do(func() {
			call.Result = result
			call.Error = err
			s.recordActivityCall(*call)
		})
		_ = s.testenv.CompleteActivity(taskToken, result, err)
	}, call.Latency)

	return pendingActivityReturns(activityType)
}

// schedulePendingActivityTimeoutEmulation mirrors Temporal server activity timeout handling for
// mocked activities that return activity.ErrResultPending. The SDK test environment does not
// drive the workflow-visible timeout path for these pending async completions before a delayed
// CompleteActivity callback, so Tempest emulates the first timeout that would fire before latency.
func (s *Simulator) schedulePendingActivityTimeoutEmulation(activityInfo sdkactivity.Info, taskToken []byte, call *ActivityCall, recordOnce *sync.Once) {
	timeoutDelay, timeoutType, ok := pendingActivityTimeoutBeforeLatency(activityInfo, call.Latency)
	if !ok {
		return
	}

	timeoutErr := temporal.NewTimeoutError(timeoutType, errors.New("simulated activity timeout"))
	s.testenv.RegisterDelayedCallback(func() {
		recordOnce.Do(func() {
			call.Result = nil
			call.Error = timeoutErr
			s.recordActivityCall(*call)
		})
		_ = s.testenv.CompleteActivity(taskToken, nil, timeoutErr)
	}, timeoutDelay)
}

type pendingActivityTimeout struct {
	delay       time.Duration
	timeoutType enumspb.TimeoutType
}

func (timeout *pendingActivityTimeout) consider(delay time.Duration, timeoutType enumspb.TimeoutType) {
	if delay <= 0 {
		return
	}
	if timeout.delay == 0 || delay < timeout.delay {
		timeout.delay = delay
		timeout.timeoutType = timeoutType
	}
}

func pendingActivityTimeoutBeforeLatency(activityInfo sdkactivity.Info, latency time.Duration) (time.Duration, enumspb.TimeoutType, bool) {
	var timeout pendingActivityTimeout
	timeout.consider(activityInfo.StartToCloseTimeout, enumspb.TIMEOUT_TYPE_START_TO_CLOSE)
	timeout.consider(activityInfo.ScheduleToCloseTimeout, enumspb.TIMEOUT_TYPE_SCHEDULE_TO_CLOSE)
	timeout.consider(activityInfo.HeartbeatTimeout, enumspb.TIMEOUT_TYPE_HEARTBEAT)

	if timeout.delay <= 0 || latency <= timeout.delay {
		return 0, enumspb.TIMEOUT_TYPE_UNSPECIFIED, false
	}

	return timeout.delay, timeout.timeoutType, true
}

func pendingActivityReturns(activityType reflect.Type) []reflect.Value {
	numOut := activityType.NumOut()
	returns := make([]reflect.Value, numOut)
	for i := range numOut - 1 {
		returns[i] = reflect.Zero(activityType.Out(i))
	}
	returns[numOut-1] = reflect.ValueOf(sdkactivity.ErrResultPending)
	return returns
}

func (s *Simulator) activityBehaviorReturns(activityName string, behavior ActivityBehavior, activity any, args []reflect.Value, call *ActivityCall) []reflect.Value {
	activityType := reflect.TypeOf(activity)

	if err := s.faultInjector.GetActivityFault(activityName); err != nil {
		call.Error = err
		return errorActivityReturns(activityType, err)
	}

	if behavior.ShouldPanic {
		panic(fmt.Sprintf("simulated panic in activity %s", activityName))
	}

	if behavior.TimeoutRate > 0 && s.Random() < behavior.TimeoutRate {
		err := temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, errors.New("simulated activity timeout"))
		call.Error = err
		s.faultInjector.recordFault(FaultActivityTimeout, activityName, "Simulated activity timeout")
		return errorActivityReturns(activityType, err)
	}

	if behavior.FailureRate > 0 && s.Random() < behavior.FailureRate {
		err := s.activityFailureError(behavior)
		call.Error = err
		s.faultInjector.recordFault(FaultActivityError, activityName, fmt.Sprintf("Simulated activity failure: %v", err))
		return errorActivityReturns(activityType, err)
	}

	if behavior.ReturnValue != nil || behavior.ErrorOnly {
		returns := successActivityReturns(activityType, behavior.ReturnValue)
		call.Result = activityResult(returns)
		return returns
	}

	returns := reflect.ValueOf(activity).Call(args)
	call.Result = activityResult(returns)
	if err := returnedError(returns); err != nil {
		call.Error = err
	}
	return returns
}

func (s *Simulator) activityFailureError(behavior ActivityBehavior) error {
	if len(behavior.CustomErrors) == 0 {
		return errors.New("simulated activity failure")
	}
	return behavior.CustomErrors[s.RandomInt(len(behavior.CustomErrors))]
}

func successActivityReturns(activityType reflect.Type, returnValue any) []reflect.Value {
	numOut := activityType.NumOut()
	returns := make([]reflect.Value, numOut)
	for i := range numOut - 1 {
		returns[i] = valueForReturn(activityType.Out(i), returnValue)
	}
	returns[numOut-1] = reflect.Zero(activityType.Out(numOut - 1))
	return returns
}

func errorActivityReturns(activityType reflect.Type, err error) []reflect.Value {
	numOut := activityType.NumOut()
	returns := make([]reflect.Value, numOut)
	for i := range numOut - 1 {
		returns[i] = reflect.Zero(activityType.Out(i))
	}
	returns[numOut-1] = reflect.ValueOf(err)
	return returns
}

func valueForReturn(returnType reflect.Type, returnValue any) reflect.Value {
	if returnValue == nil {
		return reflect.Zero(returnType)
	}

	value := reflect.ValueOf(returnValue)
	if value.Type().AssignableTo(returnType) {
		return value
	}
	if value.Type().ConvertibleTo(returnType) {
		return value.Convert(returnType)
	}
	return reflect.Zero(returnType)
}

func activityResult(returns []reflect.Value) any {
	if len(returns) <= 1 {
		return nil
	}
	return returns[0].Interface()
}

func returnedError(returns []reflect.Value) error {
	if len(returns) == 0 {
		return nil
	}

	last := returns[len(returns)-1]
	if last.IsNil() {
		return nil
	}
	return last.Interface().(error)
}

func (s *Simulator) recordActivityCall(call ActivityCall) {
	s.activityCallsMu.Lock()
	defer s.activityCallsMu.Unlock()
	s.activityCalls = append(s.activityCalls, call)
}

// GetActivityCalls returns the history of activity calls.
func (s *Simulator) GetActivityCalls() []ActivityCall {
	s.activityCallsMu.Lock()
	defer s.activityCallsMu.Unlock()

	calls := make([]ActivityCall, len(s.activityCalls))
	copy(calls, s.activityCalls)
	return calls
}

func (s *Simulator) RegisterInvariant(wf any, invariant Invariant) {
	name := name(wf)
	invariants, ok := s.invariants[name]
	if !ok {
		invariants = make([]Invariant, 0)
	}
	invariants = append(invariants, invariant)
	s.invariants[name] = invariants
}

func (s *Simulator) SetTickDuration(d time.Duration) {
	s.tickIncrement = d
	s.config.TickIncrement = d
}

func (s *Simulator) setupActivityBehaviorMocks() error {
	if s.activityMocksSetup {
		return nil
	}

	for activityName, activity := range s.activityImplementations {
		behavior := s.activityBehaviors[activityName]
		if err := s.setupDynamicActivityMock(activityName, behavior, activity); err != nil {
			return fmt.Errorf("failed to setup activity mock for %s: %w", activityName, err)
		}
	}

	s.activityMocksSetup = true
	return nil
}

// GetSeed returns the seed used for this simulation
func (s *Simulator) GetSeed() uint64 {
	return s.seed
}

// GetRandomCallCount returns the number of random calls made
func (s *Simulator) GetRandomCallCount() uint64 {
	return s.randomCallCount
}

// WorkflowResult decodes the completed workflow result into valuePtr.
func (s *Simulator) WorkflowResult(valuePtr any) error {
	return s.testenv.GetWorkflowResult(valuePtr)
}

// WorkflowError returns the completed workflow error, if any.
func (s *Simulator) WorkflowError() error {
	return s.testenv.GetWorkflowError()
}

// GetEventHistory returns the history of events.
func (s *Simulator) GetEventHistory() []EventRecord {
	events := make([]EventRecord, len(s.eventHistory))
	copy(events, s.eventHistory)
	return events
}

// GetFaultHistory returns the history of injected faults
func (s *Simulator) GetFaultHistory() []FaultRecord {
	return s.faultInjector.GetFaultHistory()
}

// AddFaultConfig adds a fault injection configuration
func (s *Simulator) AddFaultConfig(config FaultConfig) error {
	s.config.FaultConfigs = append(s.config.FaultConfigs, config)
	return s.faultInjector.AddFaultConfig(config)
}

// InjectActivityFault manually injects a fault for a specific activity
func (s *Simulator) InjectActivityFault(activityName string, err error) {
	s.faultInjector.InjectActivityFault(activityName, err)
}

// InjectNetworkDelay manually injects a network delay
func (s *Simulator) InjectNetworkDelay(target string, delay time.Duration) error {
	return s.faultInjector.InjectNetworkDelay(target, delay)
}

// Random returns a random float64 [0.0, 1.0) - tracked for reproducibility
func (s *Simulator) Random() float64 {
	s.randomCallCount++
	return s.prng.Float64()
}

// RandomInt returns a random integer [0, n) - tracked for reproducibility
func (s *Simulator) RandomInt(n int) int {
	s.randomCallCount++
	return s.prng.IntN(n)
}

// RandomDuration returns a random duration between min and max
func (s *Simulator) RandomDuration(min, max time.Duration) time.Duration {
	s.randomCallCount++
	if min >= max {
		return min
	}
	diff := max - min
	randomNanos := s.prng.Int64N(int64(diff))
	return min + time.Duration(randomNanos)
}

// ShouldInjectFailure returns true if a failure should be injected based on configured probability
func (s *Simulator) ShouldInjectFailure() bool {
	if s.config.FailureProbability <= 0 {
		return false
	}
	return s.Random() < s.config.FailureProbability
}

// validateWorkflowInputs validates that the workflow signature matches provided inputs
func (s *Simulator) validateWorkflowInputs(wf any, input []any) error {
	wfType := reflect.TypeOf(wf)

	// Ensure wf is a function
	if wfType.Kind() != reflect.Func {
		return fmt.Errorf("workflow must be a function, got %s", wfType.Kind())
	}

	// Calculate expected number of input parameters
	// First parameter should be workflow.Context, remaining are user inputs
	numParams := wfType.NumIn()
	if numParams == 0 {
		return fmt.Errorf("workflow must accept at least workflow.Context as first parameter")
	}

	expectedInputs := numParams - 1 // subtract workflow.Context parameter
	actualInputs := len(input)

	if actualInputs != expectedInputs {
		return fmt.Errorf("workflow expects %d input parameters, got %d", expectedInputs, actualInputs)
	}

	// Type-check input parameters against workflow signature
	for i, inp := range input {
		paramIndex := i + 1 // +1 to skip workflow.Context
		expectedType := wfType.In(paramIndex)
		actualType := reflect.TypeOf(inp)

		if !actualType.AssignableTo(expectedType) {
			return fmt.Errorf("parameter %d type mismatch: expected %s, got %s",
				i, expectedType, actualType)
		}
	}

	return nil
}

// scheduleEvent adds an event to the simulation queue
func (s *Simulator) scheduleEvent(event *Event) {
	s.eventQueue.Push(event)
}

// Run executes the workflow and schedules deterministic simulator ticks through
// Temporal's upstream test environment callbacks.
func (s *Simulator) Run(wf any, input ...any) error {
	if err := s.validateWorkflowInputs(wf, input); err != nil {
		return fmt.Errorf("workflow validation failed: %w", err)
	}

	if err := s.setupActivityBehaviorMocks(); err != nil {
		return err
	}

	s.ticks = 0
	s.runErr = nil
	s.eventQueue = NewEventQueue()
	s.eventHistory = s.eventHistory[:0]
	s.activityCallsMu.Lock()
	s.activityCalls = s.activityCalls[:0]
	s.activityCallsMu.Unlock()
	s.currentTime = s.startTime
	s.wfStarted = make(chan struct{})
	s.wfCompleted = make(chan struct{})

	s.scheduleNextTickCallback(wf)

	s.recordEvent(EventWorkflowStart, s.startTime, "Workflow execution started")
	s.testenv.ExecuteWorkflow(wf, input...)
	close(s.wfStarted)
	close(s.wfCompleted)

	if s.runErr != nil {
		return s.runErr
	}

	if workflowErr := s.testenv.GetWorkflowError(); workflowErr != nil {
		return workflowErr
	}

	s.currentTime = s.testenv.Now().UTC()
	if err := s.checkInvariants(wf); err != nil {
		return fmt.Errorf("invariant check failed after workflow completion: %w", err)
	}

	return nil
}

func (s *Simulator) scheduleNextTickCallback(wf any) {
	maxTicks := s.config.MaxTicks
	if maxTicks <= 0 {
		maxTicks = MAX_TICKS
	}

	nextTick := s.ticks + 1
	if nextTick > maxTicks || s.runErr != nil {
		return
	}

	s.testenv.RegisterDelayedCallback(func() {
		if s.runErr != nil || s.testenv.IsWorkflowCompleted() {
			return
		}

		s.ticks = nextTick
		s.currentTime = s.startTime.Add(time.Duration(s.ticks) * s.tickIncrement)
		s.recordEvent(EventTick, s.currentTime, fmt.Sprintf("Tick %d processed at %v", s.ticks, s.currentTime))
		s.faultInjector.ProcessFaultInjection()

		if err := s.checkInvariants(wf); err != nil {
			s.runErr = fmt.Errorf("invariant check failed during tick: %w", err)
			s.testenv.CancelWorkflow()
			return
		}

		if s.ticks >= maxTicks {
			s.runErr = fmt.Errorf("simulation stopped at max ticks: %d", maxTicks)
			s.testenv.CancelWorkflow()
			return
		}

		s.scheduleNextTickCallback(wf)
	}, s.tickIncrement)
}

func (s *Simulator) recordEvent(eventType EventType, timestamp time.Time, details string) {
	s.eventHistory = append(s.eventHistory, EventRecord{
		Tick:      len(s.eventHistory),
		Timestamp: timestamp,
		Type:      eventType,
		Details:   details,
	})
}

// processEvent handles different types of events
func (s *Simulator) processEvent(event *Event, wf any) error {
	// Record event in history for reproducibility
	s.eventHistory = append(s.eventHistory, EventRecord{
		Tick:      len(s.eventHistory), // Simple tick counter for now
		Timestamp: event.Time,
		Type:      event.Type,
		Details:   fmt.Sprintf("Event processed at %v", event.Time),
	})

	// Update current simulation time
	s.currentTime = event.Time

	// Add jitter if enabled
	if s.config.EnableEventJitter {
		jitter := s.RandomDuration(0, time.Millisecond*100)
		time.Sleep(jitter) // Small delay to simulate real-world timing variations
	}

	// Execute the event handler
	if err := event.Handler(); err != nil {
		return err
	}

	// Perform event-specific actions
	switch event.Type {
	case EventWorkflowStart:
		// Wait for workflow to actually start
		<-s.wfStarted
	case EventTick:
		// Process fault injection during tick processing
		s.faultInjector.ProcessFaultInjection()
		// Check invariants after each tick
		if err := s.checkInvariants(wf); err != nil {
			return fmt.Errorf("invariant check failed during tick: %w", err)
		}
	case EventInvariantCheck:
		if err := s.checkInvariants(wf); err != nil {
			return fmt.Errorf("explicit invariant check failed: %w", err)
		}
	case EventFault:
		// Fault events are handled by their specific handlers
	case EventActivityFailure:
		// Activity failure events are handled by the activity system
	case EventNetworkPartition:
		// Network partition simulation - inject a network delay fault
		s.faultInjector.InjectNetworkDelay("network", 5*time.Second)
	}

	return nil
}

func (s *Simulator) tick() {
	// Upstream Temporal Go SDK owns test time progression. Ticks are scheduled
	// through RegisterDelayedCallback in scheduleNextTickCallback.
}

// InvariantFailureError represents an invariant failure
type InvariantFailureError struct {
	InvariantName string
	WorkflowName  string
	Tick          int
	Timestamp     time.Time
}

func (e *InvariantFailureError) Error() string {
	return fmt.Sprintf("invariant '%s' failed for workflow '%s' at tick %d (%v)",
		e.InvariantName, e.WorkflowName, e.Tick, e.Timestamp)
}

func (s *Simulator) checkInvariants(wf any) error {
	workflowName := name(wf)
	invariants := s.invariants[workflowName]

	for _, invariant := range invariants {
		if !invariant.Check() {
			return &InvariantFailureError{
				InvariantName: invariant.Name,
				WorkflowName:  workflowName,
				Tick:          len(s.eventHistory),
				Timestamp:     s.currentTime,
			}
		}
	}
	return nil
}

func name(obj any) string {
	return reflect.TypeOf(obj).Name()
}
