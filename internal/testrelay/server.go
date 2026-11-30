// Package testrelay provides a loopback TLS relay for integration tests.
package testrelay

import (
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
)

var installRoots sync.Once

// New uses Go's httptest certificate as a test-process-only trust root.
// TLS verification stays enabled on the production HTTP and WebSocket clients.
func New(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Setenv("GODEBUG", os.Getenv("GODEBUG")+",x509usefallbackroots=1")
	installRoots.Do(func() {
		// A platform pool retains the Windows native-verifier flag. Use a
		// dedicated test pool so the fallback verifier sees the fixture CA.
		pool := x509.NewCertPool()
		pool.AddCert(s.Certificate())
		x509.SetFallbackRoots(pool)
	})
	return s
}
