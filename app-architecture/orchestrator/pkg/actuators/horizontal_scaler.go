package actuators

import (
	"context"
	"log"
	"math"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

type HorizontalScaler struct {
	k8sClient   kubernetes.Interface
	namespace   string
	minReplicas map[string]int32
	maxReplicas map[string]int32
}

func NewHorizontalScaler(client kubernetes.Interface, namespace string) *HorizontalScaler {
	return &HorizontalScaler{
		k8sClient: client,
		namespace: namespace,
		minReplicas: map[string]int32{
			"app-worker":   2,
			"app-backend":  2,
			"app-frontend": 2,
		},
		maxReplicas: map[string]int32{
			"app-worker":   10,
			"app-backend":  8,
			"app-frontend": 6,
		},
	}
}

// ScaleWorkerDemand predicts and scales worker pods based on stream backlog and growth
func (h *HorizontalScaler) ScaleWorkerDemand(ctx context.Context, backlog int64, growthRate float64) (int32, bool) {
	// Formula: projectedBacklog = backlog + (growthRate * bootLag)
	// targetReplicas = ceil(projectedBacklog / (capacityPerWorker * windowSeconds))
	bootLag := 15.0 // seconds for new worker pod to become ready
	capacityPerWorkerPerSec := 15.0
	windowSec := 10.0

	projectedBacklog := float64(backlog) + (growthRate * bootLag)
	target := int32(math.Ceil(projectedBacklog / (capacityPerWorkerPerSec * windowSec)))

	minRep := h.minReplicas["app-worker"]
	maxRep := h.maxReplicas["app-worker"]

	if target < minRep {
		target = minRep
	}
	if target > maxRep {
		target = maxRep
	}

	scaled, err := h.applyScale(ctx, "app-worker", target)
	if err != nil {
		log.Printf("[ERROR] Failed to scale app-worker to %d: %v", target, err)
		return 0, false
	}
	return target, scaled
}

// ScaleOut scales a stateless deployment up by step (+2 pods)
func (h *HorizontalScaler) ScaleOut(ctx context.Context, deploymentName string) (int32, bool) {
	dep, err := h.k8sClient.AppsV1().Deployments(h.namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		log.Printf("[ERROR] Failed to get deployment %s: %v", deploymentName, err)
		return 0, false
	}

	currentReplicas := int32(2)
	if dep.Spec.Replicas != nil {
		currentReplicas = *dep.Spec.Replicas
	}

	maxLimit := h.maxReplicas[deploymentName]
	if maxLimit == 0 {
		maxLimit = 8
	}

	if currentReplicas < maxLimit {
		newReplicas := currentReplicas + 2
		if newReplicas > maxLimit {
			newReplicas = maxLimit
		}
		scaled, err := h.applyScale(ctx, deploymentName, newReplicas)
		if err != nil {
			log.Printf("[ERROR] Failed to scale-out %s to %d: %v", deploymentName, newReplicas, err)
			return currentReplicas, false
		}
		return newReplicas, scaled
	}

	return currentReplicas, false
}

// ScaleIn scales a stateless deployment down towards minReplicas
func (h *HorizontalScaler) ScaleIn(ctx context.Context, deploymentName string, targetReplicas int32) (int32, bool) {
	minLimit := h.minReplicas[deploymentName]
	if minLimit == 0 {
		minLimit = 2
	}

	if targetReplicas < minLimit {
		targetReplicas = minLimit
	}

	scaled, err := h.applyScale(ctx, deploymentName, targetReplicas)
	if err != nil {
		log.Printf("[ERROR] Failed to scale-in %s to %d: %v", deploymentName, targetReplicas, err)
		return 0, false
	}
	return targetReplicas, scaled
}

// GetReplicas returns current replicas and whether max limit has been reached
func (h *HorizontalScaler) GetReplicas(ctx context.Context, deploymentName string) (int32, bool, error) {
	dep, err := h.k8sClient.AppsV1().Deployments(h.namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return 0, false, err
	}
	currentReplicas := int32(2)
	if dep.Spec.Replicas != nil {
		currentReplicas = *dep.Spec.Replicas
	}

	maxLimit := h.maxReplicas[deploymentName]
	if maxLimit == 0 {
		maxLimit = 8
	}
	isMax := currentReplicas >= maxLimit
	return currentReplicas, isMax, nil
}

func (h *HorizontalScaler) applyScale(ctx context.Context, deploymentName string, targetReplicas int32) (bool, error) {
	dep, err := h.k8sClient.AppsV1().Deployments(h.namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return false, err
	}

	currentReplicas := int32(2)
	if dep.Spec.Replicas != nil {
		currentReplicas = *dep.Spec.Replicas
	}

	if currentReplicas != targetReplicas {
		dep.Spec.Replicas = &targetReplicas
		_, err = h.k8sClient.AppsV1().Deployments(h.namespace).Update(ctx, dep, metav1.UpdateOptions{})
		if err == nil {
			log.Printf("[TIER 1 ACTION] %s scaled: %d -> %d pods", deploymentName, currentReplicas, targetReplicas)
			return true, nil
		}
		return false, err
	}
	return false, nil
}

// GetReplicasDeployment returns spec.replicas of a deployment.
func (h *HorizontalScaler) GetReplicasDeployment(ctx context.Context, deploymentName string) (int32, error) {
	r, _, err := h.GetReplicas(ctx, deploymentName)
	return r, err
}
