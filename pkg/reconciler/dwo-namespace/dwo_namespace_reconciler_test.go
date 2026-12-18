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

package dwonamespace

import (
	"errors"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/dwo"
	"github.com/eclipse-che/che-operator/pkg/common/infrastructure"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

var _ = Describe("DWONamespaceReconciler", func() {
	var (
		cheCtx     *chetypes.CheContext
		reconciler *DWONamespaceReconciler
	)

	BeforeEach(func() {
		test.StartOn(infrastructure.Kubernetes)

		reconciler = NewReconciler()
	})

	Describe("Reconcile", func() {
		It("should discover the DevWorkspace Operator namespace", func() {
			cheCtx = test.NewCheContextBuilder().
				WithObjects(newDWOPod("dwo", "devworkspace-controller")).
				Build()
			cheCtx.DWONamespace = ""

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
			Expect(cheCtx.DWONamespace).To(Equal("devworkspace-controller"))
		})

		It("should discover the namespace when several operator pods run in the same namespace", func() {
			cheCtx = test.NewCheContextBuilder().
				WithObjects(
					newDWOPod("dwo-a", "devworkspace-controller"),
					newDWOPod("dwo-b", "devworkspace-controller"),
				).
				Build()
			cheCtx.DWONamespace = ""

			Expect(test.ReconcileTwice(cheCtx, reconciler.Reconcile)).To(Succeed())
			Expect(cheCtx.DWONamespace).To(Equal("devworkspace-controller"))
		})

		It("should return a NotReadyError when the DevWorkspace Operator is not installed", func() {
			cheCtx = test.NewCheContextBuilder().Build()
			cheCtx.DWONamespace = ""

			result, done, err := reconciler.Reconcile(cheCtx)
			Expect(result).To(Equal(reconcile.Result{}))
			Expect(done).To(BeFalse())
			Expect(err).To(HaveOccurred())

			var notReadyErr *cheerrors.NotReadyError
			Expect(errors.As(err, &notReadyErr)).To(BeTrue())
			Expect(notReadyErr.RequeueAfter).NotTo(BeZero())
			Expect(notReadyErr.Message).NotTo(BeEmpty())
			Expect(cheCtx.DWONamespace).To(BeEmpty())
		})

		It("should fail when operator pods are found across different namespaces", func() {
			cheCtx = test.NewCheContextBuilder().
				WithObjects(
					newDWOPod("dwo-a", "devworkspace-controller"),
					newDWOPod("dwo-b", "other-namespace"),
				).
				Build()
			cheCtx.DWONamespace = ""

			result, done, err := reconciler.Reconcile(cheCtx)
			Expect(result).To(Equal(reconcile.Result{}))
			Expect(done).To(BeFalse())
			Expect(err).To(MatchError(dwo.ErrMultipleOperatorNamespaces))

			var retryErr *cheerrors.RetryError
			Expect(errors.As(err, &retryErr)).To(BeTrue())
			Expect(retryErr.RequeueAfter).NotTo(BeZero())
			Expect(retryErr.Message).NotTo(BeEmpty())
			Expect(cheCtx.DWONamespace).To(BeEmpty())
		})
	})
})

func newDWOPod(name string, namespace string) client.Object {
	pod := test.NewDWOPod(namespace, "project-clone:dwo")
	pod.Name = name
	return pod
}
