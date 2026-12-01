package workbench

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
)

func (a *localAccount) batchGenerationLocked() string {
	tag := deriveAccountKey(a.key, "Cage device reset keyring generation v2")
	defer clear(tag)
	return hex.EncodeToString(tag)
}

// The guest can veto retirement by reporting a legacy copy. An entry in its
// inventory never authorizes migration of a scope the host has not approved.
func (s *Server) keyringHistory(ctx context.Context, generation, batch string) ([]string, error) {
	raw, err := s.guestResetRPC(ctx, map[string]any{"action": "keyring_history", "generation": generation, "batch": batch})
	if err != nil {
		return nil, err
	}
	var receipt struct {
		Version           int
		Generation, Batch string
		Scopes            []string
	}
	if len(raw) > accountRecordLimit || json.Unmarshal(raw, &receipt) != nil || receipt.Version != 1 || receipt.Generation != generation || receipt.Batch != batch || receipt.Scopes == nil {
		return nil, errors.New("缺少可恢复批次密钥代际的持久化回执")
	}
	for _, scope := range receipt.Scopes {
		if !validKeyringScope(scope) || strings.HasPrefix(scope, "app:") {
			return nil, errors.New("设备重置批次报告了无效的密钥环作用域")
		}
	}
	return receipt.Scopes, nil
}

func (s *Server) runGuestDeviceReset(ctx context.Context, request map[string]any) ([]byte, error) {
	if request["action"] == "inspect" || s.account == nil {
		return s.guestResetRPC(ctx, request)
	}
	var raw []byte
	a := s.account
	err := host.WithPrivateLock(a.path+".desktop-history.lock", func() error {
		a.mu.Lock()
		var generation string
		var migration *desktopMigration
		epoch := a.epoch
		err := a.withDiskRecord(func() error {
			if a.record != nil && a.record.Version == accountVersion {
				migration = a.record.DesktopMigration
				if migration != nil && len(a.key) != 32 {
					return errors.New("请先解锁 Cage，再操作历史密钥环批次")
				}
				if len(a.key) == 32 {
					generation = a.batchGenerationLocked()
				}
			}
			return nil
		})
		a.mu.Unlock()
		if err != nil {
			return err
		}
		if request["action"] == "reset" && migration != nil {
			known, err := legacyDesktopScopes(filepath.Dir(a.path))
			if err != nil {
				return err
			}
			known = append(known, migration.Known...)
			clean := make([]string, 0)
			for _, scope := range known {
				if !strings.HasPrefix(scope, "app:") && !slices.Contains(migration.Pending, scope) {
					clean = append(clean, scope)
				}
			}
			slices.Sort(clean)
			request["generation"], request["clean_scopes"] = generation, slices.Compact(clean)
		}
		if request["action"] == "restore" && migration != nil {
			batch, _ := request["batch"].(string)
			scopes, err := s.keyringHistory(ctx, generation, batch)
			if err != nil {
				return err
			}
			if err = a.armRestoredScopes(epoch, scopes); err != nil {
				return err
			}
			// No move is allowed if the manifest/roster changed since preflight.
			request["generation"], request["restore_scopes"] = generation, scopes
		}
		raw, err = s.guestResetRPC(ctx, request)
		if err != nil || migration == nil {
			return err
		}
		a.mu.Lock()
		empty := a.record.DesktopMigration != nil && len(a.record.DesktopMigration.Pending) == 0
		a.mu.Unlock()
		if empty {
			return a.settleDesktopScope(ctx, epoch, "", s.keyringHistory)
		}
		return nil
	})
	return raw, err
}

func (a *localAccount) armRestoredScopes(epoch context.Context, scopes []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epoch != epoch || epoch == nil || epoch.Err() != nil {
		return errors.New("账户已锁定，请重新登录")
	}
	m := *a.record.DesktopMigration
	known, err := legacyDesktopScopes(filepath.Dir(a.path))
	if err != nil {
		return err
	}
	known = append(known, m.Known...)
	known = append(known, m.Pending...)
	pending := slices.Clone(m.Pending)
	for _, scope := range scopes {
		// The single default instance is a fixed product identity. Other
		// instances require a local roster entry or a retained host identity.
		if scope != "default" && !slices.Contains(known, scope) {
			return errors.New("恢复批次的 Desktop 身份尚未在宿主登记，已保留批次和迁移凭据")
		}
		pending = append(pending, scope)
	}
	slices.Sort(pending)
	m.Pending = slices.Compact(pending)
	if slices.Equal(m.Pending, a.record.DesktopMigration.Pending) {
		return a.withDiskRecord(func() error { return nil })
	}
	r := *a.record
	r.DesktopMigration = &m
	return a.saveRecord(&r)
}
