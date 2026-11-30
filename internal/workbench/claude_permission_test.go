package workbench

import "testing"

func TestInteractivePermissionModesPreserveSessionChoice(t *testing.T) {
	for _, mode := range []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"} {
		if !validClaudePermissionMode(mode) || terminalPermissionMode("claude", mode, "", true) != mode {
			t.Fatal(mode)
		}
		if terminalPermissionMode("claude", "bypassPermissions", mode, false) != mode {
			t.Fatal("handoff changed mode", mode)
		}
		if terminalPermissionMode("ccs profile", mode, "", true) != mode {
			t.Fatal("static CCS lost selected mode")
		}
	}
	for _, mode := range []string{"", "manual", "auto --help", "BYPASSPERMISSIONS"} {
		if validClaudePermissionMode(mode) || permissionModeOrDefault(mode) != "default" {
			t.Fatal(mode)
		}
	}
}
