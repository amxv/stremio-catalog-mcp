package server

import (
	"net/http"
	"testing"

	"github.com/amxv/stremio-catalog-mcp/pkg/keymaster"
)

const testResource = "https://stremio-catalog-mcp.vercel.app/mcp"

var currentIssuer *keymaster.TestIssuer

// testIssuer makes Handler trust a fresh in-memory keymaster issuer.
func testIssuer(t *testing.T) *keymaster.TestIssuer {
	t.Helper()
	issuer, err := keymaster.NewTestIssuer(testResource)
	if err != nil {
		t.Fatal(err)
	}
	previous := keymasterConfig
	keymasterConfig = func() (keymaster.Config, error) { return issuer.Config(), nil }
	currentIssuer = issuer
	t.Cleanup(func() { keymasterConfig, currentIssuer = previous, nil })
	return issuer
}

// authorized adds a valid access token from the current test issuer.
func authorized(req *http.Request) *http.Request {
	req.Header.Set("Authorization", "Bearer "+currentIssuer.Token(nil))
	return req
}
