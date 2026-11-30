package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

var (
	checkProxyInterfaceBinding = managedproxy.CheckInterfaceBinding
	probeProxyExitIP           = cage.ProbeExitIP
	proxyPhysicalInterface     = managedproxy.PhysicalInterface
	startManagedCore           = managedproxy.RuntimeTransaction.Start
)

func checkProxyTransport(ctx context.Context, profile string, cfg cage.Config) error {
	configPath := filepath.Join(managedproxy.Dir(profile), "config.yaml")
	if err := checkProxyInterfaceBinding(ctx, configPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		var stale *managedproxy.StaleInterfaceError
		if errors.As(err, &stale) {
			return fmt.Errorf("%w（可运行 cage proxy-start 重新绑定）", err)
		}
		return err
	}
	_, err := probeProxyExitIP(ctx, cfg)
	return err
}

func proxyCommand(command, profile string, cfg cage.Config) error {
	return managedproxy.WithRuntimeTransaction(profile, func(tx managedproxy.RuntimeTransaction) error {
		return changeProxyRuntime(tx, command, profile, cfg)
	})
}

func changeProxyRuntime(tx managedproxy.RuntimeTransaction, command, profile string, cfg cage.Config) (err error) {
	if command == "proxy-stop" {
		if err := closeManagedGates(profile); err != nil {
			return err
		}
		return tx.Stop()
	}
	path := os.Getenv(cage.ConfigEnv)
	if path == "" {
		path = filepath.Join(profile, "config.json")
	}
	current, err := cage.Load(path)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(cfg, current) {
		return host.ErrStoreChanged
	}
	p, err := managedproxy.Applied(profile, cfg.ProxyURL, cfg.ProxyRevision)
	if managedproxy.IsRetiredRoute(err) {
		closeErr := closeManagedGates(profile)
		_, runtimeErr := managedproxy.BoundInterface(filepath.Join(managedproxy.Dir(profile), "config.yaml"))
		if managedproxy.IsRetiredRoute(runtimeErr) {
			return errors.Join(err, closeErr, tx.Stop())
		}
		return errors.Join(err, closeErr)
	}
	if err != nil {
		return err
	}
	name, err := proxyPhysicalInterface(context.Background())
	if err != nil {
		return errors.Join(err, closeManagedGates(profile))
	}
	if managedproxy.BindingMatches(filepath.Join(managedproxy.Dir(profile), "config.yaml"), name) && managedproxy.Running(context.Background(), profile, p) {
		return nil
	}
	previous, previousConfig := p, cfg
	p.Revision = managedproxy.NewRuntimeRevision()
	p.GuestDNS, p.BootstrapDNS = cfg.DNSEndpoints(), cfg.BootstrapEndpoints()
	cfg.ProxyRevision = p.Revision
	if err = tx.Save(&p); err != nil {
		return err
	}
	var configUpdate cage.ConfigUpdate
	defer func() {
		if err == nil {
			return
		}
		// Only the publisher of this envelope can roll the pair back. A
		// synced gate must stay closed until a fresh check of the old route.
		closeErr := closeManagedGates(profile)
		restoreErr := tx.Restore(p, previous)
		if restoreErr == nil {
			restoreErr = configUpdate.Restore()
		}
		if restoreErr != nil || closeErr != nil {
			err = fmt.Errorf("代理启动失败，回滚或关闸未能确认；请停止环境并重新应用节点：%w", errors.Join(err, restoreErr, closeErr))
		} else {
			err = fmt.Errorf("代理启动失败，已恢复旧配置并关闭网络闸门；请重新启动代理并检测联网：%w", err)
		}
	}()
	if err = closeManagedGates(profile); err != nil {
		return err
	}
	if configUpdate, err = cage.SaveConfigIfCurrent(path, previousConfig, cfg); err != nil {
		return err
	}
	if err = visitManagedGates(profile, func(client *cage.GateClient) error {
		_, err := client.SyncProxyRevision(context.Background())
		return err
	}); err != nil {
		return err
	}
	return startManagedCore(tx, context.Background(), p)
}

func closeManagedGates(profile string) error {
	return visitManagedGates(profile, func(client *cage.GateClient) error {
		_, err := client.Close(context.Background(), "代理核心停止或重启，等待重新检测")
		return err
	})
}

// Visit every reachable gate even if a sibling failed. A stopped instance
// can have no gate record or a control socket with no remaining listener.
func visitManagedGates(profile string, visit func(*cage.GateClient) error) error {
	var result error
	for _, backend := range []string{"lima", "container"} {
		root := filepath.Join(profile, "state", backend)
		entries, err := managedInstances(root)
		if os.IsNotExist(err) {
			continue
		}
		result = errors.Join(result, err)
		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			client, err := cage.OpenGateClient(filepath.Join(root, entry.Name()))
			if err == nil {
				_, err = client.Status(context.Background())
			}
			if err == nil {
				err = visit(client)
			}
			if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, cage.ErrGateOffline) {
				result = errors.Join(result, err)
			}
		}
	}
	return result
}

func managedInstances(root string) ([]os.DirEntry, error) {
	dir, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("网络闸门目录 %s 无效", filepath.Base(root))
	}
	return dir.ReadDir(-1)
}
