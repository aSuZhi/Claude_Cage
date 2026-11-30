package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
	"os"
	"path/filepath"
)

var (
	checkProxyInterfaceBinding = managedproxy.CheckInterfaceBinding
	probeProxyExitIP           = cage.ProbeExitIP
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

func changeProxyRuntime(tx managedproxy.RuntimeTransaction, command, profile string, cfg cage.Config) error {
	if command == "proxy-stop" {
		if err := closeManagedGates(profile); err != nil {
			return err
		}
		return tx.Stop()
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
	name, err := managedproxy.PhysicalInterface(context.Background())
	if err != nil {
		_ = closeManagedGates(profile)
		return err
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
	if err = closeManagedGates(profile); err != nil {
		return errors.Join(err, tx.Restore(p, previous))
	}
	path := os.Getenv(cage.ConfigEnv)
	if path == "" {
		path = filepath.Join(profile, "config.json")
	}
	if err = cage.SaveConfig(path, cfg); err != nil {
		if restoreErr := tx.Restore(p, previous); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return errors.Join(err, cage.SaveConfig(path, previousConfig))
	}
	files, err := managedGateFiles(profile)
	if err != nil {
		return err
	}
	for _, file := range files {
		if client, e := cage.OpenGateClient(filepath.Dir(file)); e == nil {
			if _, e = client.Status(context.Background()); e == nil {
				if _, e = client.SyncProxyRevision(context.Background()); e != nil {
					return e
				}
			}
		}
	}
	return tx.Start(context.Background(), p)
}

func closeManagedGates(profile string) error {
	files, err := managedGateFiles(profile)
	if err != nil {
		return err
	}
	for _, file := range files {
		if client, e := cage.OpenGateClient(filepath.Dir(file)); e == nil {
			if _, e = client.Status(context.Background()); e == nil {
				if _, e = client.Close(context.Background(), "代理核心停止或重启，等待重新检测"); e != nil {
					return e
				}
			}
		}
	}
	return nil
}

func managedGateFiles(profile string) ([]string, error) {
	files, _ := filepath.Glob(filepath.Join(profile, "state", "lima", "*", "cage-gate.json"))
	containers, _ := filepath.Glob(filepath.Join(profile, "state", "container", "*", "cage-gate.json"))
	files = append(files, containers...)
	return files, nil
}
