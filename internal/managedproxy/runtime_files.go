package managedproxy

import (
	"context"
	"errors"
	"fmt"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func runtimeLock(profile string, fn func() error) error {
	return host.WithPrivateLock(filepath.Join(Dir(profile), "lifecycle.lock"), fn)
}
func removeOwnedRuntime(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !ownedByCurrentUser(path, info) {
		return errors.New("代理临时配置的所有者或文件类型不符，已保留原文件")
	}
	return os.Remove(path)
}
func cleanInactiveRuntime(ctx context.Context, profile string) error {
	path := filepath.Join(Dir(profile), "config.yaml")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !ownedByCurrentUser(path, info) {
		return errors.New("无法核验代理运行配置的所有者")
	}
	if err := host.ProtectSecretFile(path); err != nil {
		return err
	}
	inactive, err := inactiveCore(ctx, profile)
	if err != nil {
		return err
	}
	if !inactive {
		return nil
	}
	// An older, interrupted launcher might have lost its PID record while its
	// control socket is still serving. Do not retire that process's configuration.
	socket := Socket(profile)
	if _, err := os.Lstat(socket); err == nil {
		conn, err := net.DialTimeout("unix", socket, 150*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		if !errors.Is(err, syscall.ECONNREFUSED) && !os.IsNotExist(err) {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return removeOwnedRuntime(path)
}

// RuntimeTransaction owns this profile's cross-process lifecycle lock for
// the duration of the callback. Store admission and the core switch share it.
type RuntimeTransaction struct{ profile string }

func WithRuntimeTransaction(profile string, run func(RuntimeTransaction) error) error {
	return runtimeLock(profile, func() error { return run(RuntimeTransaction{profile}) })
}

func (tx RuntimeTransaction) Save(candidate *Store) error {
	_, err := candidate.publish(tx.profile)
	return err
}

// Publish retains the CAS identity even when the rename succeeded and its
// directory sync did not. Only a published candidate may be rolled back.
func (tx RuntimeTransaction) Publish(candidate *Store) (bool, error) {
	return candidate.publish(tx.profile)
}
func (tx RuntimeTransaction) Restore(candidate, previous Store) error {
	_, err := sourcesFile(tx.profile).RestoreEnvelopeIfCurrent(previous.wireEnvelope, candidate.wireDigest())
	return err
}

// Rollback restores the main reference only if the prior envelope is visible.
func (tx RuntimeTransaction) Rollback(cause error, candidate, previous Store, restoreConfig func() error) error {
	replaced, err := sourcesFile(tx.profile).RestoreEnvelopeIfCurrent(previous.wireEnvelope, candidate.wireDigest())
	if (err == nil || replaced) && restoreConfig != nil {
		err = errors.Join(err, restoreConfig())
	}
	if err != nil {
		return fmt.Errorf("代理配置持久化或回滚仍未确认：%w", errors.Join(cause, err))
	}
	return fmt.Errorf("代理配置已确认回滚：%w", cause)
}

func (tx RuntimeTransaction) Start(ctx context.Context, s Store) error {
	if err := startCore(ctx, tx.profile, s); err != nil {
		return errors.Join(err, cleanInactiveRuntime(context.Background(), tx.profile))
	}
	return nil
}

func (tx RuntimeTransaction) Stop() error {
	if err := stopCore(tx.profile); err != nil {
		return err
	}
	return cleanInactiveRuntime(context.Background(), tx.profile)
}

func Start(ctx context.Context, profile string, s Store) error {
	return WithRuntimeTransaction(profile, func(tx RuntimeTransaction) error { return tx.Start(ctx, s) })
}

func Stop(profile string) error { return WithRuntimeTransaction(profile, RuntimeTransaction.Stop) }

type RuntimeObservation struct{ file os.FileInfo }

// Stat the handle, not the path. Windows path-based FileInfo can defer opening
// the file until SameFile is called, at which point a replacement may own it.
func ObserveRuntime(profile string) (RuntimeObservation, error) {
	path := filepath.Join(Dir(profile), "config.yaml")
	info, err := os.Lstat(path)
	if err != nil {
		return RuntimeObservation{}, err
	}
	if !info.Mode().IsRegular() || !ownedByCurrentUser(path, info) {
		return RuntimeObservation{}, errors.New("无法核验代理运行配置的所有者")
	}
	f, err := host.OpenSharedRead(path)
	if err != nil {
		return RuntimeObservation{}, err
	}
	defer f.Close()
	captured, err := f.Stat()
	if err != nil {
		return RuntimeObservation{}, err
	}
	if !os.SameFile(captured, info) {
		return RuntimeObservation{}, errors.New("代理配置已变更，请重试")
	}
	return RuntimeObservation{file: captured}, nil
}
func (tx RuntimeTransaction) MatchesRuntime(seen RuntimeObservation) (bool, error) {
	if seen.file == nil {
		return false, errors.New("缺少代理运行配置标识")
	}
	current, err := ObserveRuntime(tx.profile)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil && os.SameFile(seen.file, current.file), err
}
func StopObservedRuntime(profile string, seen RuntimeObservation) error {
	return WithRuntimeTransaction(profile, func(tx RuntimeTransaction) error {
		matches, err := tx.MatchesRuntime(seen)
		if err != nil || !matches {
			return err
		}
		return tx.Stop()
	})
}

func sweepExitedRuntime(profile string) {
	_ = runtimeLock(profile, func() error { return cleanInactiveRuntime(context.Background(), profile) })
}

// Sweep only the owned filenames. Validation and lifecycle locks cover another
// controller's concurrent start/stop and temporary command-line validation.
func SweepRuntime(profile string) error {
	dir := Dir(profile)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	stopped := runtimeLock(profile, func() error { return cleanInactiveRuntime(context.Background(), profile) })
	cleanTemps := func(prefix, suffix string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		var result error
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
				continue
			}
			digits := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
			if _, err := strconv.ParseUint(digits, 10, 32); err == nil {
				result = errors.Join(result, removeOwnedRuntime(filepath.Join(dir, name)))
			}
		}
		return result
	}
	validate := host.WithPrivateLock(filepath.Join(dir, "validation.lock"), func() error { return cleanTemps("validate-", ".yaml") })
	staged := host.WithPrivateLock(filepath.Join(dir, ".proxy-write.lock"), func() error { return cleanTemps(".proxy-", "") })
	return errors.Join(stopped, validate, staged, SweepPreflight(profile))
}
