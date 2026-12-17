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
	"fmt"
	"slices"

	chev2 "github.com/eclipse-che/che-operator/api/v2"
	"github.com/eclipse-che/che-operator/pkg/common/chetypes"
	"github.com/eclipse-che/che-operator/pkg/common/utils"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var Container = &containerHandler{}

type containerHandler struct{}

// Customize trims CPU limits when the namespace has no LimitRange, then applies user overrides
// from the CheCluster CR to the containers in place.
func (h *containerHandler) Customize(
	cheCtx *chetypes.CheContext,
	namespace string,
	containers []corev1.Container,
	overrides []chev2.Container,
) error {
	if err := h.trimCPULimit(cheCtx, namespace, containers, overrides); err != nil {
		return err
	}

	h.applyOverrides(containers, overrides)

	return nil
}

func (h *containerHandler) applyOverrides(containers []corev1.Container, overrides []chev2.Container) {
	for index := range containers {
		h.applyContainerOverrides(&containers[index], h.findOverrideForContainer(containers[index], overrides, containers))
	}
}

func (h *containerHandler) applyContainerOverrides(container *corev1.Container, overrides *chev2.Container) {
	if overrides == nil {
		return
	}

	container.Image = utils.ValueOrDef(overrides.Image, container.Image)

	if overrides.ImagePullPolicy != "" {
		container.ImagePullPolicy = overrides.ImagePullPolicy
	} else if overrides.Image != "" || container.ImagePullPolicy == "" {
		container.ImagePullPolicy = corev1.PullPolicy(utils.GetPullPolicyFromDockerImage(container.Image))
	}

	for _, overrideEnv := range overrides.Env {
		index := slices.IndexFunc(container.Env, func(e corev1.EnvVar) bool { return e.Name == overrideEnv.Name })
		if index == -1 {
			container.Env = append(container.Env, overrideEnv)
		} else {
			container.Env[index] = overrideEnv
		}
	}

	for _, vm := range overrides.VolumeMounts {
		index := slices.IndexFunc(container.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == vm.Name })
		if index == -1 {
			container.VolumeMounts = append(container.VolumeMounts, vm)
		} else {
			container.VolumeMounts[index] = vm
		}
	}

	if overrides.Resources != nil {
		h.applyResourcesOverrides(&container.Resources.Requests, overrides.Resources.Requests)
		h.applyResourcesOverrides(&container.Resources.Limits, overrides.Resources.Limits)
	}

	if overrides.SecurityContext != nil {
		h.applySecurityContextOverrides(container, overrides.SecurityContext)
	}
}

// trimCPULimit removes the CPU limit from containers when the namespace has no LimitRange,
// unless the user overrides that container's CPU limit.
// See details at https://github.com/eclipse/che/issues/22198
func (h *containerHandler) trimCPULimit(
	cheCtx *chetypes.CheContext,
	namespace string,
	containers []corev1.Container,
	overrides []chev2.Container,
) error {
	var toTrim []*corev1.Container

	for index := range containers {
		container := &containers[index]
		if _, ok := container.Resources.Limits[corev1.ResourceCPU]; !ok {
			continue
		}

		override := h.findOverrideForContainer(containers[index], overrides, containers)
		if override != nil &&
			override.Resources != nil &&
			override.Resources.Limits != nil &&
			override.Resources.Limits.Cpu != nil {
			continue
		}

		toTrim = append(toTrim, container)
	}

	if len(toTrim) == 0 {
		return nil
	}

	cw := cheCtx.ClusterAPI.NonCachingClientWrapper
	items, err := cw.List(cheCtx.Context, &corev1.LimitRangeList{}, &client.ListOptions{Namespace: namespace})
	if err != nil {
		return fmt.Errorf("failed to list LimitRange in %s: %w", namespace, err)
	}

	if len(items) == 0 {
		for _, container := range toTrim {
			delete(container.Resources.Limits, corev1.ResourceCPU)
		}
	}

	return nil
}

func (h *containerHandler) findOverrideForContainer(
	container corev1.Container,
	overrides []chev2.Container,
	allContainers []corev1.Container,
) *chev2.Container {
	if len(overrides) == 0 {
		return nil
	}

	if len(allContainers) == 1 {
		return &overrides[0]
	}

	return utils.Find(overrides, func(o chev2.Container) bool { return o.Name == container.Name })
}

// applyResourcesOverrides merges the overridden memory and CPU values into the container
// resource list. A zero override value removes the entry, so users can drop a default
// request or limit by setting it to 0.
func (h *containerHandler) applyResourcesOverrides(list *corev1.ResourceList, overrides *chev2.ResourceList) {
	if overrides == nil {
		return
	}

	if *list == nil {
		*list = corev1.ResourceList{}
	}

	if overrides.Memory != nil {
		if overrides.Memory.IsZero() {
			delete(*list, corev1.ResourceMemory)
		} else {
			(*list)[corev1.ResourceMemory] = *overrides.Memory
		}
	}

	if overrides.Cpu != nil {
		if overrides.Cpu.IsZero() {
			delete(*list, corev1.ResourceCPU)
		} else {
			(*list)[corev1.ResourceCPU] = *overrides.Cpu
		}
	}

	if len(*list) == 0 {
		*list = nil
	}
}

func (h *containerHandler) applySecurityContextOverrides(container *corev1.Container, overrides *corev1.SecurityContext) {
	if overrides == nil {
		return
	}

	if container.SecurityContext == nil {
		container.SecurityContext = &corev1.SecurityContext{}
	}

	if overrides.Capabilities != nil {
		container.SecurityContext.Capabilities = overrides.Capabilities.DeepCopy()
	}
	if overrides.Privileged != nil {
		container.SecurityContext.Privileged = new(*overrides.Privileged)
	}
	if overrides.SELinuxOptions != nil {
		container.SecurityContext.SELinuxOptions = overrides.SELinuxOptions.DeepCopy()
	}
	if overrides.WindowsOptions != nil {
		container.SecurityContext.WindowsOptions = overrides.WindowsOptions.DeepCopy()
	}
	if overrides.RunAsUser != nil {
		container.SecurityContext.RunAsUser = new(*overrides.RunAsUser)
	}
	if overrides.RunAsGroup != nil {
		container.SecurityContext.RunAsGroup = new(*overrides.RunAsGroup)
	}
	if overrides.RunAsNonRoot != nil {
		container.SecurityContext.RunAsNonRoot = new(*overrides.RunAsNonRoot)
	}
	if overrides.ReadOnlyRootFilesystem != nil {
		container.SecurityContext.ReadOnlyRootFilesystem = new(*overrides.ReadOnlyRootFilesystem)
	}
	if overrides.AllowPrivilegeEscalation != nil {
		container.SecurityContext.AllowPrivilegeEscalation = new(*overrides.AllowPrivilegeEscalation)
	}
	if overrides.ProcMount != nil {
		container.SecurityContext.ProcMount = new(*overrides.ProcMount)
	}
	if overrides.SeccompProfile != nil {
		container.SecurityContext.SeccompProfile = overrides.SeccompProfile.DeepCopy()
	}
	if overrides.AppArmorProfile != nil {
		container.SecurityContext.AppArmorProfile = overrides.AppArmorProfile.DeepCopy()
	}
}
