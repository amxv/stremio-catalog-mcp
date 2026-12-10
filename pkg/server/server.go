package server

import (
	"net/http"
	"strings"
	"sync"

	"github.com/amxv/stremio-catalog-mcp/pkg/keymaster"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var transport = mcp.NewStreamableHTTPHandler(
	func(*http.Request) *mcp.Server {
		return makeServer()
	},
	&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
)

// keymasterConfig reads KEYMASTER_ISSUER, MCP_RESOURCE_URL and
// KEYMASTER_OWNER_SUBJECT. Tests replace it with a test issuer.
var keymasterConfig = keymaster.ConfigFromEnv

// verifiers keeps one verifier per configuration so a warm function instance
// reuses its cached keymaster signing keys across requests.
var verifiers struct {
	sync.Mutex
	key string
	v   *keymaster.Verifier
}

func verifier() (*keymaster.Verifier, error) {
	config, err := keymasterConfig()
	if err != nil {
		return nil, err
	}
	key := strings.Join([]string{config.Issuer, config.Resource, config.OwnerSubject, string(config.JWKS)}, "\x00")
	verifiers.Lock()
	defer verifiers.Unlock()
	if verifiers.v != nil && verifiers.key == key {
		return verifiers.v, nil
	}
	v, err := keymaster.New(config)
	if err != nil {
		return nil, err
	}
	verifiers.key, verifiers.v = key, v
	return v, nil
}

// protected serves protected resource metadata and requires a keymaster access
// token for this server on every MCP request. Missing or invalid configuration
// fails closed.
func protected(w http.ResponseWriter, r *http.Request, next http.Handler) {
	v, err := verifier()
	if err != nil {
		http.Error(w, "MCP endpoint not configured", http.StatusServiceUnavailable)
		return
	}
	// Vercel rewrites the metadata paths to this function with a marker.
	if r.URL.Query().Get("keymaster") == "metadata" || v.IsMetadataPath(r.URL.Path) {
		v.MetadataHandler().ServeHTTP(w, r)
		return
	}
	v.Protect(next).ServeHTTP(w, r)
}

// Handler serves the MCP endpoint behind keymaster OAuth.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Robots-Tag", "noindex")
		protected(w, r, transport)
	})
}
