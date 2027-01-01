package game

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// playersGauge drives the autoscaling (KEDA ScaledObject of the chart).
	playersGauge = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "invaders_players", Help: "Players connected to this server.",
	}, []string{"kind"})
	hitsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "invaders_hits_total", Help: "Shots that touched an enemy.",
	})
	podsDeleted = promauto.NewCounter(prometheus.CounterOpts{
		Name: "invaders_pods_deleted_total", Help: "Enemy pods deleted by the players.",
	})
	deleteErrors = promauto.NewCounter(prometheus.CounterOpts{
		Name: "invaders_pod_delete_errors_total", Help: "Deletions refused by the Kubernetes API.",
	})
	droppedJobs = promauto.NewCounter(prometheus.CounterOpts{
		Name: "invaders_dropped_jobs_total", Help: "Messages dropped because Valkey was too slow.",
	})
	repairSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "invaders_repair_seconds", Help: "Time between the deletion of a pod and its ready replacement.",
		Buckets: []float64{0.5, 1, 1.5, 2, 3, 4, 6, 10, 20, 60},
	})
)
