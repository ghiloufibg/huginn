package domain

import (
	"slices"
	"strings"
)

// ContainerFilter decides which containers are application containers.
// Auxiliary containers (service-mesh sidecars, secret agents, log shippers,
// init containers) are hidden from the logs and from restart counts.
type ContainerFilter struct {
	// Deny lists auxiliary container names. A container is auxiliary when
	// its name equals an entry or starts with the entry followed by "-", or
	// when its image name (last path element, without tag) equals an entry.
	Deny []string
	// Allow lists names that are always application containers.
	Allow []string
	// IncludeInit treats init containers as application containers.
	IncludeInit bool
	// VersionLabels are pod label keys holding the application's version,
	// read in order when the image is pinned by digest only: the version
	// column then shows that label's value instead of "sha256:…" (D-095).
	VersionLabels []string
}

// Version returns the version of the application container c of pod p:
// its image tag, or, when the image is pinned by digest only, the value of
// the first of the version labels that p carries (the short digest when it
// carries none).
func (f ContainerFilter) Version(p Pod, c Container) string {
	tag := ImageTag(c.Image)
	if !strings.HasPrefix(tag, "sha256:") {
		return tag
	}
	for _, k := range f.VersionLabels {
		if v := p.Labels[k]; v != "" {
			return v
		}
	}
	return tag
}

// IsApp reports whether c is an application container of workload.
func (f ContainerFilter) IsApp(c Container, workload string) bool {
	if slices.Contains(f.Allow, c.Name) {
		return true
	}
	if c.Init && !f.IncludeInit {
		return false
	}
	if c.Name == workload {
		return true
	}
	img := imageName(c.Image)
	for _, d := range f.Deny {
		if c.Name == d || strings.HasPrefix(c.Name, d+"-") || img == d {
			return false
		}
	}
	return true
}

// AppContainers returns the application containers of p.
func (f ContainerFilter) AppContainers(p Pod) []Container {
	var out []Container
	for _, c := range p.Containers {
		if f.IsApp(c, p.OwnerName) {
			out = append(out, c)
		}
	}
	return out
}

// LogContainers returns the containers whose logs matter for p: its
// application containers and, while the pod is blocked by it, an init
// container that ran and did not complete (its output says why).
func (f ContainerFilter) LogContainers(p Pod) []Container {
	out := f.AppContainers(p)
	for _, c := range p.Containers {
		if c.Init && !InitDone(c) && (c.Restarts > 0 || c.State != ContainerWaiting) &&
			!slices.ContainsFunc(out, func(o Container) bool { return o.Name == c.Name }) {
			out = append(out, c)
		}
	}
	return out
}

// PrimaryApp returns the main application container of p: the one named
// like its workload, else the first application container.
// It allocates nothing: the services preview calls it for every pod of the
// selected service on every frame.
func (f ContainerFilter) PrimaryApp(p Pod) (Container, bool) {
	first := -1
	for i := range p.Containers {
		c := &p.Containers[i]
		if !f.IsApp(*c, p.OwnerName) {
			continue
		}
		if c.Name == p.OwnerName {
			return *c, true
		}
		if first < 0 {
			first = i
		}
	}
	if first >= 0 {
		return p.Containers[first], true
	}
	return Container{}, false
}

// imageName returns "proxyv2" for "docker.io/istio/proxyv2:1.24@sha256:…".
func imageName(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, "/"); i >= 0 {
		image = image[i+1:]
	}
	name, _, _ := strings.Cut(image, ":")
	return name
}

// ImageTag returns the tag of an image reference ("v2.14.3", also for
// "repo:v2.14.3@sha256:…"), the short digest when pinned by digest only
// ("sha256:1a2b3c4"), or "latest".
func ImageTag(image string) string {
	ref, digest, pinned := strings.Cut(image, "@")
	last := ref[strings.LastIndex(ref, "/")+1:]
	if _, tag, ok := strings.Cut(last, ":"); ok && tag != "" {
		return tag
	}
	if pinned {
		return digest[:min(len(digest), len("sha256:")+7)]
	}
	if _, tag, ok := strings.Cut(last, ":"); ok {
		return tag
	}
	return "latest"
}
