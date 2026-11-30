package managedproxy

import (
	"errors"
	"strings"
)

var ErrNodeTLS = errors.New("代理节点未启用可验证的 TLS 证书校验，已阻断节点和依赖它的路线")

// IsRetiredRoute reports policies that require shutting down a previously accepted route.
func IsRetiredRoute(err error) bool {
	return errors.Is(err, ErrLocalProxyNode) || errors.Is(err, ErrNodeTLS)
}

// TLSVerificationFlag normalizes the spellings used by YAML, share links and Surge.
func TLSVerificationFlag(key string) (canonical string, safe bool) {
	switch strings.ReplaceAll(optionKey(key), "-", "") {
	case "skipcertverify", "skiptlsverify", "insecure", "allowinsecure", "tlsinsecure", "insecureskipverify", "tlsinsecureskipverify", "skipverify", "skipcertificateverification", "disablecertverification", "shadowtlsskipcertverify":
		return "skip-cert-verify", false
	case "verify", "verifycert", "verifycertificate", "rejectunauthorized", "tlsverification", "tlsverify", "certificateverification":
		return "verify", true
	}
	return "", false
}

// YAML, share links and persisted JSON can encode boolean flags differently.
// Ambiguous aliases, values and types cannot establish a verified transport.
func nodeTLSIssue(config map[string]any) string {
	seen := false
	for key, value := range config {
		if flag, safe := TLSVerificationFlag(key); flag != "" {
			if seen {
				return ErrNodeTLS.Error()
			}
			seen = true
			var actual bool
			switch v := value.(type) {
			case bool:
				actual = v
			case string:
				switch strings.ToLower(v) {
				case "true", "1":
					actual = true
				case "false", "0":
				default:
					return ErrNodeTLS.Error()
				}
			case int:
				if v != 0 && v != 1 {
					return ErrNodeTLS.Error()
				}
				actual = v == 1
			case float64:
				if v != 0 && v != 1 {
					return ErrNodeTLS.Error()
				}
				actual = v == 1
			default:
				return ErrNodeTLS.Error()
			}
			if actual != safe {
				return ErrNodeTLS.Error()
			}
		}
		switch optionKey(key) {
		case "headers", "ws-headers", "http-headers", "grpc-headers", "h2-headers":
			continue
		}
		switch child := value.(type) {
		case map[string]any:
			if issue := nodeTLSIssue(child); issue != "" {
				return issue
			}
		case map[any]any:
			return ErrNodeTLS.Error()
		case []any:
			for _, item := range child {
				if nested, ok := item.(map[string]any); ok && nodeTLSIssue(nested) != "" {
					return ErrNodeTLS.Error()
				}
			}
		}
	}
	return ""
}

func blockedNodeError(reason string) error {
	if reason == ErrNodeTLS.Error() {
		return ErrNodeTLS
	}
	return ErrLocalProxyNode
}
