//
// Copyright (c) 2019-2026 Red Hat, Inc.
// This program and the accompanying materials are made
// available under the terms of the Eclipse Public License 2.0
// which is available at https://www.eclipse.org/legal/epl-2.0/
//
// SPDX-License-Identifier: EPL-2.0
//
// Contributors:
//   Red Hat, Inc. - initial API and implementation
//

package openvsxserver

import (
	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	defaults "github.com/eclipse-che/che-operator/pkg/common/operator-defaults"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/eclipse-che/che-operator/pkg/deploy/gateway"
	openvsxcommon "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-common"
	openvsxdatabase "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-database"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("OpenVSXServerReconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *OpenVSXServerReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()
		cheCtx = test.NewCheContextBuilder().WithCheCluster(newOpenVSXCheCluster()).Build()
	})

	It("should create all resources when the internal registry is enabled", func() {
		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())

		key := serverKey(cheCtx)
		Expect(test.ExpectFound(key, &appsv1.Deployment{})).To(Succeed())
		Expect(test.ExpectFound(key, &corev1.Service{})).To(Succeed())
		Expect(test.ExpectFound(key, &corev1.PersistentVolumeClaim{})).To(Succeed())
		Expect(test.ExpectFound(key, &corev1.ConfigMap{})).To(Succeed())
		Expect(test.ExpectFound(
			types.NamespacedName{Name: gateway.GetConfigmapName(serverComponentName), Namespace: cheCtx.CheCluster.Namespace},
			&corev1.ConfigMap{},
		)).To(Succeed())
		Expect(test.ExpectFound(
			types.NamespacedName{Name: publisherExtensionsConfigMapName, Namespace: cheCtx.CheCluster.Namespace},
			&corev1.ConfigMap{},
		)).To(Succeed())
		Expect(test.ExpectFound(publishJobKey(cheCtx), &batchv1.Job{})).To(Succeed())

		// the status must expose the public OpenVSX URL
		Expect(cheCtx.CheCluster.Status.OpenVSXURL).To(Equal(getOpenVSXServerPublicURL(cheCtx)))
	})

	It("should delete all resources when the internal registry is disabled", func() {
		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = new(false)
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())

		key := serverKey(cheCtx)
		Expect(test.ExpectNotFound(key, &appsv1.Deployment{})).To(Succeed())
		Expect(test.ExpectNotFound(key, &corev1.Service{})).To(Succeed())
		Expect(test.ExpectNotFound(key, &corev1.PersistentVolumeClaim{})).To(Succeed())
		Expect(test.ExpectNotFound(key, &corev1.ConfigMap{})).To(Succeed())
		Expect(test.ExpectNotFound(
			types.NamespacedName{Name: gateway.GetConfigmapName(serverComponentName), Namespace: cheCtx.CheCluster.Namespace},
			&corev1.ConfigMap{},
		)).To(Succeed())
		Expect(test.ExpectNotFound(
			types.NamespacedName{Name: publisherExtensionsConfigMapName, Namespace: cheCtx.CheCluster.Namespace},
			&corev1.ConfigMap{},
		)).To(Succeed())
		Expect(test.ExpectNotFound(publishJobKey(cheCtx), &batchv1.Job{})).To(Succeed())
		Expect(test.ExpectNotFound(provisionJobKey(cheCtx), &batchv1.Job{})).To(Succeed())
		Expect(test.ExpectNotFound(cronJobKey(cheCtx), &batchv1.CronJob{})).To(Succeed())
		Expect(cheCtx.CheCluster.Status.OpenVSXURL).To(BeEmpty())
	})

	It("should sync a PVC with the default claim size", func() {
		Expect(reconciler.syncPVC(cheCtx)).To(Succeed())

		pvc := &corev1.PersistentVolumeClaim{}
		Expect(test.ExpectFound(serverKey(cheCtx), pvc)).To(Succeed())
		Expect(pvc.Spec.Resources.Requests[corev1.ResourceStorage].Equal(resource.MustParse(pvcClaimSize))).To(BeTrue())
	})

	It("should update the claim size of the existing PVC when it is overridden in the CheCluster", func() {
		Expect(reconciler.syncPVC(cheCtx)).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Server = &chev2.OpenVSXServer{
			Storage: &chev2.PVC{
				ClaimSize: "4Gi",
			},
		}

		Expect(reconciler.syncPVC(cheCtx)).To(Succeed())

		pvc := &corev1.PersistentVolumeClaim{}
		Expect(test.ExpectFound(serverKey(cheCtx), pvc)).To(Succeed())
		Expect(pvc.Spec.Resources.Requests[corev1.ResourceStorage].Equal(resource.MustParse("4Gi"))).To(BeTrue())
		Expect(pvcClaimSize).NotTo(Equal("4Gi"))
	})

	It("should wait for the database in the Deployment init container", func() {
		deployment, err := reconciler.buildDeployment(cheCtx)
		Expect(err).NotTo(HaveOccurred())

		Expect(deployment.Spec.Template.Spec.InitContainers).To(HaveLen(1))

		ic := deployment.Spec.Template.Spec.InitContainers[0]
		Expect(ic.Name).To(Equal("wait-database"))
		Expect(ic.Image).To(Equal(defaults.GetOpenVSXDatabaseImage(cheCtx.CheCluster)))

		expectedSecretName := openvsxcommon.GetCredentialsSecretName(cheCtx)
		envs := envMap(ic.Env)
		Expect(envs).To(HaveKeyWithValue("PGHOST", openvsxdatabase.ComponentName))
		Expect(findEnvVar(ic.Env, "PGUSER").ValueFrom.SecretKeyRef.Name).To(Equal(expectedSecretName))
		Expect(findEnvVar(ic.Env, "PGDATABASE").ValueFrom.SecretKeyRef.Name).To(Equal(expectedSecretName))

		Expect(ic.Command).To(HaveLen(3))
		Expect(ic.Command[2]).To(ContainSubstring("pg_isready"))
		Expect(ic.Command[2]).To(ContainSubstring("120"), "expected timeout of 120 seconds in the command")

		Expect(ic.Resources.Requests).NotTo(BeNil(), "init container should have resource requests")
		Expect(ic.Resources.Limits).NotTo(BeNil(), "init container should have resource limits")
	})

	Describe("publisher Job", func() {
		It("should include the proxy environment", func() {
			cheCtx.Proxy.HttpProxy = "http://proxy.example.com:3128"
			cheCtx.Proxy.HttpsProxy = "http://proxy.example.com:3128"
			cheCtx.Proxy.NoProxy = "localhost,.svc,.cluster.local"

			_, done, err := reconcileUntilDone(cheCtx, reconciler)
			Expect(err).NotTo(HaveOccurred())
			Expect(done).To(BeTrue())

			job := &batchv1.Job{}
			Expect(test.ExpectFound(publishJobKey(cheCtx), job)).To(Succeed())

			envs := envMap(job.Spec.Template.Spec.Containers[0].Env)
			Expect(envs).To(HaveKeyWithValue("http_proxy", cheCtx.Proxy.HttpProxy))
			Expect(envs).To(HaveKeyWithValue("https_proxy", cheCtx.Proxy.HttpsProxy))
			Expect(envs).To(HaveKeyWithValue("no_proxy", cheCtx.Proxy.NoProxy))
			Expect(envs).To(HaveKeyWithValue("HTTP_PROXY", cheCtx.Proxy.HttpProxy))
			Expect(envs).To(HaveKeyWithValue("HTTPS_PROXY", cheCtx.Proxy.HttpsProxy))
			Expect(envs).To(HaveKeyWithValue("NO_PROXY", cheCtx.Proxy.NoProxy))
		})

		It("should resync when the proxy settings change", func() {
			_, done, err := reconcileUntilDone(cheCtx, reconciler)
			Expect(err).NotTo(HaveOccurred())
			Expect(done).To(BeTrue())

			job := &batchv1.Job{}
			Expect(test.ExpectFound(publishJobKey(cheCtx), job)).To(Succeed())
			Expect(findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "HTTP_PROXY")).To(BeNil())
			Expect(findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "HTTPS_PROXY")).To(BeNil())
			Expect(findEnvVar(job.Spec.Template.Spec.Containers[0].Env, "NO_PROXY")).To(BeNil())

			cheCtx.Proxy.HttpProxy = "http://proxy.example.com:3128"
			cheCtx.Proxy.HttpsProxy = "http://proxy.example.com:3128"
			cheCtx.Proxy.NoProxy = "localhost,.svc,.cluster.local"

			_, done, err = reconcileUntilDone(cheCtx, reconciler)
			Expect(err).NotTo(HaveOccurred())
			Expect(done).To(BeTrue())

			job = &batchv1.Job{}
			Expect(test.ExpectFound(publishJobKey(cheCtx), job)).To(Succeed())

			envs := envMap(job.Spec.Template.Spec.Containers[0].Env)
			Expect(envs).To(HaveKeyWithValue("HTTP_PROXY", cheCtx.Proxy.HttpProxy))
			Expect(envs).To(HaveKeyWithValue("HTTPS_PROXY", cheCtx.Proxy.HttpsProxy))
			Expect(envs).To(HaveKeyWithValue("NO_PROXY", cheCtx.Proxy.NoProxy))
		})
	})

	Describe("configuration", func() {
		It("should embed the application config into the ConfigMap", func() {
			Expect(reconciler.syncConfigMap(cheCtx)).To(Succeed())

			cm := &corev1.ConfigMap{}
			Expect(test.ExpectFound(serverKey(cheCtx), cm)).To(Succeed())
			Expect(cm.Data).To(HaveKeyWithValue("application.yml", applicationConfig))
			Expect(applicationConfig).To(ContainSubstring("jdbc:postgresql"))
			Expect(applicationConfig).To(ContainSubstring("context-path: /" + pathPrefix))
		})
	})
})
