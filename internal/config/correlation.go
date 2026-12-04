package config

import (
	"errors"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// Defaults of the correlation search.
const (
	DefaultCorrelationWindow      = "1h"
	DefaultCorrelationParallel    = 16
	DefaultCorrelationLines       = 200_000
	DefaultCorrelationConfirmOver = 20
)

func correlationDefaults(c *Correlation) {
	if c.DefaultWindow == "" {
		c.DefaultWindow = DefaultCorrelationWindow
	}
	if c.MaxParallel == 0 {
		c.MaxParallel = DefaultCorrelationParallel
	}
	if c.MaxLinesPerContainer == 0 {
		c.MaxLinesPerContainer = DefaultCorrelationLines
	}
	if c.ConfirmAboveContainers == 0 {
		c.ConfirmAboveContainers = DefaultCorrelationConfirmOver
	}
}

func (v *validator) correlation(c Correlation) {
	if _, err := domain.NewCorrelationFields(c.IDFields, c.IDPattern); err != nil {
		key := "correlation.id_pattern"
		if errors.Is(err, domain.ErrEmptyFieldName) {
			key = "correlation.id_fields"
		}
		v.add(FileHuginn, key, "%v", err)
	}
	if w, err := domain.ParseTimeWindow(c.DefaultWindow, 0, 0); err != nil || w.Tail > 0 || w.Head > 0 || w.Since <= 0 {
		v.add(FileHuginn, "correlation.default_window", "%q is not a duration such as 30m or 1h", c.DefaultWindow)
	}
	if c.MaxParallel < 1 || c.MaxParallel > 32 {
		v.add(FileHuginn, "correlation.max_parallel", "must be between 1 and 32, got %d", c.MaxParallel)
	}
	if c.MaxLinesPerContainer < 1000 {
		v.add(FileHuginn, "correlation.max_lines_per_container", "must be at least 1000")
	}
	if c.ConfirmAboveContainers < 1 {
		v.add(FileHuginn, "correlation.confirm_above_containers", "must be at least 1")
	}
}
