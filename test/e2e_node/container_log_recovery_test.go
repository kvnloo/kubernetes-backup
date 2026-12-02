//go:build linux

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

package e2enode

import (
	"context"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	runtimeapi "k8s.io/cri-api/pkg/apis/runtime/v1"
	"k8s.io/klog/v2"
	kubelettypes "k8s.io/kubelet/pkg/types"
	kubecontainer "k8s.io/kubernetes/pkg/kubelet/container"
	"k8s.io/kubernetes/test/e2e/framework"
	e2epod "k8s.io/kubernetes/test/e2e/framework/pod"
	admissionapi "k8s.io/pod-security-admission/api"
)

var _ = SIGDescribe("ContainerLogRecovery", framework.WithSerial(), framework.WithDisruptive(), func() {
	f := framework.NewDefaultFramework("container-log-recovery")
	f.NamespacePodSecurityLevel = admissionapi.LevelBaseline

	ginkgo.It("should prune older orphaned logs when restarting a container after runtime state is lost", func(ctx context.Context) {
		const containerName = "log-writer"
		const logMessage = "container is running"
		podClient := e2epod.NewPodClient(f)
		pod := podClient.CreateSync(ctx, &v1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "log-recovery"},
			Spec: v1.PodSpec{
				RestartPolicy: v1.RestartPolicyAlways,
				Containers: []v1.Container{{
					Name:    containerName,
					Image:   busyboxImage,
					Command: []string{"sh", "-c", "echo '" + logMessage + "'; exec sleep 3600"},
				}},
			},
		})
		ginkgo.DeferCleanup(podClient.DeleteSync, pod.Name, metav1.DeleteOptions{}, f.Timeouts.PodDelete)

		gomega.Expect(pod.Status.ContainerStatuses).To(gomega.HaveLen(1))
		initialID := pod.Status.ContainerStatuses[0].ContainerID
		runtimeService, _, err := getCRIClient(ctx)
		framework.ExpectNoError(err, "connect to the container runtime")
		containerID := kubecontainer.ParseContainerID(klog.FromContext(ctx), initialID).ID
		status, err := runtimeService.ContainerStatus(ctx, containerID, false)
		framework.ExpectNoError(err, "get the original container log path from CRI")
		logPath := status.GetStatus().GetLogPath()
		gomega.Expect(logPath).To(gomega.HaveSuffix("/0.log"), "original container log path")
		logDir := filepath.Dir(logPath)

		ginkgo.By("Removing the pod's container records while kubelet is stopped")
		withStoppedKubelet(ctx, f, false, func() {
			framework.ExpectNoError(runtimeService.StopContainer(ctx, containerID, 0), "stop the original container")
			framework.ExpectNoError(runtimeService.RemoveContainer(ctx, containerID), "remove the original container from CRI")
			containers, err := runtimeService.ListContainers(ctx, &runtimeapi.ContainerFilter{
				LabelSelector: map[string]string{kubelettypes.KubernetesPodUIDLabel: string(pod.UID)},
			})
			framework.ExpectNoError(err, "list CRI containers for pod %s", pod.Name)
			gomega.Expect(containers).To(gomega.BeEmpty(), "the runtime should have no container records for pod %s", pod.Name)

			// Seed two attempts after removing the container because runtimes can remove its logs too.
			framework.ExpectNoError(os.MkdirAll(logDir, 0755), "create the container log directory %q", logDir)
			for _, name := range []string{"0.log", "0.log.20260101-000000", "1.log", "1.log.20260101-000000", "notes.txt"} {
				framework.ExpectNoError(os.WriteFile(filepath.Join(logDir, name), []byte("orphaned log fixture\n"), 0644), "seed log directory entry %q", name)
			}
		})

		ginkgo.By("Waiting for the container to restart using the attempt recovered from disk")
		gomega.Eventually(ctx, func(g gomega.Gomega) {
			current, err := podClient.Get(ctx, pod.Name, metav1.GetOptions{})
			g.Expect(err).NotTo(gomega.HaveOccurred())
			g.Expect(current.Status.ContainerStatuses).To(gomega.HaveLen(1))
			container := current.Status.ContainerStatuses[0]
			g.Expect(container.State.Running).NotTo(gomega.BeNil())
			g.Expect(container.ContainerID).NotTo(gomega.Equal(initialID))
			g.Expect(container.RestartCount).To(gomega.Equal(int32(2)))
		}, f.Timeouts.PodStart, f.Timeouts.Poll).Should(gomega.Succeed())

		ginkgo.By("Checking that kubelet keeps the latest orphaned logs and the new container can serve logs")
		entries, err := os.ReadDir(logDir)
		framework.ExpectNoError(err, "read recovered container log directory %q", logDir)
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		gomega.Expect(names).To(gomega.ConsistOf("1.log", "1.log.20260101-000000", "2.log", "notes.txt"))
		gomega.Eventually(ctx, func(ctx context.Context) (string, error) {
			return e2epod.GetPodLogs(ctx, f.ClientSet, pod.Namespace, pod.Name, containerName)
		}, f.Timeouts.PodStart, f.Timeouts.Poll).Should(gomega.ContainSubstring(logMessage))
	})
})
