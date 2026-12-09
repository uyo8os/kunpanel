package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kunpanel/internal/config"
)

func TestPanelSSLSaveRestartsToLoadReplacement(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	previous := config.M
	t.Cleanup(func() { config.M = previous })
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"ssl":true,"entrance":"-"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})

	for _, tc := range []struct {
		name    string
		body    map[string]any
		restart bool
	}{
		{"replace active HTTPS certificate", map[string]any{"enabled": true, "cert": string(certPEM), "key": string(keyPEM)}, true},
		{"apply saved certificate while HTTPS remains enabled", map[string]any{"enabled": true}, true},
		{"turn HTTPS off", map[string]any{"enabled": false}, true},
		{"save certificate while HTTPS is off", map[string]any{"enabled": false, "cert": string(certPEM), "key": string(keyPEM)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			restarted := false
			res := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/panel/ssl", bytes.NewReader(body))
			savePanelSSL(res, req, func() { restarted = true })
			var reply struct {
				Data struct {
					NeedRestart bool `json:"need_restart"`
				} `json:"data"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if res.Code != http.StatusOK || restarted != tc.restart || reply.Data.NeedRestart != tc.restart {
				t.Fatalf("status %d, scheduled restart %t, response %s", res.Code, restarted, res.Body)
			}
		})
	}
	pair, err := tls.LoadX509KeyPair(panelSSLCert(), panelSSLKey())
	if err != nil || !bytes.Equal(pair.Certificate[0], cert) {
		t.Fatalf("saved certificate pair did not match the replacement: %v", err)
	}
}
