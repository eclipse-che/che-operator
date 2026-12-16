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
	"errors"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func newOpenVSXCheCluster() *chev2.CheCluster {
	return &chev2.CheCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "eclipse-che",
			Namespace: "eclipse-che",
		},
		Spec: chev2.CheClusterSpec{
			Components: chev2.CheClusterComponents{
				OpenVSXRegistry: chev2.OpenVSXRegistry{
					Enable: new(true),
				},
			},
		},
	}
}

func serverKey(cheCtx *chetypes.CheContext) types.NamespacedName {
	return types.NamespacedName{Name: serverComponentName, Namespace: cheCtx.CheCluster.Namespace}
}

func provisionJobKey(cheCtx *chetypes.CheContext) types.NamespacedName {
	return types.NamespacedName{Name: databaseProvisionerComponentName, Namespace: cheCtx.CheCluster.Namespace}
}

func publishJobKey(cheCtx *chetypes.CheContext) types.NamespacedName {
	return types.NamespacedName{Name: extensionsPublisherComponentName, Namespace: cheCtx.CheCluster.Namespace}
}

func cronJobKey(cheCtx *chetypes.CheContext) types.NamespacedName {
	return types.NamespacedName{Name: extensionAutoUpdaterComponentName, Namespace: cheCtx.CheCluster.Namespace}
}

// reconcileUntilDone drives the reconciler to completion while simulating the parts of
// the cluster it waits for: the openvsx-server Deployment becoming available and the
// database provision Job completing. Each NotReady error unblocks one more reconcile stage.
func reconcileUntilDone(
	cheCtx *chetypes.CheContext,
	reconciler *OpenVSXServerReconciler,
) (reconcile.Result, bool, error) {
	var result reconcile.Result
	var done bool
	var err error

	for i := 0; i < 10; i++ {
		result, done, err = reconciler.Reconcile(cheCtx)
		if done || err == nil {
			break
		}

		var notReady *cheerrors.NotReadyError
		if !errors.As(err, &notReady) {
			break
		}

		switch notReady.Name {
		case databaseProvisionerComponentName:
			markDatabaseProvisionJobComplete(cheCtx)
		case serverComponentName:
			markServerDeploymentAvailable(cheCtx)
		default:
			break
		}
	}

	return result, done, err
}

func markServerDeploymentAvailable(cheCtx *chetypes.CheContext) {
	deployment := &appsv1.Deployment{}
	if exists, _ := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, serverKey(cheCtx), deployment); exists {
		// a real API server rejects availableReplicas greater than replicas/readyReplicas,
		// so all replica counters must be set together
		deployment.Status.Replicas = 1
		deployment.Status.ReadyReplicas = 1
		deployment.Status.AvailableReplicas = 1
		deployment.Status.UnavailableReplicas = 0
		deployment.Status.ObservedGeneration = deployment.Generation
		_ = cheCtx.ClusterAPI.Client.Status().Update(cheCtx.Context, deployment)
	}
}

func markDatabaseProvisionJobComplete(cheCtx *chetypes.CheContext) {
	setDatabaseProvisionJobCondition(cheCtx, batchv1.JobComplete)
}

func markDatabaseProvisionJobFailed(cheCtx *chetypes.CheContext) {
	setDatabaseProvisionJobCondition(cheCtx, batchv1.JobFailed)
}

func setDatabaseProvisionJobCondition(cheCtx *chetypes.CheContext, conditionType batchv1.JobConditionType) {
	job := &batchv1.Job{}
	if exists, _ := cheCtx.ClusterAPI.ClientWrapper.GetIgnoreNotFound(cheCtx.Context, provisionJobKey(cheCtx), job); exists {
		now := metav1.Now()

		if conditionType == batchv1.JobComplete {
			job.Status.Succeeded = 1
		} else {
			job.Status.Failed = 1
		}

		// a real API server validates the terminal job conditions: startTime and
		// completionTime are required for a finished job, and Complete=True/Failed=True
		// may only be set after the corresponding SuccessCriteriaMet/FailureTarget condition
		if job.Status.StartTime.IsZero() {
			job.Status.StartTime = &now
		}

		job.Status.CompletionTime = &now
		job.Status.Conditions = []batchv1.JobCondition{
			{
				Type:   conditionType,
				Status: corev1.ConditionTrue,
				Reason: "BackoffLimitExceeded",
			},
		}
		if conditionType == batchv1.JobComplete {
			job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{
				Type:   batchv1.JobSuccessCriteriaMet,
				Status: corev1.ConditionTrue,
				Reason: "BackoffLimitExceeded",
			})
		} else {
			job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{
				Type:   batchv1.JobFailureTarget,
				Status: corev1.ConditionTrue,
				Reason: "BackoffLimitExceeded",
			})
		}

		_ = cheCtx.ClusterAPI.Client.Status().Update(cheCtx.Context, job)
	}
}

func envMap(envVars []corev1.EnvVar) map[string]string {
	envs := make(map[string]string, len(envVars))
	for _, e := range envVars {
		envs[e.Name] = e.Value
	}

	return envs
}

func envVarNames(envVars []corev1.EnvVar) []string {
	names := make([]string, len(envVars))
	for i, e := range envVars {
		names[i] = e.Name
	}

	return names
}

func findEnvVar(envVars []corev1.EnvVar, name string) *corev1.EnvVar {
	for i := range envVars {
		if envVars[i].Name == name {
			return &envVars[i]
		}
	}

	return nil
}

func getDatabaseProvisionJobSpec(cheCtx *chetypes.CheContext) *batchv1.Job {
	reconciler := NewReconciler()
	return reconciler.buildDatabaseProvisionJob(cheCtx)
}
