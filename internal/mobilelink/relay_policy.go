package mobilelink

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var errRelayProxyRequired = errors.New("中继必须使用已配置的代理，直连已禁用")

func relayOrigin(base string) (*url.URL, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(base, "#") {
		return nil, errors.New("请先保存明确的自建 HTTPS 中继地址")
	}
	if strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("中继端口无效")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, errors.New("中继端口无效")
		}
	}
	return u, nil
}

// Local TLS fixtures and local relays do not expose a public source address.
// Every other relay connection must have a proxy, even if NO_PROXY or PAC says DIRECT.
func requireRelayProxy(selectProxy func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		ip, err := netip.ParseAddr(req.URL.Hostname())
		if err == nil && ip.IsLoopback() {
			return nil, nil
		}
		copyURL := *req.URL
		copyURL.Scheme = "https"
		query := req.Clone(req.Context())
		query.URL = &copyURL
		proxy, err := selectProxy(query)
		if err != nil {
			return nil, err
		}
		if proxy == nil {
			return nil, errRelayProxyRequired
		}
		return proxy, nil
	}
}
