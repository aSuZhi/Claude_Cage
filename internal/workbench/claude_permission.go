package workbench

func validClaudePermissionMode(mode string) bool {
	switch mode {
	case "default", "acceptEdits", "plan", "auto", "bypassPermissions":
		return true
	}
	return false
}

func permissionModeOrDefault(mode string) string {
	if validClaudePermissionMode(mode) {
		return mode
	}
	return "default"
}

// The launcher remains a bare identity for account selection and handoff.
// Only a new official interactive session snapshots the trusted preference.
func terminalPermissionMode(launcher, preference, saved string, fresh bool) string {
	if !sharedCLILauncher(launcher) {
		return ""
	}
	if fresh {
		return permissionModeOrDefault(preference)
	}
	return permissionModeOrDefault(saved)
}
