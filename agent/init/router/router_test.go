package router

import (
	"testing"

	"github.com/1Panel-dev/1Panel/agent/utils/taskscope"
)

func TestRoutersConfigureTaskScopePolicy(t *testing.T) {
	Routers()
	if _, err := taskscope.ReadExclusions(); err != nil {
		t.Fatalf("task scope policy was not configured during router initialization: %v", err)
	}
	if _, err := taskscope.RecoveryExclusions(); err != nil {
		t.Fatalf("task scope recovery policy was not configured during router initialization: %v", err)
	}
}
