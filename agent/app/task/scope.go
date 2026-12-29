package task

import "github.com/1Panel-dev/1Panel/agent/utils/taskscope"

func ConfigureTaskScopePolicy() error {
	return taskscope.Configure(
		taskscope.Rule{Scope: TaskScopeWebsite},
		taskscope.Rule{Scope: TaskScopeApp},
		taskscope.Rule{Scope: TaskScopeRuntime},
		taskscope.Rule{Scope: TaskScopeDatabase},
		taskscope.Rule{Scope: TaskScopeCronjob},
		taskscope.Rule{Scope: TaskScopeClam},
		taskscope.Rule{Scope: TaskScopeSystem},
		taskscope.Rule{Scope: TaskScopeFirewall},
		taskscope.Rule{Scope: TaskScopeAppStore},
		taskscope.Rule{Scope: TaskScopeSnapshot},
		taskscope.Rule{Scope: TaskScopeContainer},
		taskscope.Rule{Scope: TaskScopeCompose},
		taskscope.Rule{Scope: TaskScopeImage},
		taskscope.Rule{Scope: TaskScopeBackup},
		taskscope.Rule{Scope: TaskScopeRuntimeExtension},
		taskscope.Rule{Scope: TaskScopeCustomAppstore},
		taskscope.Rule{Scope: TaskScopeTamper},
		taskscope.Rule{Scope: TaskScopeFileConvert},
		taskscope.Rule{Scope: TaskScopeTask},
		taskscope.Rule{Scope: TaskScopeVm},
	)
}
