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
	"strings"

	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	openvsxdatabase "github.com/eclipse-che/che-operator/pkg/reconciler/openvsx/openvsx-database"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var _ = Describe("OpenVSXServerReconciler database provisioning", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *OpenVSXServerReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.OpenShiftV4)

		reconciler = NewReconciler()
		cheCtx = test.NewCheContextBuilder().WithCheCluster(newOpenVSXCheCluster()).Build()
	})

	// The provision Job writes into a schema openvsx-server migrates on startup, so it must
	// not be created before the server Deployment reports ready.
	It("should not create the provision Job before the server Deployment is ready", func() {
		// Simulate a Deployment that exists but is not available yet.
		notReadyDeployment := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      serverComponentName,
				Namespace: cheCtx.CheCluster.Namespace,
			},
			Status: appsv1.DeploymentStatus{
				UnavailableReplicas: 1,
			},
		}
		Expect(cheCtx.ClusterAPI.Client.Create(cheCtx.Context, notReadyDeployment)).To(Succeed())

		_, done, err := reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred())
		Expect(done).To(BeFalse(), "reconciler should wait for the server to become ready")
		Expect(test.ExpectNotFound(provisionJobKey(cheCtx), &batchv1.Job{})).To(Succeed())

		markServerDeploymentAvailable(cheCtx)

		job := &batchv1.Job{}
		_, done, err = reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred(), "reconciler should wait for the provision Job to complete")
		Expect(done).To(BeFalse())
		Expect(test.ExpectFound(provisionJobKey(cheCtx), job)).To(Succeed())
		Expect(job.OwnerReferences).NotTo(BeEmpty(),
			"the Job must be owned by the CheCluster so that it is garbage collected")
	})

	// The publisher Job authenticates with the token the provision Job inserts, so it must not
	// start until the provisioning has actually succeeded.
	It("should not create the publisher Job before provisioning completes", func() {
		_, _, err := reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred(), "reconciler should wait for the provision Job to complete")

		Expect(test.ExpectNotFound(publishJobKey(cheCtx), &batchv1.Job{})).
			To(Succeed(), "publisher Job must not be created while the provision Job is still running")

		markDatabaseProvisionJobComplete(cheCtx)

		_, done, err := reconciler.Reconcile(cheCtx)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectFound(publishJobKey(cheCtx), &batchv1.Job{})).To(Succeed())
	})

	// A Job that exhausted its backoff limit must be recreated: provisioning is idempotent and
	// a failure usually means it raced something that has since finished.
	It("should recreate the provision Job after it failed", func() {
		_, _, err := reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred())
		Expect(test.ExpectFound(provisionJobKey(cheCtx), &batchv1.Job{})).To(Succeed())

		markDatabaseProvisionJobFailed(cheCtx)

		_, done, err := reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred())
		Expect(done).To(BeFalse())
		Expect(test.ExpectNotFound(provisionJobKey(cheCtx), &batchv1.Job{})).
			To(Succeed(), "the failed Job should be deleted so that it is retried")

		_, done, err = reconciler.Reconcile(cheCtx)
		Expect(err).To(HaveOccurred())
		Expect(done).To(BeFalse())
		Expect(test.ExpectFound(provisionJobKey(cheCtx), &batchv1.Job{})).
			To(Succeed(), "the Job should be recreated")
	})

	// Without ON_ERROR_STOP psql logs a failed statement and still exits 0, which is what made
	// the broken provisioning silent.
	It("should stop the provision Job on an SQL error", func() {
		job := getDatabaseProvisionJobSpec(cheCtx)

		Expect(job.Spec.Template.Spec.Containers).To(HaveLen(1))

		command := job.Spec.Template.Spec.Containers[0].Command
		Expect(command).To(HaveLen(3))
		Expect(command[2]).To(ContainSubstring("ON_ERROR_STOP=1"))
		Expect(strings.Index(command[2], "ON_ERROR_STOP=1")).To(BeNumerically("<",
			strings.Index(command[2], "INSERT INTO")),
			"ON_ERROR_STOP must be set on the psql invocation running the inserts")
	})

	It("should delete the provision Job when the registry is disabled", func() {
		_, done, err := reconcileUntilDone(cheCtx, reconciler)
		Expect(err).NotTo(HaveOccurred())
		Expect(done).To(BeTrue())
		Expect(test.ExpectFound(provisionJobKey(cheCtx), &batchv1.Job{})).To(Succeed())

		cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = new(false)
		Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
		Expect(test.ExpectNotFound(provisionJobKey(cheCtx), &batchv1.Job{})).To(Succeed())
	})

	It("should provision users and tokens with credentials from the Secret", func() {
		job := getDatabaseProvisionJobSpec(cheCtx)

		Expect(job.Spec.Template.Spec.InitContainers).To(HaveLen(1))
		Expect(job.Spec.Template.Spec.Containers).To(HaveLen(1))

		envs := envMap(job.Spec.Template.Spec.Containers[0].Env)
		Expect(envs).To(HaveKeyWithValue("PGHOST", openvsxdatabase.ComponentName))

		for _, name := range []string{"OPENVSX_USER_PAT", "OPENVSX_ADMIN_PAT"} {
			envVar := findEnvVar(job.Spec.Template.Spec.Containers[0].Env, name)
			Expect(envVar).NotTo(BeNil())
			Expect(envVar.ValueFrom).NotTo(BeNil())
			Expect(envVar.ValueFrom.SecretKeyRef).NotTo(BeNil())
		}
	})
})
