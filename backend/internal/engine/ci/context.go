package ci

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func IsDemoRepository(raw string) bool {
	u, err := url.Parse(SanitizeRepository(raw))
	return err == nil && strings.EqualFold(u.Hostname(), "github.com") && strings.HasPrefix(strings.ToLower(u.Path), "/acme/")
}

var commitSHA = regexp.MustCompile(`^([[:xdigit:]]{40}|[[:xdigit:]]{64})$`)

func usesDemoContext(spec StepSpec) bool {
	return spec.UseRealKaniko && spec.GitAuth.Empty() && IsDemoRepository(spec.Repository)
}

func ValidCommitSHA(commit string) bool { return commitSHA.MatchString(commit) }

func validateContext(spec StepSpec) error {
	if usesDemoContext(spec) {
		if spec.DockerfileContent == "" {
			return fmt.Errorf("missing demo Dockerfile")
		}
		return nil
	}
	u, err := url.Parse(SanitizeRepository(spec.Repository))
	sshRepository := strings.HasPrefix(SanitizeRepository(spec.Repository), "git@") ||
		(err == nil && u.Scheme == "ssh" && u.Hostname() != "" && u.Path != "")
	httpRepository := err == nil && u.Hostname() != "" && u.Path != "" && (u.Scheme == "https" || u.Scheme == "http")
	switch {
	case spec.GitAuth.Token != "":
		if !httpRepository || u.Scheme != "https" || spec.GitAuth.SSHPrivateKey != "" {
			return fmt.Errorf("Git Token 需要 HTTPS 仓库")
		}
	case spec.GitAuth.SSHPrivateKey != "":
		if !sshRepository || strings.TrimSpace(spec.GitAuth.KnownHosts) == "" {
			return fmt.Errorf("Git SSH 需要 SSH 仓库和 known_hosts")
		}
	case !httpRepository:
		return fmt.Errorf("Git context requires an HTTP(S) repository or SSH credentials")
	}
	if spec.Commit != "" && !ValidCommitSHA(spec.Commit) {
		return fmt.Errorf("Git checkout requires a full commit SHA")
	}
	if spec.Commit == "" && spec.Branch == "" {
		return fmt.Errorf("missing Git branch or commit")
	}
	if spec.DockerfileContent == "" && spec.Dockerfile != "" && (!path.IsAbs(spec.Dockerfile) && (path.Clean(spec.Dockerfile) == ".." || strings.HasPrefix(path.Clean(spec.Dockerfile), "../")) || path.IsAbs(spec.Dockerfile) || strings.ContainsAny(spec.Dockerfile, " \n\t")) {
		return fmt.Errorf("Dockerfile must be a relative path inside the repository")
	}
	return nil
}

func jobDeadlineSeconds() int64 {
	v, err := strconv.ParseInt(os.Getenv("KUBEDOCK_CI_JOB_DEADLINE_SECONDS"), 10, 64)
	if err != nil || v < 1 {
		return 600
	}
	return v
}

func stepResources() corev1.ResourceRequirements {
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("128Mi")},
		Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2"), corev1.ResourceMemory: resource.MustParse("2Gi")},
	}
}

// All user input goes through quoted environment variables, never shell source.
const checkoutScript = `cd /workspace
export GIT_TERMINAL_PROMPT=0
ref="$(printf '%s' "$KUBEDOCK_COMMIT" | tr A-F a-f)"
if [ "${#ref}" -eq 64 ]; then
  git init -q --object-format=sha256
else
  git init -q
fi
if [ -z "$ref" ]; then
  git check-ref-format "refs/heads/$KUBEDOCK_BRANCH"
  ref="refs/heads/$KUBEDOCK_BRANCH"
fi
git -c http.followRedirects=false fetch --no-tags --depth=1 "$KUBEDOCK_REPOSITORY" "$ref"
git checkout -q --detach FETCH_HEAD
if [ -n "$KUBEDOCK_COMMIT" ]; then
  test "$(git rev-parse HEAD)" = "$ref"
fi
git rev-parse HEAD
rm -rf .git`

func prepareContext(spec StepSpec, jobName string) ([]corev1.Container, []corev1.Volume) {
	workspace := corev1.VolumeMount{Name: "workspace", MountPath: "/workspace"}
	volumes := []corev1.Volume{{Name: "workspace", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
	var init []corev1.Container
	demo := usesDemoContext(spec)
	if !demo {
		init = append(init, corev1.Container{Name: "git-checkout", Image: "alpine/git:2.47.2", Command: []string{"sh", "-ec", checkoutScript}, Env: buildStepEnvVars(spec), Resources: stepResources(), VolumeMounts: []corev1.VolumeMount{workspace}})
	}
	if !spec.GitAuth.Empty() {
		mode := int32(0600)
		secret := &corev1.SecretVolumeSource{SecretName: jobName + "-git", DefaultMode: &mode}
		if spec.GitAuth.Token != "" {
			executable := int32(0700)
			secret.Items = []corev1.KeyToPath{{Key: "token", Path: "token"}, {Key: "username", Path: "username"}, {Key: "askpass", Path: "askpass", Mode: &executable}}
		}
		volumes = append(volumes, corev1.Volume{Name: "git-auth", VolumeSource: corev1.VolumeSource{Secret: secret}})
		init[0].VolumeMounts = append(init[0].VolumeMounts, corev1.VolumeMount{Name: "git-auth", MountPath: "/git-auth", ReadOnly: true})
		init[0].Command[2] = gitAuthScript + checkoutScript
	}
	if spec.DockerfileContent != "" {
		volumes = append(volumes, corev1.Volume{Name: "build-context", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: jobName + "-context"}}}})
		script := "rm -rf /workspace/Dockerfile && cp -L /context-src/Dockerfile /workspace/Dockerfile"
		if demo {
			script = "cp -L /context-src/* /workspace/ && chmod 644 /workspace/*"
		}
		init = append(init, corev1.Container{Name: "prepare-context", Image: defaultRunnerImage, Command: []string{"sh", "-ec", script}, Resources: stepResources(), VolumeMounts: []corev1.VolumeMount{workspace, {Name: "build-context", MountPath: "/context-src", ReadOnly: true}}})
	}
	return init, volumes
}
