package app

import "time"

// The correlation search reads its containers with a pool of workers that
// grows while the scan rate grows with it (D-087). Measured: the scan of one
// worker is cheap (millions of lines a second per core), so on a cluster the
// rate is bound by what each log stream delivers, and more workers read more
// until the API server, the kubelets or the network are saturated. That
// point depends on the cluster: the pool finds it instead of guessing it,
// and max_parallel bounds the load put on the cluster.
const (
	// correlationStartWorkers is the size of the pool when it can grow.
	correlationStartWorkers = 4
	// correlationGrowEvery is how often the rate is measured.
	correlationGrowEvery = 2 * time.Second
	// correlationMinGain is the share of the proportional gain a step
	// must bring for the pool to keep growing: 6 workers instead of 4
	// must read at least 1.25 times as fast (half of the ideal 1.5).
	correlationMinGain = 0.5
)

// workerGrowth decides when the pool grows. It only grows: a worker reads
// a container to its end, and stopping one would leave it half read.
type workerGrowth struct {
	limit, max int
	// prevRate is the rate measured over the previous interval, with
	// prevLimit workers; prevLimit is 0 before the first measure.
	prevRate  float64
	prevLimit int
	stopped   bool // the last step did not pay: the pool stays as it is
}

// next takes the rate (lines a second) of the interval that ended and the
// number of containers no worker has started yet, and returns how many
// workers to add.
func (g *workerGrowth) next(rate float64, waiting int) int {
	if g.stopped || g.limit >= g.max {
		return 0
	}
	if waiting == 0 {
		// Every container is being read: workers are finishing, the rate
		// falls whatever the size of the pool, and a new one has no work.
		return 0
	}
	if g.prevLimit > 0 {
		ideal := g.prevRate * float64(g.limit) / float64(g.prevLimit)
		if rate < g.prevRate+correlationMinGain*(ideal-g.prevRate) {
			g.stopped = true // the cluster or the network gives no more
			return 0
		}
	}
	grown := min(g.max, g.limit+max(1, g.limit/2))
	g.prevRate, g.prevLimit = rate, g.limit
	add := grown - g.limit
	g.limit = grown
	return add
}
