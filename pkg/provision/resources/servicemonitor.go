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
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/provision/syncher"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
)

var ServiceMonitor = &serviceMonitorHandler{
	suppressDiff:       false,
	allowForceRecreate: false,
	diff: cmp.Options{
		cmpopts.IgnoreFields(monitoringv1.ServiceMonitor{}, "TypeMeta", "Status"),
	},
}

type serviceMonitorHandler struct {
	suppressDiff       bool
	allowForceRecreate bool
	diff               cmp.Options
}

func (h *serviceMonitorHandler) Sync(cheCtx *chetypes.CheContext, serviceMonitor *monitoringv1.ServiceMonitor) error {
	return syncher.SyncObject(
		cheCtx,
		serviceMonitor,
		h.diff,
		h.suppressDiff,
		h.allowForceRecreate,
	)
}

func (h *serviceMonitorHandler) Get(cheCtx *chetypes.CheContext, name string, namespace string, serviceMonitor *monitoringv1.ServiceMonitor) (bool, error) {
	return syncher.GetObject(
		cheCtx,
		name,
		namespace,
		serviceMonitor,
	)
}

func (h *serviceMonitorHandler) Delete(cheCtx *chetypes.CheContext, name string, namespace string) error {
	return syncher.Delete(
		cheCtx,
		name,
		namespace,
		&monitoringv1.ServiceMonitor{},
	)
}
