package ci

import (
	"fmt"
	"strings"
	"testing"
)

func TestRepositoryCredentialsRedacted(t *testing.T) {
	spec := StepSpec{StepKey: "clone", Repository: "https://user:private-token@github.com/acme/app.git?token=private-token#private-token"}
	if SanitizeRepository(spec.Repository) != "https://github.com/acme/app.git" {
		t.Fatal("incorrect repository sanitization")
	}
	if strings.Contains(fmt.Sprint(buildStepEnvVars(spec), BuildKanikoArgs(spec)), "private-token") {
		t.Fatal("job exposes Git credential")
	}
	if err := NewMockRunner().RunStep(t.Context(), spec, func(line LogEntry) {
		if strings.Contains(line.Message, "private-token") {
			t.Error("mock logs expose token")
		}
	}); err != nil {
		t.Fatal(err)
	}
}
