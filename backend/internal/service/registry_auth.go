package service

import (
	"errors"
	"fmt"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/provider/registry"
)

func (s *KubeDockService) registryPullSecretLocked(app *AppSummary, image, mode string) (*cd.RegistryPullSecret, error) {
	if app == nil || app.RegistryID == 0 || mode == "mock" {
		return nil, nil
	}
	cfg, _, err := s.buildRegistryProviderConfigLocked(app.RegistryID)
	if err != nil {
		return nil, err
	}
	_, _, matches, err := registry.ImageTransport(cfg, image)
	if err != nil || !matches || (cfg.Username == "" && cfg.Password == "") {
		return nil, err
	}
	data, err := s.regProvider.DockerConfigJSON(cfg)
	if err != nil {
		return nil, err
	}
	return &cd.RegistryPullSecret{Name: fmt.Sprintf("kubedock-regcred-%d", app.RegistryID), DockerConfig: data}, nil
}

// UpdateAppRegistry binds an existing application to a registry for subsequent builds and deployments.
func (s *KubeDockService) UpdateAppRegistry(appCode string, registryID int64, kanikoCache bool, actor string) (*AppSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.apps[appCode]
	if app == nil {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	if !s.canWriteAppLocked(actor, appCode) || !s.hasPermissionLocked(actor, "pipeline:edit") || !s.hasPermissionLocked(actor, "registry:manage") {
		return nil, errors.New("权限不足，不能修改应用的镜像仓库绑定")
	}
	if err := s.validateRegistryBindingLocked(registryID, app.ImageRepository); err != nil {
		return nil, err
	}
	app.RegistryID = registryID
	app.KanikoCache = kanikoCache
	s.persistAsyncLocked()
	result := cloneApp(app)
	return &result, nil
}

func (s *KubeDockService) validateRegistryBindingLocked(registryID int64, image string) error {
	if registryID == 0 {
		return nil
	}
	cfg, _, err := s.buildRegistryProviderConfigLocked(registryID)
	if err != nil {
		return err
	}
	_, _, matches, err := registry.ImageTransport(cfg, image)
	if err != nil {
		return err
	}
	if !matches {
		return errors.New("应用镜像与绑定仓库地址不匹配")
	}
	return nil
}
