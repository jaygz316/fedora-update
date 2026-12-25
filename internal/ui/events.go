package ui

// LogEventKind classifies structured events emitted by Logger for live TUI observers.
type LogEventKind int

const (
	// LogStep signals the start of a numbered recipe step.
	LogStep LogEventKind = iota
	// LogSkipStep signals a recipe skipped before running.
	LogSkipStep
	// LogAction signals an active sub-operation.
	LogAction
	// LogInfo signals an informational line.
	LogInfo
	// LogOk signals successful completion of a step or check.
	LogOk
	// LogWarn signals a non-fatal warning.
	LogWarn
	// LogErr signals an error.
	LogErr
	// LogSkip signals a skipped item within a running step.
	LogSkip
	// LogSubstep signals a numbered sub-operation within a step.
	LogSubstep
	// LogBootstrap signals a bootstrap installation action.
	LogBootstrap
	// LogProgress signals a live sub-step progress detail for TUI observers.
	LogProgress
)

// LogHook receives structured log events after Logger releases its internal mutex.
type LogHook func(kind LogEventKind, msg string)
