package recipe

import (
	"time"

	"github.com/jaygz316/fedora-update/internal/ui"
)

// RecipeSummary describes a single planned recipe for UI observers.
type RecipeSummary struct {
	Slug  string
	Title string
}

// ModulePlan describes an active module and its ordered recipes for UI observers.
type ModulePlan struct {
	Key     string
	Label   string
	Recipes []RecipeSummary
}

// Observer receives real-time lifecycle and structured log events from Runner.
type Observer interface {
	OnInit(plans []ModulePlan, totalSteps int)
	OnModuleStart(modKey string)
	OnModuleDone(modKey string, dur time.Duration)
	OnRecipeStart(modKey, slug, title string)
	OnRecipeLog(modKey, slug string, kind ui.LogEventKind, msg string)
	OnRecipeDone(modKey, slug string, dur time.Duration, err error)
}
