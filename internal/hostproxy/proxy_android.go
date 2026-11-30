package hostproxy

import (
	"net/http"
	"net/url"
	"sync"
)

// Android's Java ProxySelector knows the active Wi-Fi/PAC configuration.
var androidResolver struct {
	sync.RWMutex
	resolve func(string) (string, error)
}

func SetAndroidProxyResolver(resolve func(string) (string, error)) {
	androidResolver.Lock()
	defer androidResolver.Unlock()
	androidResolver.resolve = resolve
}

func systemProxy(r *http.Request) (*url.URL, error) {
	androidResolver.RLock()
	resolve := androidResolver.resolve
	androidResolver.RUnlock()
	if resolve == nil {
		return nil, nil
	}
	value, err := resolve(r.URL.String())
	if err != nil || value == "" {
		return nil, err
	}
	return proxyURL(value)
}
