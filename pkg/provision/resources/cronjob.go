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

package resources

import (
	"time"

	"github.com/eclipse-che/che-operator/pkg/common/cheerrors"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/syncher"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var CronJob = &cronJobHandler{
	suppressDiff:       false,
	allowForceRecreate: true,
	diff: cmp.Options{
		cmpopts.IgnoreFields(batchv1.CronJob{}, "TypeMeta", "Status"),
		cmpopts.IgnoreFields(batchv1.CronJobSpec{}, "Suspend"),
		cmpopts.IgnoreFields(corev1.PodTemplateSpec{}, "ObjectMeta.Labels"),
		cmpopts.IgnoreFields(corev1.Container{}, "TerminationMessagePath", "TerminationMessagePolicy"),
		cmpopts.IgnoreFields(corev1.PodSpec{}, "DNSPolicy", "SchedulerName", "DeprecatedServiceAccount"),
		cmpopts.IgnoreFields(corev1.ConfigMapVolumeSource{}, "DefaultMode"),
		cmpopts.IgnoreFields(corev1.SecretVolumeSource{}, "DefaultMode"),
		cmp.Comparer(func(x, y resource.Quantity) bool { return x.Cmp(y) == 0 }),
	},
}

type cronJobHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *cronJobHandler) Sync(cheCtx *chetypes.CheContext, job *batchv1.CronJob) error {
	err := syncher.SyncObject(
		cheCtx,
		job,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
		client.PropagationPolicy(metav1.DeletePropagationBackground),
	)
	if err != nil {
		if errors.IsAlreadyExists(err) {
			return cheerrors.NewNotReadyError(job, 5*time.Second)
		}
		return err
	}

	actual := &batchv1.CronJob{}
	exists, err := h.Get(cheCtx, job.Name, job.Namespace, actual)
	if err != nil {
		return err
	} else if !exists {
		return cheerrors.NewNotReadyError(job, time.Second)
	}

	return nil
}

func (h *cronJobHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, job *batchv1.CronJob) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		job,
	)
}

func (h *cronJobHandler) Delete(cheCtx *chetypes.CheContext, name string, namespace string) error {
	return syncher.Delete(
		cheCtx,
		name,
		namespace,
		&batchv1.CronJob{},
		client.PropagationPolicy(metav1.DeletePropagationBackground),
	)
}
