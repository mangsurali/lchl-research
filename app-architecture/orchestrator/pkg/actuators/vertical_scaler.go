package actuators

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

// ErrTier3Unavailable means vertical scaling cannot be performed in the
// configured mode; the engine then treats Tier 3 as having zero capacity.
var ErrTier3Unavailable = errors.New("tier 3 vertical scaling unavailable")

// VerticalScaler resizes the PostgreSQL container.
//
// Modes (TIER3_MODE):
//   - "inplace"  : patch the running pod through the pods/resize subresource
//     (InPlacePodVerticalScaling, beta and on by default since Kubernetes 1.33).
//     The pod is NOT restarted. Falls back to a direct pod-spec patch for
//     clusters where the alpha feature gate is enabled (1.27-1.32).
//   - "restart"  : legacy v10-v13 behaviour, patch the StatefulSet template.
//     This restarts the single Postgres replica in the middle of a surge and
//     must be reported as a cost if used.
//   - "disabled" : Tier 3 is never executed.
type VerticalScaler struct {
	k8sClient kubernetes.Interface
	namespace string
	mode      string
	podLabel  string
	container string
}

func NewVerticalScaler(client kubernetes.Interface, namespace string, mode ...string) *VerticalScaler {
	m := "restart"
	if len(mode) > 0 && mode[0] != "" {
		m = mode[0]
	}
	return &VerticalScaler{
		k8sClient: client,
		namespace: namespace,
		mode:      m,
		podLabel:  "app=postgres",
		container: "postgres",
	}
}

func (v *VerticalScaler) Mode() string { return v.mode }

// ScaleUpPostgres raises PostgreSQL to CPU 2000m / memory 2Gi.
func (v *VerticalScaler) ScaleUpPostgres(ctx context.Context) error {
	return v.apply(ctx, "2000m", "2Gi", "500m", "1Gi", "up")
}

// ScaleDownPostgres restores PostgreSQL to its nominal limits (CPU 1000m).
// In in-place mode memory is left unchanged, because shrinking memory in place
// is not guaranteed to succeed.
func (v *VerticalScaler) ScaleDownPostgres(ctx context.Context) error {
	if v.mode == "inplace" {
		return v.apply(ctx, "1000m", "", "300m", "", "down")
	}
	return v.apply(ctx, "1000m", "1Gi", "300m", "512Mi", "down")
}

func (v *VerticalScaler) apply(ctx context.Context, cpuLim, memLim, cpuReq, memReq, dir string) error {
	switch v.mode {
	case "disabled":
		return ErrTier3Unavailable
	case "inplace":
		return v.applyInPlace(ctx, cpuLim, memLim, cpuReq, memReq, dir)
	default:
		return v.applyStatefulSet(ctx, cpuLim, memLim, cpuReq, memReq, dir)
	}
}

func resources(cpuLim, memLim, cpuReq, memReq string) map[string]interface{} {
	lim := map[string]string{"cpu": cpuLim}
	req := map[string]string{"cpu": cpuReq}
	if memLim != "" {
		lim["memory"] = memLim
	}
	if memReq != "" {
		req["memory"] = memReq
	}
	return map[string]interface{}{"limits": lim, "requests": req}
}

func (v *VerticalScaler) applyInPlace(ctx context.Context, cpuLim, memLim, cpuReq, memReq, dir string) error {
	pods, err := v.k8sClient.CoreV1().Pods(v.namespace).List(ctx, metav1.ListOptions{LabelSelector: v.podLabel})
	if err != nil {
		return fmt.Errorf("list postgres pods: %w", err)
	}
	if len(pods.Items) == 0 {
		return fmt.Errorf("%w: no postgres pod found", ErrTier3Unavailable)
	}
	patch := map[string]interface{}{
		"spec": map[string]interface{}{
			"containers": []map[string]interface{}{
				{"name": v.container, "resources": resources(cpuLim, memLim, cpuReq, memReq)},
			},
		},
	}
	body, _ := json.Marshal(patch)
	for _, p := range pods.Items {
		// 1) Kubernetes >= 1.33: pods/resize subresource
		_, err = v.k8sClient.CoreV1().Pods(v.namespace).Patch(ctx, p.Name, types.StrategicMergePatchType, body, metav1.PatchOptions{}, "resize")
		if err != nil {
			// 2) 1.27-1.32 with the InPlacePodVerticalScaling gate: patch the pod spec
			_, err2 := v.k8sClient.CoreV1().Pods(v.namespace).Patch(ctx, p.Name, types.StrategicMergePatchType, body, metav1.PatchOptions{})
			if err2 != nil {
				return fmt.Errorf("%w: in-place resize rejected (resize: %v; pod patch: %v)", ErrTier3Unavailable, err, err2)
			}
		}
		log.Printf("[TIER 3 ACTION] PostgreSQL pod %s resized in place (%s) -> CPU limit %s", p.Name, dir, cpuLim)
	}
	return nil
}

func (v *VerticalScaler) applyStatefulSet(ctx context.Context, cpuLim, memLim, cpuReq, memReq, dir string) error {
	patch := map[string]interface{}{
		"spec": map[string]interface{}{
			"template": map[string]interface{}{
				"spec": map[string]interface{}{
					"containers": []map[string]interface{}{
						{"name": v.container, "resources": resources(cpuLim, memLim, cpuReq, memReq)},
					},
				},
			},
		},
	}
	body, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = v.k8sClient.AppsV1().StatefulSets(v.namespace).Patch(ctx, "postgres", types.StrategicMergePatchType, body, metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("failed to vertically scale postgres (%s): %w", dir, err)
	}
	log.Printf("[TIER 3 ACTION] PostgreSQL StatefulSet patched (%s, POD RESTART) -> CPU limit %s", dir, cpuLim)
	return nil
}
