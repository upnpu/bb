package task

import (
	"testing"

	"github.com/1Panel-dev/1Panel/agent/utils/taskscope"
)

func TestConfigureTaskScopePolicy(t *testing.T) {
	if err := ConfigureTaskScopePolicy(); err != nil {
		t.Fatal(err)
	}
	if _, err := taskscope.ReadExclusions(); err != nil {
		t.Fatalf("read task scope exclusions: %v", err)
	}
}
