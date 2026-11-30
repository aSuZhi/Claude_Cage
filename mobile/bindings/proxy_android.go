package cagemobile

import "github.com/Lee-xeo/Claude-Cage/internal/hostproxy"

type RelaySystemProxy interface {
	ForURL(address string) (string, error)
}

func SetRelaySystemProxy(proxy RelaySystemProxy) {
	if proxy == nil {
		hostproxy.SetAndroidProxyResolver(nil)
		return
	}
	hostproxy.SetAndroidProxyResolver(proxy.ForURL)
}
