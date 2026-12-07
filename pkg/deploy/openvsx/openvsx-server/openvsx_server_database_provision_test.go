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

package openvsx_server

import (
	"strings"
	"testing"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/constants"
	"github.com/eclipse-che/che-operator/pkg/common/test"
	"github.com/stretchr/testify/assert"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

func newOpenVSXCheContext() *chetypes.CheContext {
	return test.NewCtxBuilder().WithCheCluster(
		&chev2.CheCluster{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "eclipse-che",
				Namespace: "eclipse-che",
			},
			Spec: chev2.CheClusterSpec{
				Components: chev2.CheClusterComponents{
					OpenVSXRegistry: chev2.OpenVSXRegistry{
						Enable: ptr.To(true),
					},
				},
			},
		},
	).Build()
}

func provisionJobExists(cheCtx *chetypes.CheContext, job *batchv1.Job) bool {
	return test.IsObjectExists(cheCtx.ClusterAPI.Client, provisionJobKey(cheCtx), job)
}

// The provision Job writes into a schema openvsx-server migrates on startup, so it must
// not be created before the server reports ready.
func TestDatabaseProvisionJobIsNotCreatedBeforeServerIsReady(t *testing.T) {
	cheCtx := newOpenVSXCheContext()
	reconciler := NewOpenVSXServerReconciler()

	_, done, err := reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.False(t, done, "reconciler should wait for the server to become ready")
	assert.False(t, provisionJobExists(cheCtx, &batchv1.Job{}))

	markServerDeploymentAvailable(cheCtx)

	job := &batchv1.Job{}
	_, done, err = reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.False(t, done, "reconciler should wait for the provision Job to complete")
	assert.True(t, provisionJobExists(cheCtx, job))
	assert.NotEmpty(t, job.OwnerReferences, "the Job must be owned by the CheCluster so that it is garbage collected")
}

// The publisher Job authenticates with the token the provision Job inserts, so it must not
// start until the provisioning has actually succeeded.
func TestPublishJobWaitsForDatabaseProvisioning(t *testing.T) {
	cheCtx := newOpenVSXCheContext()
	reconciler := NewOpenVSXServerReconciler()

	publishJobKey := types.NamespacedName{
		Name:      constants.OpenVSXServerExtensionPublishJobName,
		Namespace: cheCtx.CheCluster.Namespace,
	}

	_, _, err := reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	markServerDeploymentAvailable(cheCtx)

	_, _, err = reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.False(t,
		test.IsObjectExists(cheCtx.ClusterAPI.Client, publishJobKey, &batchv1.Job{}),
		"publisher Job must not be created while the provision Job is still running",
	)

	markDatabaseProvisionJobComplete(cheCtx)

	_, done, err := reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.True(t, done)
	assert.True(t, test.IsObjectExists(cheCtx.ClusterAPI.Client, publishJobKey, &batchv1.Job{}))
}

// A Job that exhausted its backoff limit must be recreated: provisioning is idempotent and
// a failure usually means it raced something that has since finished.
func TestDatabaseProvisionJobIsRecreatedAfterFailure(t *testing.T) {
	cheCtx := newOpenVSXCheContext()
	reconciler := NewOpenVSXServerReconciler()

	_, _, err := reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	markServerDeploymentAvailable(cheCtx)

	_, _, err = reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.True(t, provisionJobExists(cheCtx, &batchv1.Job{}))

	markDatabaseProvisionJobFailed(cheCtx)

	_, done, err := reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.False(t, done)
	assert.False(t, provisionJobExists(cheCtx, &batchv1.Job{}), "the failed Job should be deleted so that it is retried")

	_, done, err = reconciler.Reconcile(cheCtx)
	assert.NoError(t, err)
	assert.False(t, done)
	assert.True(t, provisionJobExists(cheCtx, &batchv1.Job{}), "the Job should be recreated")
}

// Without ON_ERROR_STOP psql logs a failed statement and still exits 0, which is what made
// the broken provisioning silent.
func TestDatabaseProvisionJobStopsOnSQLError(t *testing.T) {
	cheCtx := newOpenVSXCheContext()

	job := getDatabaseProvisionJobSpec(cheCtx)
	if !assert.Len(t, job.Spec.Template.Spec.Containers, 1) {
		return
	}

	command := job.Spec.Template.Spec.Containers[0].Command
	if !assert.Len(t, command, 3) {
		return
	}

	assert.Contains(t, command[2], "ON_ERROR_STOP=1")
	assert.True(t,
		strings.Index(command[2], "ON_ERROR_STOP=1") < strings.Index(command[2], "INSERT INTO"),
		"ON_ERROR_STOP must be set on the psql invocation running the inserts",
	)
}

func TestDatabaseProvisionJobIsDeletedWhenRegistryDisabled(t *testing.T) {
	cheCtx := newOpenVSXCheContext()
	reconciler := NewOpenVSXServerReconciler()

	test.EnsureReconcile(t, cheCtx, reconcileWithReadyDeployment(reconciler))
	assert.True(t, provisionJobExists(cheCtx, &batchv1.Job{}))

	cheCtx.CheCluster.Spec.Components.OpenVSXRegistry.Enable = ptr.To(false)
	test.EnsureReconcile(t, cheCtx, reconciler.Reconcile)
	assert.False(t, provisionJobExists(cheCtx, &batchv1.Job{}))
}
