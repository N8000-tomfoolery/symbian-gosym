//go:build !(gosym_native && gosym_syshttp)

package symbian

// SystemHTTP is true when this program sends net/http requests through the phone's HTTP framework (gosym.toml
// http = "system", the default, and the program uses net/http; see HTTPTransport in http_native.go). Here: no.
const SystemHTTP = false
