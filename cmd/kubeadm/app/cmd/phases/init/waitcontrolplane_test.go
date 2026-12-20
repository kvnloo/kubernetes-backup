/*
Copyright The Kubernetes Authors.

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

package phases

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientset "k8s.io/client-go/kubernetes"
	kubeletconfig "k8s.io/kubelet/config/v1beta1"
	"k8s.io/utils/ptr"

	kubeadmapi "k8s.io/kubernetes/cmd/kubeadm/app/apis/kubeadm"
	"k8s.io/kubernetes/cmd/kubeadm/app/componentconfigs"
	"k8s.io/kubernetes/cmd/kubeadm/app/constants"
	"k8s.io/kubernetes/cmd/kubeadm/app/util/apiclient"
	"k8s.io/kubernetes/cmd/kubeadm/app/util/errors"
)

// errStopWaiting ends the phase right after the kubelet health check, so that
// the test does not need a running control plane.
var errStopWaiting = errors.New("stop after the kubelet health check")

// kubeletHealthzRecorder is a Waiter that records where it was asked to check
// the kubelet health. Calls to any other method panic, because the embedded
// Waiter is nil.
type kubeletHealthzRecorder struct {
	apiclient.Waiter
	address string
	port    int32
}

func (w *kubeletHealthzRecorder) SetTimeout(time.Duration) {}

func (w *kubeletHealthzRecorder) WaitForKubelet(healthzAddress string, healthzPort int32) error {
	w.address = healthzAddress
	w.port = healthzPort
	return errStopWaiting
}

type waitControlPlaneTestData struct {
	testInitData
	cfg        *kubeadmapi.InitConfiguration
	patchesDir string
}

func (d *waitControlPlaneTestData) Cfg() *kubeadmapi.InitConfiguration { return d.cfg }
func (d *waitControlPlaneTestData) PatchesDir() string                 { return d.patchesDir }
func (d *waitControlPlaneTestData) OutputWriter() io.Writer            { return io.Discard }

func kubeletConfigOf(t *testing.T, cfg *kubeadmapi.ClusterConfiguration) *kubeletconfig.KubeletConfiguration {
	t.Helper()
	kubeletCfg, ok := cfg.ComponentConfigs[componentconfigs.KubeletGroup].Get().(*kubeletconfig.KubeletConfiguration)
	if !ok {
		t.Fatal("could not convert the KubeletConfiguration to a typed object")
	}
	return kubeletCfg
}

func TestRunWaitControlPlanePhaseUsesPatchedKubeletHealthz(t *testing.T) {
	// Non-default values, so that every case fails if the health check ignores the patches.
	const (
		clusterAddress = "127.0.0.3"
		clusterPort    = int32(10299)
	)

	tests := []struct {
		name            string
		patchFile       string
		patch           string
		expectedAddress string
		expectedPort    int32
	}{
		{
			name:            "no patches",
			expectedAddress: clusterAddress,
			expectedPort:    clusterPort,
		},
		{
			name:            "patch moves the healthz endpoint",
			patchFile:       "kubeletconfiguration.yaml",
			patch:           "healthzBindAddress: 127.0.0.2\nhealthzPort: 10300\n",
			expectedAddress: "127.0.0.2",
			expectedPort:    10300,
		},
		{
			name:            "JSON patch replaces the healthz port with null",
			patchFile:       "kubeletconfiguration+json.json",
			patch:           `[{"op": "replace", "path": "/healthzPort", "value": null}]`,
			expectedAddress: clusterAddress,
			expectedPort:    constants.KubeletHealthzPort,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &kubeadmapi.InitConfiguration{
				Timeouts: &kubeadmapi.Timeouts{
					KubeletHealthCheck: &metav1.Duration{Duration: time.Second},
				},
			}
			componentconfigs.Default(&cfg.ClusterConfiguration, &cfg.LocalAPIEndpoint, &cfg.NodeRegistration)
			clusterKubeletCfg := kubeletConfigOf(t, &cfg.ClusterConfiguration)
			clusterKubeletCfg.HealthzBindAddress = clusterAddress
			clusterKubeletCfg.HealthzPort = ptr.To(clusterPort)

			var patchesDir string
			if tc.patchFile != "" {
				patchesDir = t.TempDir()
				if err := os.WriteFile(filepath.Join(patchesDir, tc.patchFile), []byte(tc.patch), 0644); err != nil {
					t.Fatalf("could not write patch file: %v", err)
				}
			}

			recorder := &kubeletHealthzRecorder{}
			defer func(f func(bool, time.Duration, clientset.Interface, io.Writer) (apiclient.Waiter, error)) {
				newControlPlaneWaiter = f
			}(newControlPlaneWaiter)
			newControlPlaneWaiter = func(bool, time.Duration, clientset.Interface, io.Writer) (apiclient.Waiter, error) {
				return recorder, nil
			}

			data := &waitControlPlaneTestData{cfg: cfg, patchesDir: patchesDir}
			if err := runWaitControlPlanePhase(data); !errors.Is(err, errStopWaiting) {
				t.Fatalf("expected the phase to stop after the kubelet health check, got: %v", err)
			}

			if recorder.address != tc.expectedAddress || recorder.port != tc.expectedPort {
				t.Errorf("the kubelet health check used %s:%d, expected %s:%d",
					recorder.address, recorder.port, tc.expectedAddress, tc.expectedPort)
			}

			// The upload-config phase later stores this KubeletConfiguration in the cluster-wide
			// kubelet-config ConfigMap, so node-specific patches must not leak into it.
			clusterKubeletCfg = kubeletConfigOf(t, &cfg.ClusterConfiguration)
			gotPort := ptr.Deref(clusterKubeletCfg.HealthzPort, 0)
			if clusterKubeletCfg.HealthzBindAddress != clusterAddress || gotPort != clusterPort {
				t.Errorf("the cluster-wide KubeletConfiguration changed to %s:%d, expected it to stay %s:%d",
					clusterKubeletCfg.HealthzBindAddress, gotPort, clusterAddress, clusterPort)
			}
		})
	}
}
