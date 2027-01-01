package game

import (
	"context"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

// targetSelector matches the enemy pods (chart pod-invaders, Deployment of the
// arena namespace).
const targetSelector = "app.kubernetes.io/name=pod-invaders,app.kubernetes.io/component=target"

// KubeFleet is the real thing: the pods of one namespace.
type KubeFleet struct {
	client    kubernetes.Interface
	namespace string
}

// NewKubeFleet uses the service account of the pod, or the current kubeconfig
// outside a cluster.
func NewKubeFleet(namespace string) (*KubeFleet, error) {
	config, err := rest.InClusterConfig()
	if errors.Is(err, rest.ErrNotInCluster) {
		config, err = clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
			clientcmd.NewDefaultClientConfigLoadingRules(), nil).ClientConfig()
	}
	if err != nil {
		return nil, fmt.Errorf("kubernetes configuration: %w", err)
	}
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("kubernetes client: %w", err)
	}
	return &KubeFleet{client: client, namespace: namespace}, nil
}

func (f *KubeFleet) Run(ctx context.Context, onChange func([]Pod)) error {
	factory := informers.NewSharedInformerFactoryWithOptions(f.client, 10*time.Minute,
		informers.WithNamespace(f.namespace),
		informers.WithTweakListOptions(func(o *metav1.ListOptions) { o.LabelSelector = targetSelector }))
	informer := factory.Core().V1().Pods()

	changed := make(chan struct{}, 1)
	notify := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	_, err := informer.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(any) { notify() },
		UpdateFunc: func(_, _ any) { notify() },
		DeleteFunc: func(any) { notify() },
	})
	if err != nil {
		return fmt.Errorf("watch pods: %w", err)
	}
	factory.Start(ctx.Done())
	if !cache.WaitForCacheSync(ctx.Done(), informer.Informer().HasSynced) {
		return nil // stopped before the first list
	}
	notify()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
			items, err := informer.Lister().Pods(f.namespace).List(labels.Everything())
			if err != nil {
				return fmt.Errorf("list pods: %w", err)
			}
			onChange(alivePods(items))
		}
	}
}

func alivePods(items []*corev1.Pod) []Pod {
	pods := make([]Pod, 0, len(items))
	for _, item := range items {
		if item.DeletionTimestamp != nil || item.Status.Phase == corev1.PodFailed || item.Status.Phase == corev1.PodSucceeded {
			continue
		}
		pod := Pod{UID: string(item.UID), Name: item.Name, Node: item.Spec.NodeName}
		for _, condition := range item.Status.Conditions {
			if condition.Type == corev1.PodReady {
				pod.Ready = condition.Status == corev1.ConditionTrue
			}
		}
		pods = append(pods, pod)
	}
	return pods
}

func (f *KubeFleet) Delete(ctx context.Context, uid, name string) error {
	// The UID protects a new pod that would have the same name.
	err := f.client.CoreV1().Pods(f.namespace).Delete(ctx, name, metav1.DeleteOptions{
		Preconditions: metav1.NewUIDPreconditions(string(types.UID(uid))),
	})
	if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
		return nil
	}
	return err
}
