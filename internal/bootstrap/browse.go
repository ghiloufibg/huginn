package bootstrap

import (
	"github.com/ghiloufibg/huginn/internal/config"
	"github.com/ghiloufibg/huginn/internal/core/app"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// newBrowser returns the resource browser use case (docs/plan/M28), nil when
// browse.yaml turns it off or the cluster adapter cannot read generic
// resources: the : key is then inactive and nothing is read.
func newBrowser(c *config.Config, sc app.ScopeFunc, cluster ports.ClusterClient, filter domain.ContainerFilter) ports.ResourceBrowser {
	reader, ok := cluster.(ports.ResourceReader)
	if !ok || !c.Browse.On() {
		return nil
	}
	lint := c.Browse.LintConfig()
	// The sidecars of containers.yaml are not judged: a mesh proxy's limits are
	// not the team's to set.
	lint.Sidecar = func(name, image string) bool {
		return !filter.IsApp(domain.Container{Name: name, Image: image}, "")
	}
	return &app.Browser{
		Reader: reader, Scopes: sc, HideKinds: c.Browse.Hide, MaxRows: c.Browse.Rows(), Lint: lint,
		Relations: c.Browse.ConfiguredRelations(),
	}
}
