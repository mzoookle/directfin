package webauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func jwtForTest(t *testing.T, k *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	enc := base64.RawURLEncoding.EncodeToString
	b, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := enc([]byte(`{"alg":"RS256","kid":"test-key","typ":"JWT"}`)) + "." + enc(b)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + enc(sig)
}

func TestOIDCProviderVerification(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wrongKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://directfin.example.test"
	const clientID = "directfin"
	const clientSecret = "test-client-secret"
	nonce, err := randomOIDCValue()
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := randomOIDCValue()
	if err != nil {
		t.Fatal(err)
	}
	state, err := randomOIDCValue()
	if err != nil {
		t.Fatal(err)
	}
	var issuer string
	// Tokens are created before the HTTP request, so the handler never calls Fatal.
	tokens := map[string]string{}
	ready := make(chan struct{})
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	issuer = srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		<-ready
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := base64.RawURLEncoding.EncodeToString
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "test-key", "alg": "RS256", "use": "sig", "n": enc(key.N.Bytes()), "e": enc(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		<-ready
		u, p, ok := r.BasicAuth()
		if r.Method != "POST" || !ok || u != clientID || p != clientSecret || r.ParseForm() != nil || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code_verifier") != verifier || r.Form.Get("redirect_uri") != origin+oidcCallbackPath {
			http.Error(w, "invalid exchange", 400)
			return
		}
		raw, ok := tokens[r.Form.Get("code")]
		if !ok {
			http.Error(w, "unknown code", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "opaque-test-access", "token_type": "Bearer", "id_token": raw})
	})
	claims := func() map[string]any {
		return map[string]any{"iss": issuer, "sub": "opaque-user-id", "aud": clientID, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "preferred_username": "alice", "email": "alice@example.test", "email_verified": true, "groups": []string{"/directfin"}}
	}
	good := claims()
	tokens["good"] = jwtForTest(t, key, good)
	for code, change := range map[string]map[string]any{
		"wrong_issuer": {"iss": "https://other.example.test"}, "wrong_audience": {"aud": "other"}, "wrong_nonce": {"nonce": state}, "expired": {"exp": time.Now().Add(-time.Hour).Unix()}, "missing_subject": {"sub": ""}, "wrong_azp": {"azp": "other"}, "multi_no_azp": {"aud": []string{clientID, "other"}}, "future_iat": {"iat": time.Now().Add(time.Hour).Unix()}, "bad_at_hash": {"at_hash": "invalid"},
	} {
		v := claims()
		for k, val := range change {
			v[k] = val
		}
		tokens[code] = jwtForTest(t, key, v)
	}
	tokens["wrong_signature"] = jwtForTest(t, wrongKey, claims())
	tokens["missing_token"] = ""
	close(ready)
	c := OIDCConfig{Issuer: issuer, Origin: origin, ClientID: clientID, ClientSecret: clientSecret}
	f, err := newDiscoveredOIDC(context.Background(), c, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := url.Parse(f.provider.authorizationURL(state, nonce, verifier))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	sum := sha256.Sum256([]byte(verifier))
	if loc.Host != strings.TrimPrefix(issuer, "https://") || q.Get("state") != state || q.Get("nonce") != nonce || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) || q.Get("redirect_uri") != origin+oidcCallbackPath || q.Get("response_type") != "code" || q.Get("client_id") != clientID || strings.Contains(loc.String(), clientSecret) || strings.Contains(loc.String(), verifier) {
		t.Fatal("unsafe authorization request")
	}
	id, err := f.provider.exchange(context.Background(), "good", verifier, nonce)
	if err != nil || id.Issuer != issuer || id.Subject != "opaque-user-id" || id.Username != "alice" || !id.EmailVerified || len(id.Groups) != 1 || id.Groups[0] != "/directfin" {
		t.Fatalf("valid identity rejected: %v", err)
	}
	for code := range tokens {
		if code == "good" {
			continue
		}
		t.Run(code, func(t *testing.T) {
			if _, err := f.provider.exchange(context.Background(), code, verifier, nonce); err == nil {
				t.Fatal("invalid token accepted")
			}
		})
	}
	if _, err := f.provider.exchange(context.Background(), "good", state, nonce); err == nil {
		t.Fatal("invalid PKCE verifier accepted")
	}
	dev := c
	dev.Origin = "http://127.0.0.1:18096"
	dev.AllowInsecureHTTP = true
	devFlow, err := newDiscoveredOIDC(context.Background(), dev, srv.Client().Transport)
	if err != nil {
		t.Fatal("HTTP callback origin rejected", err)
	}
	devLoc, err := url.Parse(devFlow.provider.authorizationURL(state, nonce, verifier))
	if err != nil || devLoc.Query().Get("redirect_uri") != dev.Origin+oidcCallbackPath {
		t.Fatal("incorrect development callback")
	}
	dev.Issuer = "http://idp.example.test"
	if _, err := newDiscoveredOIDC(context.Background(), dev, srv.Client().Transport); err == nil {
		t.Fatal("development flag accepted insecure issuer")
	}
	for _, bad := range []OIDCConfig{{Issuer: "http://idp.example.test", Origin: origin, ClientID: clientID, ClientSecret: clientSecret}, {Issuer: issuer, Origin: "http://directfin.example.test", ClientID: clientID, ClientSecret: clientSecret}, {Issuer: issuer, Origin: origin, ClientID: clientID}} {
		if _, err := newDiscoveredOIDC(context.Background(), bad, srv.Client().Transport); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
