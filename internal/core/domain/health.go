package domain

// PodHealth puts an observed pod in a health: running with every
// application container ready is ok; a container that cannot start (a crash
// loop, an image that cannot be pulled), a failed pod or a container that was
// killed is bad; anything still on its way (pending, starting, not ready,
// terminating) is a warning. Init containers count only while they fail.
func PodHealth(p Pod) Health {
	switch p.Phase {
	case PodFailed:
		return HealthBad
	case PodSucceeded:
		return HealthOK
	case PodPending:
		for _, c := range p.Containers {
			if c.State == ContainerWaiting && StatusHealth(c.Reason) == HealthBad {
				return HealthBad
			}
		}
		return HealthWarn
	}
	ready := true
	for _, c := range p.Containers {
		if c.Init {
			if c.State == ContainerWaiting && StatusHealth(c.Reason) == HealthBad {
				return HealthBad
			}
			continue
		}
		if c.State == ContainerWaiting && StatusHealth(c.Reason) == HealthBad {
			return HealthBad
		}
		if c.State == ContainerTerminated && c.Reason == "OOMKilled" {
			return HealthBad
		}
		if !c.Ready {
			ready = false
		}
	}
	if p.Deleted || !ready {
		return HealthWarn
	}
	if p.Phase == PodRunning {
		return HealthOK
	}
	return HealthWarn
}

// WorkloadHealth puts a workload in a health from its replicas: none ready of
// some wanted is bad, fewer ready than wanted is a warning, scaled to zero
// has no health.
func WorkloadHealth(w Workload) Health {
	switch {
	case w.DesiredReplicas == 0:
		return HealthUnknown
	case w.ReadyReplicas == 0:
		return HealthBad
	case w.ReadyReplicas < w.DesiredReplicas || w.Progressing:
		return HealthWarn
	}
	return HealthOK
}
