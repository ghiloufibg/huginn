package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// shortAge formats a duration like kubectl: 45s, 12m, 3h, 12d.
func shortAge(d time.Duration) string { return domain.FormatAge(d) }

// since formats the age of t at now, or "-" for a zero time.
func since(now, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return shortAge(now.Sub(t))
}

// errKind names a domain error kind for compact display.
func errKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, domain.ErrUnauthorized):
		return "not logged in"
	case errors.Is(err, domain.ErrForbidden):
		return "forbidden"
	case errors.Is(err, domain.ErrUnreachable):
		return "unreachable"
	case errors.Is(err, domain.ErrNotFound):
		return "not found"
	case errors.Is(err, domain.ErrNotImplemented):
		return "not available"
	case errors.Is(err, domain.ErrConfig):
		return "configuration error"
	case errors.Is(err, domain.ErrNotStarted):
		return "not started"
	case errors.Is(err, domain.ErrSecretsAccess):
		return "secrets unavailable"
	default:
		return "error"
	}
}

// statusCounts summarizes rows for the status bar.
// statusGroups name the status groups, from the most urgent.
var statusGroups = [...]string{"failing", "degraded/pending", "rolling", "healthy"}

// statusGroup returns the index in statusGroups of a status.
func statusGroup(st domain.ServiceStatus) int {
	switch st {
	case domain.StatusCrashLoopBackOff, domain.StatusOOMKilled, domain.StatusImagePullBackOff:
		return 0
	case domain.StatusDegraded, domain.StatusPending, domain.StatusUnknown:
		return 1
	case domain.StatusProgressing:
		return 2
	}
	return 3
}

// statusCounts summarizes rows for the status bar: paint draws each part,
// given its status group (-1 for the repository count), and sep goes
// between parts.
func statusCounts(rows []domain.ServiceSummary, paint func(group int, text string) string, sep string) string {
	var repos, orphans int
	var groups [len(statusGroups)]int
	for _, r := range rows {
		if r.Unassigned {
			orphans++
		} else {
			repos++
		}
		groups[statusGroup(r.Status)]++
	}
	// The status groups go first, from the most urgent: a narrow terminal
	// cuts the end of the line, and the repository count matters least.
	var parts []string
	for i, n := range groups {
		if n > 0 {
			parts = append(parts, paint(i, fmt.Sprintf("%d %s", n, statusGroups[i])))
		}
	}
	total := plural(repos, "repo")
	if orphans > 0 {
		total += fmt.Sprintf(" + %d without repo", orphans)
	}
	return strings.Join(append(parts, paint(-1, total)), sep)
}

// countLabel writes a large count short: 950, 12.4k, 3.1M.
func countLabel(n uint64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1e6)
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// podShortID is the random suffix of a pod name (m8q7v), enough to tell
// the pods of one workload apart.
func podShortID(pod string) string {
	i := strings.LastIndex(pod, "-")
	if i < 0 {
		return pod
	}
	id := pod[i+1:]
	if strings.Trim(id, "0123456789") != "" {
		return id // random suffix (Deployment, Job, DaemonSet)
	}
	// An ordinal (StatefulSet): "0" alone is ambiguous; keep the last word
	// of the name, "writer-0" for "ledger-writer-0".
	if j := strings.LastIndex(pod[:i], "-"); j >= 0 {
		return pod[j+1:]
	}
	return pod
}

// podLabel is how a pod's state reads in the preview and the pod strip:
// its status, or what is happening to it.
func podLabel(p domain.Pod) (string, domain.ServiceStatus) {
	st := domain.PodStatus(p)
	switch {
	case p.Deleted:
		return "terminating", st
	case p.Phase == domain.PodSucceeded:
		return "completed", st
	}
	return st.String(), st
}
