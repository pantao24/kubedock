package service

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"
)

type snapshotSecrets struct {
	Git           map[int64]gitSecret `json:"git,omitempty"`
	Clusters      map[int64]string    `json:"clusters"`
	Webhooks      map[string]string   `json:"webhooks"`
	Registries    map[int64]string    `json:"registries"`
	Notifications map[int64]string    `json:"notifications"`
}

var warnDemoKey sync.Once

func encryptionKey(demo bool) [32]byte {
	key := os.Getenv("KUBEDOCK_SECRET_KEY")
	if key == "" && demo {
		warnDemoKey.Do(func() {
			log.Print("[security] using a public local demo key. Set KUBEDOCK_SECRET_KEY before storing real credentials")
		})
		key = "kubedock-local-demo-only"
	}
	return sha256.Sum256([]byte("kubedock/snapshot/v1\x00" + key))
}

func (s *KubeDockService) snapshotCipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.secretKey[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (s *KubeDockService) sealSecrets(secrets snapshotSecrets) (string, error) {
	aead, err := s.snapshotCipher()
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(secrets)
	if err != nil {
		return "", err
	}
	encrypted := aead.Seal(nil, nil, plain, []byte(controlPlaneStateKey))
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func (s *KubeDockService) openSecrets(encoded string) (snapshotSecrets, error) {
	var secrets snapshotSecrets
	aead, err := s.snapshotCipher()
	if err != nil {
		return secrets, err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return secrets, errors.New("invalid encrypted secrets")
	}
	plain, err := aead.Open(nil, nil, raw, []byte(controlPlaneStateKey))
	if err != nil {
		return secrets, errors.New("cannot decrypt snapshot secrets. Check KUBEDOCK_SECRET_KEY")
	}
	if err = json.Unmarshal(plain, &secrets); err != nil || secrets.Webhooks == nil || secrets.Registries == nil || secrets.Notifications == nil {
		return secrets, errors.New("invalid secret snapshot")
	}
	return secrets, nil
}
