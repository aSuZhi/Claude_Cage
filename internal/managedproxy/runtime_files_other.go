//go:build !linux && !windows

package managedproxy

import "context"

func inactiveCore(ctx context.Context, profile string) (bool, error) {
	// launchd may be between restarts. Only its authoritative absence permits removal.
	return ConfirmStopped(ctx, profile) == nil, nil
}
