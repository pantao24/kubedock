package service

import (
	"strings"
	"testing"
)

func TestLocalPasswordValidation(t *testing.T) {
	for _, password := range []string{"short", strings.Repeat("界", 25)} {
		if _, err := hashLocalPassword(password); err == nil {
			t.Fatalf("accepted invalid password length %d", len(password))
		}
	}
	const password = "密码复杂度测试词"
	hash, err := hashLocalPassword(password)
	if err != nil || !matchesPassword(hash, password) || matchesPassword(hash, "wrong-password") {
		t.Fatalf("bcrypt verification failed: %v", err)
	}
}
