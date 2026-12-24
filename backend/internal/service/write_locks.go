package service

import (
	"errors"
	"slices"
	"strings"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

func objectKey(cluster, ns, kind, name string) string {
	return "object:" + cluster + ":" + ns + ":" + strings.ToLower(kind) + ":" + name
}

func (s *KubeDockService) envKeysLocked(key string) []string {
	keys := []string{key}
	code, ec, _ := strings.Cut(key, ":")
	if a := s.apps[code]; a != nil {
		if e := findEnv(a, ec); e != nil {
			for _, n := range []string{code, code + "-blue", code + "-green", code + "-canary"} {
				for _, kind := range []string{"deployment", "service", "ingress"} {
					keys = append(keys, objectKey(e.Cluster, e.Namespace, kind, n))
				}
				keys = append(keys, objectKey(e.Cluster, e.Namespace, "configmap", n+"-config"))
			}
		}
	}
	return keys
}

// Claim all keys in one critical section. Callers never hold s.mu during K8s I/O.
func (s *KubeDockService) busyLocked(keys []string) bool {
	for _, rel := range s.releases {
		if canaryActive(rel.CanaryState) || blueGreenActive(rel.BlueGreenState) {
			for _, key := range s.envKeysLocked(rel.AppCode + ":" + rel.Environment) {
				if slices.Contains(keys, key) {
					return true
				}
			}
		}
	}
	return s.writeBusyLocked(keys)
}

func (s *KubeDockService) writeBusyLocked(keys []string) bool {
	for _, k := range keys {
		if s.activeEnv[k] {
			return true
		}
	}
	return false
}

func (s *KubeDockService) claimLocked(keys []string) func() {
	if s.busyLocked(keys) {
		return nil
	}
	return s.claimWriteLocked(keys)
}

func (s *KubeDockService) claimWriteLocked(keys []string) func() {
	if s.writeBusyLocked(keys) {
		return nil
	}
	slices.Sort(keys)
	var release func()
	if locker, ok := s.store.(interface {
		TryWriteLocks([]string) (func(), error)
	}); ok {
		var err error
		release, err = locker.TryWriteLocks(keys)
		if err != nil {
			return nil
		}
	}
	for _, k := range keys {
		s.activeEnv[k] = true
	}
	return func() {
		if release != nil {
			release()
		}
		for _, k := range keys {
			delete(s.activeEnv, k)
		}
	}
}

func (s *KubeDockService) bindingLocked(cluster, ns, name string) (*AppSummary, *EnvState, bool) {
	var app *AppSummary
	var env *EnvState
	for _, a := range s.apps {
		for i := range a.Environments {
			e := &a.Environments[i]
			if e.Cluster == cluster && e.Namespace == ns && workload(a, e) == name {
				if app != nil {
					return nil, nil, false
				}
				app = a
				env = e
			}
		}
	}
	return app, env, true
}

func scaleKeys(cluster, ns, name string, a *AppSummary, e *EnvState) []string {
	keys := []string{objectKey(cluster, ns, "deployment", name)}
	if a != nil {
		keys = append(keys, a.Code+":"+e.Code)
	}
	return keys
}

func syncScale(a *AppSummary, e *EnvState, n int32) {
	if a == nil {
		return
	}
	e.Replicas = n
	spec := cd.DeploySpec{AppCode: a.Code, Environment: e.Code, ClusterName: e.Cluster, Namespace: e.Namespace, WorkloadName: a.Code, Image: e.CurrentImage, Strategy: e.Strategy, ActiveColor: e.ActiveColor, Replicas: n, Manifest: e.Manifest}
	e.LiveYAML = cd.RenderDeploymentYAML(spec, e.ActiveColor)
}

// Called while holding s.mu. The returned cleanup runs after the caller drops it.
func (s *KubeDockService) claimConsoleLocked(cluster, ns, kind, name string) (func(), error) {
	kind = cd.NormalizeResourceKind(kind)
	unlock := s.claimLocked([]string{objectKey(cluster, ns, kind, name)})
	if unlock == nil {
		return nil, errors.New("目标正在变更或无法取得写锁")
	}
	return func() { s.mu.Lock(); unlock(); s.mu.Unlock() }, nil
}
