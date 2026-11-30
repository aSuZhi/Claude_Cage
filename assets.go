// Package agentvm holds the files of this repository the binary embeds.
package agentvm

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
)

// CageVersion is the default version for source builds without linker flags.
// Release builds may override internal/version.Version explicitly.
//
//go:embed VERSION
var CageVersion string

// SetupScript provisions the base VM: `agent-vm setup` runs it in the guest,
// after the choices as export lines.
//
//go:embed agent-vm.setup.sh
var SetupScript string

// The license of agent-vm, the notice about third_party/, and the licenses of
// what the binary is built from (scripts/licenses): `agent-vm licenses`.
var (
	//go:embed LICENSE
	License string
	//go:embed NOTICE
	Notice string
	//go:embed THIRD_PARTY_LICENSES
	ThirdPartyLicenses string
)

func ApprovedPreinstall() []string {
	return []string{"python", "node", "chromium", "gh", "claude", "code-server"}
}

func ValidatePreinstall(list string) error {
	for _, name := range strings.Split(list, ",") {
		switch name = strings.TrimSpace(name); name {
		case "", "default", "all", "none":
			continue
		}
		if !slices.Contains(ApprovedPreinstall(), name) {
			return fmt.Errorf("未核准的预装组件或软件源：%s", name)
		}
	}
	return nil
}
