package workbench

import (
	"errors"
	"maps"
	"reflect"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

// config.json owns the active policy; the node manager stores inactive policies
// for restoration on selection. Always snapshot the latest active settings.
func selectProxyExitPolicy(next *managedproxy.Store, previous managedproxy.Store, active cage.ExitPolicy, explicit bool) cage.ExitPolicy {
	policies := make(map[string]cage.ExitPolicy, len(next.ExitPolicies)+1)
	for id, policy := range next.ExitPolicies {
		policies[id] = policy
	}
	next.ExitPolicies = policies
	_, owned := previous.ExitPolicies[previous.Selected]
	if owned {
		policies[previous.Selected] = active
	}
	if !explicit {
		return active
	}
	if previous.Selected == next.Selected && owned {
		return active
	}
	policy, exists := policies[next.Selected]
	if !exists {
		// Legacy global anchors cannot be assigned to a node whose identity was
		// never recorded. Keep the selected mode and scope for its first binding.
		policy = cage.ExitPolicy{Mode: active.Mode, Scope: active.Scope}.Normalized()
	}
	policies[next.Selected] = policy
	return policy
}

// Commit the settings against the configuration that was actually probed.
// The optional final writes (DNS and preferences) share the rollback boundary.
func (s *Server) saveExitPolicyConfig(expected, next cage.Config, finish func() error) error {
	return managedproxy.WithRuntimeTransaction(s.profile, func(tx managedproxy.RuntimeTransaction) error {
		current, err := loadConfig(s.configPath)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, expected) || next.ProxyURL != current.ProxyURL || next.ProxyRevision != current.ProxyRevision {
			return host.ErrStoreChanged
		}
		var previous, candidate managedproxy.Store
		managed := current.ProxyRevision != ""
		if managed {
			previous, err = managedproxy.Applied(s.profile, current.ProxyURL, current.ProxyRevision)
			if err != nil {
				return err
			}
			candidate = previous
			candidate.ExitPolicies = maps.Clone(previous.ExitPolicies)
			if candidate.ExitPolicies == nil {
				candidate.ExitPolicies = make(map[string]cage.ExitPolicy)
			}
			candidate.ExitPolicies[candidate.Selected] = next.ExitPolicy
			if replaced, err := tx.Publish(&candidate); err != nil {
				if replaced {
					return tx.Rollback(err, candidate, previous, nil)
				}
				return err
			}
		}
		update, err := cage.SaveConfigIfCurrent(s.configPath, current, next)
		if err == nil && finish != nil {
			err = finish()
		}
		if err == nil {
			return nil
		}
		if managed {
			return tx.Rollback(err, candidate, previous, update.Restore)
		}
		// A directory sync can fail after the atomic replacement.
		return errors.Join(err, update.Restore())
	})
}
