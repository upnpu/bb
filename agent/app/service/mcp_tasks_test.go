package service

import (
	"reflect"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/taskscope"
)

func TestConfigurePanelMCPTasks(t *testing.T) {
	if err := ConfigurePanelMCPTasks(); err != nil {
		t.Fatalf("configure panel MCP tasks: %v", err)
	}

	excluded, err := taskscope.ReadExclusions()
	if err != nil {
		t.Fatalf("read task exclusions: %v", err)
	}
	if !reflect.DeepEqual(excluded, []string{constant.TaskScopePanelMCP}) {
		t.Fatalf("unexpected task exclusions: %v", excluded)
	}

	recoveryExcluded, err := taskscope.RecoveryExclusions()
	if err != nil {
		t.Fatalf("read recovery exclusions: %v", err)
	}
	if !reflect.DeepEqual(recoveryExcluded, []string{constant.TaskScopePanelMCP}) {
		t.Fatalf("unexpected recovery exclusions: %v", recoveryExcluded)
	}
}
