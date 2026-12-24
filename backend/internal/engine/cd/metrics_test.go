package cd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func metricsTestDeployer(t *testing.T, handler http.HandlerFunc) *K8sDeployer {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return NewK8sDeployerFromClient(client, 0, true)
}

func TestMetricsUsage(t *testing.T) {
	d := metricsTestDeployer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case metricsAPI + "/nodes":
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"node"},"usage":{"cpu":"500000000n","memory":"1Gi"}}]}`)
		case metricsAPI + "/pods", metricsAPI + "/namespaces/demo/pods":
			fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"demo","name":"pod"},"containers":[{"usage":{"cpu":"400000n","memory":"1Ki"}},{"usage":{"cpu":"600u","memory":"1Mi"}},{"usage":{"cpu":"25m","memory":"1Gi"}}]}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	ov := &ClusterOverview{CPUCapacityMillis: 1000, MemoryCapacityBytes: 2 << 30}
	nodes := []NodeInfo{{Name: "node", CPUCapacityMillis: 1000, MemoryCapacityBytes: 2 << 30}}
	d.EnrichOverviewMetrics(t.Context(), ov, nodes)
	if !ov.MetricsAvailable || ov.MetricsSource != "metrics-server" || ov.CPUUsageMillis != 500 || ov.MemoryUsageBytes != 1<<30 || ov.CPUUsagePct != 50 || ov.MemoryUsagePct != 50 {
		t.Fatalf("overview metrics: %+v", ov)
	}
	if nodes[0].CPUUsageMillis != 500 || nodes[0].MemoryUsageBytes != 1<<30 || nodes[0].CPUUsagePct != 50 || nodes[0].MemoryUsagePct != 50 {
		t.Fatalf("node metrics: %+v", nodes)
	}
	for _, ns := range []string{"demo", "all"} {
		pods := []ClusterPodInfo{{Namespace: "demo", Name: "pod"}, {Namespace: "other", Name: "pod"}}
		d.EnrichPodMetrics(t.Context(), ns, pods)
		if pods[0].CPUUsageMillis != 26 || pods[0].MemoryUsageBytes != 1<<30+1<<20+1<<10 || pods[1].CPUUsageMillis != 0 {
			t.Fatalf("%s pod metrics: %+v", ns, pods)
		}
	}
}

func TestMetricsFallback(t *testing.T) {
	for _, status := range []int{404, 403, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			d := metricsTestDeployer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			})
			ov := &ClusterOverview{CPURequestedMillis: 200, CPUAllocatableMillis: 800}
			d.EnrichOverviewMetrics(t.Context(), ov, nil)
			if ov.MetricsAvailable || ov.MetricsSource != "requests_fallback" || ov.MetricsNote == "" || ov.CPUUsagePct != 25 {
				t.Fatalf("fallback: %+v", ov)
			}
		})
	}
}

func TestWorkloadStatusPodMetrics(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(fmt.Sprintf("available=%t", available), func(t *testing.T) {
			d := metricsTestDeployer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/apps/v1/namespaces/all/deployments":
					fmt.Fprint(w, `{"kind":"DeploymentList","apiVersion":"apps/v1","items":[]}`)
				case "/api/v1/namespaces/all/pods":
					fmt.Fprint(w, `{"kind":"PodList","apiVersion":"v1","items":[{"metadata":{"name":"pod","namespace":"all"}},{"metadata":{"name":"missing","namespace":"all"}}]}`)
				case metricsAPI + "/namespaces/all/pods":
					if !available {
						http.NotFound(w, r)
						return
					}
					fmt.Fprint(w, `{"items":[{"metadata":{"name":"pod","namespace":"all"},"containers":[{"usage":{"cpu":"40m","memory":"127Mi"}},{"usage":{"cpu":"2m","memory":"1Mi"}}]}]}`)
				default:
					http.NotFound(w, r)
				}
			})
			result, err := d.GetWorkloadStatus(t.Context(), "all", "demo")
			if err != nil || len(result.Pods) != 2 {
				t.Fatalf("workload status: %+v, %v", result, err)
			}
			missing, pod := result.Pods[0], result.Pods[1]
			if missing.CPUUsageMillis != 0 || missing.MemoryUsageBytes != 0 {
				t.Fatalf("unexpected missing Pod usage: %+v", missing)
			}
			if available && (pod.CPUUsageMillis != 42 || pod.MemoryUsageBytes != 128<<20) ||
				!available && (pod.CPUUsageMillis != 0 || pod.MemoryUsageBytes != 0) {
				t.Fatalf("unexpected Pod usage: %+v", pod)
			}
		})
	}
}
