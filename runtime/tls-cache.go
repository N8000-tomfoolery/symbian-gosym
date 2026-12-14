// gosym: replacement for Go's crypto/tls/cache.go under TinyGo. TinyGo's sync.Map has no CompareAndSwap or
// CompareAndDelete, and weak pointers and runtime.AddCleanup are not useful with its GC. The upstream cache only
// shares parsed certificates between connections; here every connection parses its own.
package tls

import "crypto/x509"

type weakCertCache struct{}

func (wcc *weakCertCache) newCert(der []byte) (*x509.Certificate, error) {
	return x509.ParseCertificate(der)
}

var globalCertCache = new(weakCertCache)
