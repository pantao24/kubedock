package cd

import (
	"bytes"
	"context"
	"errors"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
)

type RegistryPullSecret struct {
	Name         string
	DockerConfig []byte `json:"-"`
}

func (d *K8sDeployer) syncRegistrySecret(ctx context.Context, namespace string, config *RegistryPullSecret) error {
	secrets := d.client.CoreV1().Secrets(namespace)
	err := retry.OnError(retry.DefaultRetry, func(err error) bool {
		return apierrors.IsAlreadyExists(err) || apierrors.IsConflict(err)
	}, func() error {
		current, err := secrets.Get(ctx, config.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			_, err = secrets.Create(ctx, &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: config.Name, Labels: map[string]string{labelManagedBy: labelManagedByValue}},
				Type:       corev1.SecretTypeDockerConfigJson,
				Data:       map[string][]byte{corev1.DockerConfigJsonKey: config.DockerConfig},
			}, metav1.CreateOptions{})
			return err
		}
		if err != nil {
			return err
		}
		if current.Type != corev1.SecretTypeDockerConfigJson || current.Labels[labelManagedBy] != labelManagedByValue {
			return errors.New("existing registry Secret is not managed by KubeDock")
		}
		if bytes.Equal(current.Data[corev1.DockerConfigJsonKey], config.DockerConfig) {
			return nil
		}
		if current.Data == nil {
			current.Data = map[string][]byte{}
		}
		current.Data[corev1.DockerConfigJsonKey] = config.DockerConfig
		_, err = secrets.Update(ctx, current, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return errors.New("could not synchronize managed registry pull Secret")
	}
	return nil
}

func mergePullSecrets(existing, desired []corev1.LocalObjectReference) []corev1.LocalObjectReference {
	result := append([]corev1.LocalObjectReference(nil), existing...)
	for _, secret := range desired {
		found := false
		for _, current := range result {
			if current.Name == secret.Name {
				found = true
				break
			}
		}
		if !found {
			result = append(result, secret)
		}
	}
	return result
}
