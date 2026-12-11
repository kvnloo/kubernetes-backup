/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package cmd

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/cli-runtime/pkg/genericiooptions"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/kubectl/pkg/cmd/plugin"
)

func testClientCertificatePEM(t *testing.T, from, until time.Time) []byte {
	t.Helper()
	cert, _ := testClientCertificate(t, from, until)
	return cert
}

func testClientCertificate(t *testing.T, from, until time.Time) ([]byte, []byte) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: from, NotAfter: until}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})
}

func TestClientCertificateWarning(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	expired := testClientCertificatePEM(t, now.Add(-2*time.Hour), now.Add(-time.Hour))
	future := testClientCertificatePEM(t, now.Add(time.Hour), now.Add(2*time.Hour))
	valid := testClientCertificatePEM(t, now.Add(-time.Hour), now.Add(time.Hour))
	path := filepath.Join(t.TempDir(), "client.crt")
	if err := os.WriteFile(path, expired, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		tls     rest.TLSClientConfig
		warning string
	}{
		{"expired file", rest.TLSClientConfig{CertFile: path}, "expired at 2026-01-02T02:04:05Z"},
		{"future data", rest.TLSClientConfig{CertData: future}, "not valid until 2026-01-02T04:04:05Z"},
		{"valid data overrides file", rest.TLSClientConfig{CertData: valid, CertFile: path}, ""},
		{"inspect leaf only", rest.TLSClientConfig{CertData: append(append([]byte(nil), valid...), expired...)}, ""},
		{"no certificate", rest.TLSClientConfig{}, ""},
		{"bad certificate", rest.TLSClientConfig{CertData: []byte("invalid")}, ""},
		{"missing certificate file", rest.TLSClientConfig{CertFile: path + ".missing"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := clientCertificateWarning(&rest.Config{TLSClientConfig: tc.tls}, now)
			if (tc.warning == "" && got != "") || (tc.warning != "" && !strings.Contains(got, tc.warning)) {
				t.Errorf("warning = %q, want %q", got, tc.warning)
			}
		})
	}
}

func TestClientCertificateWarningPrintsOnce(t *testing.T) {
	now := time.Now()
	config := &rest.Config{TLSClientConfig: rest.TLSClientConfig{
		CertData: testClientCertificatePEM(t, now.Add(-2*time.Hour), now.Add(-time.Hour)),
	}}
	var stderr bytes.Buffer
	flags := genericclioptions.NewConfigFlags(true).WithWrapConfigFn(func(*rest.Config) *rest.Config { return config })
	addClientCertificateWarning(flags, &stderr)
	for i := 0; i < 2; i++ {
		if got := flags.WrapConfigFn(&rest.Config{}); got != config {
			t.Fatalf("warning hook did not preserve the existing wrapper's result")
		}
	}
	if got := strings.Count(stderr.String(), "Warning: The configured client certificate expired at "); got != 1 {
		t.Errorf("printed %d warnings, want 1: %q", got, stderr.String())
	}
}

func TestClientCertificateWarningPreservesNilWrappedConfig(t *testing.T) {
	var stderr bytes.Buffer
	flags := genericclioptions.NewConfigFlags(true).WithWrapConfigFn(func(*rest.Config) *rest.Config { return nil })
	addClientCertificateWarning(flags, &stderr)
	if got := flags.WrapConfigFn(&rest.Config{}); got != nil || stderr.Len() != 0 {
		t.Fatalf("got config %v and stderr %q; want nil and no warning", got, stderr.String())
	}
}

func TestClientCertificateWarningWithoutStderr(t *testing.T) {
	var wrapped bool
	flags := genericclioptions.NewConfigFlags(true).WithWrapConfigFn(func(config *rest.Config) *rest.Config {
		wrapped = true
		return config
	})
	addClientCertificateWarning(flags, nil)
	now := time.Now()
	config := &rest.Config{TLSClientConfig: rest.TLSClientConfig{
		CertData: testClientCertificatePEM(t, now.Add(-2*time.Hour), now.Add(-time.Hour)),
	}}
	if got := flags.WrapConfigFn(config); got != config || !wrapped {
		t.Fatal("expected the original wrapper to run and preserve the config")
	}
}

func TestKubectlClientCertificateWarning(t *testing.T) {
	t.Setenv("KUBERC", "off")
	now := time.Now().UTC().Truncate(time.Second)
	from := now.Add(-2 * time.Hour)
	expired := now.Add(-time.Hour)
	expiryWarning := "Warning: The configured client certificate expired at " + expired.Format(time.RFC3339) + "\n"

	for _, tc := range []struct {
		name           string
		notAfter       time.Time
		serverWarning  bool
		wantStderr     string
		wantExecuteErr string
	}{
		{name: "valid", notAfter: now.Add(time.Hour)},
		{name: "expired", notAfter: expired, wantStderr: expiryWarning},
		{
			name:           "expired with server warning",
			notAfter:       expired,
			serverWarning:  true,
			wantStderr:     expiryWarning + "Warning: Test API warning\n",
			wantExecuteErr: "1 warning received",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const response = "ok\n"
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/readyz" {
					http.NotFound(w, r)
					return
				}
				if tc.serverWarning {
					w.Header().Set("Warning", `299 - "Test API warning"`)
				}
				fmt.Fprint(w, response)
			}))
			defer server.Close()

			cert, key := testClientCertificate(t, from, tc.notAfter)
			config := clientcmdapi.NewConfig()
			config.Clusters["test"] = &clientcmdapi.Cluster{
				Server:                   server.URL,
				CertificateAuthorityData: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}),
			}
			config.AuthInfos["test"] = &clientcmdapi.AuthInfo{ClientCertificateData: cert, ClientKeyData: key}
			config.Contexts["test"] = &clientcmdapi.Context{Cluster: "test", AuthInfo: "test"}
			config.CurrentContext = "test"
			path := filepath.Join(t.TempDir(), "kubeconfig")
			if err := clientcmd.WriteToFile(*config, path); err != nil {
				t.Fatal(err)
			}

			streams, _, stdout, stderr := genericiooptions.NewTestIOStreams()
			t.Cleanup(func() { rest.SetDefaultWarningHandlerWithContext(rest.WarningLogger{}) })
			args := []string{"--kubeconfig", path, "--warnings-as-errors", "get", "--raw", "/readyz"}
			command := NewDefaultKubectlCommandWithArgs(KubectlOptions{
				PluginHandler: NewDefaultPluginHandler(plugin.ValidPluginFilenamePrefixes),
				Arguments:     append([]string{"kubectl"}, args...),
				ConfigFlags:   defaultConfigFlags().WithWarningPrinter(streams),
				IOStreams:     streams,
			})
			command.SilenceErrors = true
			command.SilenceUsage = true
			command.SetArgs(args)
			err := command.Execute()
			if tc.wantExecuteErr == "" && err != nil || tc.wantExecuteErr != "" && (err == nil || err.Error() != tc.wantExecuteErr) {
				t.Errorf("Execute() error = %v, want %q", err, tc.wantExecuteErr)
			}
			if got := stdout.String(); got != response {
				t.Errorf("stdout = %q, want %q", got, response)
			}
			if got := stderr.String(); got != tc.wantStderr {
				t.Errorf("stderr = %q, want %q", got, tc.wantStderr)
			}
		})
	}
}
