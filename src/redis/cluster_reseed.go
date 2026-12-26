package redis

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mediocregopher/radix/v4"
	logger "github.com/sirupsen/logrus"
)

// defaultClusterSyncInterval is how often the cluster topology is refreshed,
// the same as radix's own default.
const defaultClusterSyncInterval = 5 * time.Second

// syncClient is a redisClient that can refresh its view of the cluster
// topology, i.e. a *radix.Cluster.
type syncClient interface {
	redisClient
	Sync(context.Context) error
}

// clusterHolder boxes a syncClient so it can be swapped atomically.
type clusterHolder struct{ c syncClient }

// reseedingCluster is a Redis Cluster client that recovers when every node it
// knows of is gone.
//
// radix only ever asks nodes it already knows for the topology: it forgets the
// seed addresses after the first sync. Once all known nodes are replaced at
// the same time with new addresses (e.g. all Pods of a cluster on Kubernetes
// restarted at once), its sync can never succeed again. reseedingCluster runs
// the topology sync itself and, after reseedAfter consecutive failures,
// creates a new cluster from the seed addresses, which re-resolves them, and
// swaps it in. The old cluster is closed one sync interval later, so commands
// still running on it are not cut off.
type reseedingCluster struct {
	cur         atomic.Pointer[clusterHolder]
	newCluster  func(context.Context) (syncClient, error)
	interval    time.Duration
	timeout     time.Duration
	reseedAfter int
	name        string

	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

// newReseedingCluster starts the sync loop of initial, which must have been
// created with radix's own sync disabled. newCluster creates a cluster from the
// seed addresses; it is bounded by timeout.
func newReseedingCluster(initial syncClient, newCluster func(context.Context) (syncClient, error),
	interval, timeout time.Duration, reseedAfter int, name string,
) *reseedingCluster {
	if interval <= 0 {
		interval = defaultClusterSyncInterval
	}
	if timeout <= 0 {
		timeout = interval
	}
	if reseedAfter < 1 {
		reseedAfter = 1
	}
	r := &reseedingCluster{
		newCluster:  newCluster,
		interval:    interval,
		timeout:     timeout,
		reseedAfter: reseedAfter,
		name:        name,
		stop:        make(chan struct{}),
		done:        make(chan struct{}),
	}
	r.cur.Store(&clusterHolder{initial})
	go r.run()
	return r
}

func (r *reseedingCluster) client() syncClient { return r.cur.Load().c }

func (r *reseedingCluster) Do(ctx context.Context, a radix.Action) error {
	return r.client().Do(ctx, a)
}

func (r *reseedingCluster) Close() error {
	r.closeOnce.Do(func() { close(r.stop) })
	<-r.done
	return r.client().Close()
}

func (r *reseedingCluster) run() {
	defer close(r.done)
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	failures := 0
	var retired syncClient
	defer func() {
		if retired != nil {
			_ = retired.Close()
		}
	}()

	for {
		select {
		case <-r.stop:
			return
		case <-ticker.C:
		}

		if retired != nil {
			_ = retired.Close()
			retired = nil
		}

		err := r.sync()
		if err == nil {
			if failures >= r.reseedAfter {
				logger.Warnf("Redis cluster %s: topology sync succeeded again", r.name)
			}
			failures = 0
			continue
		}
		failures++
		logger.Errorf("Redis cluster %s: topology sync failed (%d consecutive): %v", r.name, failures, err)
		if failures < r.reseedAfter {
			continue
		}

		logger.Warnf("Redis cluster %s: re-discovering the cluster from its seed addresses after %d failed topology syncs", r.name, failures)
		next, err := r.reseed()
		if err != nil {
			logger.Errorf("Redis cluster %s: re-discovering the cluster failed, keeping the current one: %v", r.name, err)
			continue
		}
		select {
		case <-r.stop:
			// Closed while re-seeding: Close closes the current client only.
			_ = next.Close()
			return
		default:
		}
		retired = r.cur.Swap(&clusterHolder{next}).c
		failures = 0
		logger.Warnf("Redis cluster %s: re-discovered the cluster from its seed addresses", r.name)
	}
}

func (r *reseedingCluster) sync() error {
	ctx, cancel := context.WithTimeout(context.Background(), r.interval)
	defer cancel()
	return r.client().Sync(ctx)
}

func (r *reseedingCluster) reseed() (syncClient, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	return r.newCluster(ctx)
}
