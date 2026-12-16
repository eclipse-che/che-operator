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
	openvsxcommon "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-common"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
)

var _ = Describe("OpenVSXServerReconciler extension auto-update", func() {
	var reconciler *OpenVSXServerReconciler

	// buildCheContext builds a CheContext with the given auto-update configuration set on the
	// CheCluster before it is created in the cluster. The spec must be complete at Build() time:
	// the fake client resets the in-memory CheCluster from its stored copy on every status
	// update, which would wipe any mutation made afterwards.
	buildCheContext := func(autoUpdate *chev2.ExtensionAutoUpdate) *chetypes.CheContext {
		cheCluster := newOpenVSXCheCluster()
		cheCluster.Spec.Components.OpenVSXRegistry.ExtensionAutoUpdate = autoUpdate
		return test.NewCheContextBuilder().WithCheCluster(cheCluster).Build()
	}

	// persistCheCluster writes an in-memory spec change back into the cluster so that it
	// survives the reset described in buildCheContext.
	persistCheCluster := func(cheCtx *chetypes.CheContext) {
		Expect(cheCtx.ClusterAPI.Client.Update(cheCtx.Context, cheCtx.CheCluster)).To(Succeed())
	}

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()
	})

	It("should create the CronJob when auto-update is enabled", func() {
		cheCtx := buildCheContext(&chev2.ExtensionAutoUpdate{Enable: new(true)})

		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectFound(cronJobKey(cheCtx), &batchv1.CronJob{})).To(Succeed())
	})

	It("should not create the CronJob when auto-update is not configured", func() {
		cheCtx := buildCheContext(nil)

		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectNotFound(cronJobKey(cheCtx), &batchv1.CronJob{})).
			To(Succeed(), "CronJob should not be created when auto-update is not configured")
	})

	It("should delete the CronJob when auto-update is disabled", func() {
		cheCtx := buildCheContext(&chev2.ExtensionAutoUpdate{Enable: new(true)})

		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectFound(cronJobKey(cheCtx), &batchv1.CronJob{})).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.ExtensionAutoUpdate.Enable = new(false)
		persistCheCluster(cheCtx)

		_, done, err = reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectNotFound(cronJobKey(cheCtx), &batchv1.CronJob{})).
			To(Succeed(), "CronJob should be deleted when auto-update is disabled")
	})

	It("should delete the CronJob when the registry is disabled", func() {
		cheCtx := buildCheContext(&chev2.ExtensionAutoUpdate{Enable: new(true)})

		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectFound(cronJobKey(cheCtx), &batchv1.CronJob{})).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = new(false)
		persistCheCluster(cheCtx)

		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
		Expect(test.ExpectNotFound(cronJobKey(cheCtx), &batchv1.CronJob{})).
			To(Succeed(), "CronJob should be deleted when OpenVSX registry is disabled")
	})

	Describe("CronJob spec", func() {
		var cheCtx *chetypes.CheContext

		buildCronJob := func(autoUpdate *chev2.ExtensionAutoUpdate) *batchv1.CronJob {
			cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.ExtensionAutoUpdate = autoUpdate

			cronJob, err := reconciler.buildExtensionsAutoUpdateCronJob(cheCtx)
			Expect(err).NotTo(HaveOccurred())
			Expect(cronJob).NotTo(BeNil())

			return cronJob
		}

		BeforeEach(func() {
			cheCtx = buildCheContext(nil)
		})

		It("should use the configured schedule, engine version and excluded extensions", func() {
			customSchedule := "0 */6 * * *"
			engineVersion := "1.92.0"
			excludeExtensions := []string{"redhat.java", "redhat.vscode-xml"}

			cheCtx.CheCluster.Status.CheURL = "https://eclipse-che.apps.example.com"
			cheCtx.CheHost = "eclipse-che.apps.example.com"

			cronJob := buildCronJob(&chev2.ExtensionAutoUpdate{
				Enable:              new(true),
				Schedule:            new(customSchedule),
				VSCodeEngineVersion: new(engineVersion),
				ExcludedExtensions:  excludeExtensions,
			})

			Expect(cronJob.Spec.Schedule).To(Equal(customSchedule))
			Expect(cronJob.Spec.ConcurrencyPolicy).To(Equal(batchv1.ForbidConcurrent))

			container := cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers[0]
			Expect(container.Image).To(Equal(defaults.GetOpenVSXImage(cheCtx.CheCluster)))

			envs := envMap(container.Env)
			Expect(envs).To(HaveKeyWithValue("OVSX_REGISTRY_URL", getOpenVSXInternalURL(cheCtx)))
			Expect(envs).To(HaveKeyWithValue("VSCODE_ENGINE_VERSION", engineVersion))
			Expect(envs).To(HaveKeyWithValue("EXCLUDE_EXTENSIONS", "redhat.java,redhat.vscode-xml"))
			Expect(envs).To(HaveKeyWithValue("OVSX_FORWARDED_HOST", "eclipse-che.apps.example.com"))

			patEnv := findEnvVar(container.Env, "OVSX_PAT")
			Expect(patEnv).NotTo(BeNil(), "OVSX_PAT env var should be present")
			Expect(patEnv.ValueFrom).NotTo(BeNil())
			Expect(patEnv.ValueFrom.SecretKeyRef).NotTo(BeNil())
			Expect(patEnv.ValueFrom.SecretKeyRef.Name).To(Equal(openvsxcommon.GetCredentialsSecretName(cheCtx)))
			Expect(patEnv.ValueFrom.SecretKeyRef.Key).To(Equal("openvsx-publisher-token"))
		})

		It("should fall back to the default schedule", func() {
			cronJob := buildCronJob(&chev2.ExtensionAutoUpdate{Enable: new(true)})
			Expect(cronJob.Spec.Schedule).To(Equal(extensionAutoUpdaterSchedule))
		})

		It("should not set VSCODE_ENGINE_VERSION when no engine version is configured", func() {
			cronJob := buildCronJob(&chev2.ExtensionAutoUpdate{Enable: new(true)})

			container := cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers[0]
			Expect(envVarNames(container.Env)).NotTo(ContainElement("VSCODE_ENGINE_VERSION"),
				"VSCODE_ENGINE_VERSION should not be set when vsCodeEngineVersion is omitted")
		})

		It("should not set EXCLUDE_EXTENSIONS when no extensions are excluded", func() {
			cronJob := buildCronJob(&chev2.ExtensionAutoUpdate{Enable: new(true)})

			container := cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers[0]
			Expect(envVarNames(container.Env)).NotTo(ContainElement("EXCLUDE_EXTENSIONS"),
				"EXCLUDE_EXTENSIONS should not be set when excludeExtensions is empty")
		})

		It("should include the proxy environment", func() {
			cheCtx.Proxy.HttpProxy = "http://proxy.example.com:3128"
			cheCtx.Proxy.HttpsProxy = "http://proxy.example.com:3128"
			cheCtx.Proxy.NoProxy = "localhost,.svc,.cluster.local"

			cronJob := buildCronJob(&chev2.ExtensionAutoUpdate{Enable: new(true)})

			container := cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers[0]
			envs := envMap(container.Env)
			Expect(envs).To(HaveKeyWithValue("http_proxy", cheCtx.Proxy.HttpProxy))
			Expect(envs).To(HaveKeyWithValue("https_proxy", cheCtx.Proxy.HttpsProxy))
			Expect(envs).To(HaveKeyWithValue("no_proxy", cheCtx.Proxy.NoProxy))
			Expect(envs).To(HaveKeyWithValue("HTTP_PROXY", cheCtx.Proxy.HttpProxy))
			Expect(envs).To(HaveKeyWithValue("HTTPS_PROXY", cheCtx.Proxy.HttpsProxy))
			Expect(envs).To(HaveKeyWithValue("NO_PROXY", cheCtx.Proxy.NoProxy))
		})
	})
})
