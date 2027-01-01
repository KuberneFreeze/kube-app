package game

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Pod is an enemy. Pods being deleted are never listed: their place is free
// for the one Kubernetes creates at once.
type Pod struct {
	UID   string
	Name  string
	Node  string
	Ready bool
}

// Fleet is the set of enemies.
type Fleet interface {
	// Run calls onChange with the full list after each change, until ctx ends.
	Run(ctx context.Context, onChange func([]Pod)) error
	// Delete removes this exact pod. Deleting a pod already gone is not an error.
	Delete(ctx context.Context, uid, name string) error
}

// FakeFleet imitates a Deployment, to play without a cluster.
type FakeFleet struct {
	mu       sync.Mutex
	pods     []Pod
	replicas int
	changed  chan struct{}
}

func NewFakeFleet(replicas int) *FakeFleet {
	f := &FakeFleet{replicas: replicas, changed: make(chan struct{}, 1)}
	for range replicas {
		pod := f.newPod()
		pod.Ready = true
		f.pods = append(f.pods, pod)
	}
	return f
}

func (f *FakeFleet) newPod() Pod {
	uid := randomCode(12)
	return Pod{UID: uid, Name: "invader-" + randomCode(5), Node: fmt.Sprintf("kube-%d", 1+int(uid[0])%3)}
}

func (f *FakeFleet) notify() {
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

func (f *FakeFleet) Run(ctx context.Context, onChange func([]Pod)) error {
	f.notify()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-f.changed:
			f.mu.Lock()
			pods := append([]Pod(nil), f.pods...)
			f.mu.Unlock()
			onChange(pods)
		}
	}
}

func (f *FakeFleet) Delete(_ context.Context, uid, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, pod := range f.pods {
		if pod.UID != uid {
			continue
		}
		replacement := f.newPod()
		f.pods[i] = replacement
		f.notify()
		time.AfterFunc(1800*time.Millisecond, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			for j := range f.pods {
				if f.pods[j].UID == replacement.UID {
					f.pods[j].Ready = true
				}
			}
			f.notify()
		})
		return nil
	}
	return nil
}
