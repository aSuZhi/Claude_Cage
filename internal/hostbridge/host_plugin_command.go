package hostbridge

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
)

// Use the embedded manifest's interpreter and bytes even if the installed
// directory changes after checking the content digest.
func bundledHostCommand(ctx context.Context, manifest Manifest, dir string, bridgeEnv func(context.Context) ([]string, error)) (*exec.Cmd, error) {
	if err := CheckBundledHostPlugin(manifest, dir); err != nil {
		return nil, err
	}
	// Never reopen the writable plugin for execution after checking its digest.
	// The embedded server imports only the Python standard library.
	source, readErr := defaultPluginFiles.ReadFile("defaults/use-cage/server.py")
	if readErr != nil {
		return nil, readErr
	}
	env := pluginEnv()
	program, prefix, resolveErr := resolveHostCommand(ctx, "python3", env)
	if resolveErr != nil || !filepath.IsAbs(program) {
		return nil, &MissingProgramError{Plugin: manifest.Name, Program: "python3", Err: exec.ErrNotFound}
	}
	if bridgeEnv != nil {
		extra, envErr := bridgeEnv(ctx)
		if envErr != nil {
			return nil, envErr
		}
		for _, entry := range extra {
			key, _, _ := strings.Cut(entry, "=")
			if key == "WORKSPACE_CONTROL_URL" || key == "WORKSPACE_CONTROL_TOKEN" {
				env = append(env, entry)
			}
		}
	}
	cmd := exec.Command(program, append(prefix, "-I", "-S", "-X", "utf8", "-u", "-c", string(source))...)
	cmd.Dir = filepath.Dir(program)
	cmd.Env = env
	hideWindow(cmd)
	return cmd, nil
}

// CheckBundledHostPlugin verifies the actual installed bytes against this build.
func CheckBundledHostPlugin(manifest Manifest, dir string) error {
	bundled, ok := DefaultPluginByName("use-cage")
	if !ok || manifest.Kind != KindHost || !reflect.DeepEqual(manifest, bundled.Manifest) {
		return ErrHostPluginDisabled
	}
	digest, verifyErr := PluginDigest(dir, bundled.Manifest.Name)
	if verifyErr != nil || digest != bundled.Digest {
		return ErrHostPluginDisabled
	}
	return nil
}
