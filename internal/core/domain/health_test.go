package domain

import "testing"

func TestPodHealth(t *testing.T) {
	ready := Container{Name: "app", State: ContainerRunning, Ready: true}
	for name, tc := range map[string]struct {
		p    Pod
		want Health
	}{
		"running and ready":    {Pod{Phase: PodRunning, Containers: []Container{ready}}, HealthOK},
		"running not ready":    {Pod{Phase: PodRunning, Containers: []Container{{Name: "app", State: ContainerRunning}}}, HealthWarn},
		"crash loop":           {Pod{Phase: PodRunning, Containers: []Container{{Name: "app", State: ContainerWaiting, Reason: "CrashLoopBackOff"}}}, HealthBad},
		"image pull":           {Pod{Phase: PodPending, Containers: []Container{{Name: "app", State: ContainerWaiting, Reason: "ImagePullBackOff"}}}, HealthBad},
		"pending":              {Pod{Phase: PodPending, Containers: []Container{{Name: "app", State: ContainerWaiting, Reason: "ContainerCreating"}}}, HealthWarn},
		"failed":               {Pod{Phase: PodFailed}, HealthBad},
		"completed":            {Pod{Phase: PodSucceeded}, HealthOK},
		"oom killed":           {Pod{Phase: PodRunning, Containers: []Container{{Name: "app", State: ContainerTerminated, Reason: "OOMKilled"}}}, HealthBad},
		"terminating":          {Pod{Phase: PodRunning, Deleted: true, Containers: []Container{ready}}, HealthWarn},
		"init failing":         {Pod{Phase: PodPending, Containers: []Container{{Name: "i", Init: true, State: ContainerWaiting, Reason: "CrashLoopBackOff"}}}, HealthBad},
		"init done, app ready": {Pod{Phase: PodRunning, Containers: []Container{{Name: "i", Init: true, State: ContainerTerminated}, ready}}, HealthOK},
	} {
		if got := PodHealth(tc.p); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestWorkloadHealth(t *testing.T) {
	for name, tc := range map[string]struct {
		w    Workload
		want Health
	}{
		"scaled to zero": {Workload{}, HealthUnknown},
		"all ready":      {Workload{DesiredReplicas: 2, ReadyReplicas: 2}, HealthOK},
		"some ready":     {Workload{DesiredReplicas: 2, ReadyReplicas: 1}, HealthWarn},
		"none ready":     {Workload{DesiredReplicas: 2}, HealthBad},
		"rolling out":    {Workload{DesiredReplicas: 2, ReadyReplicas: 2, Progressing: true}, HealthWarn},
	} {
		if got := WorkloadHealth(tc.w); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
