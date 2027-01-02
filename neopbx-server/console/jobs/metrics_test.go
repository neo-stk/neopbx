package jobs

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/metrics"
)

// A job's runs reach the metrics under its name, success and failure.
func TestJobRunsReachTheMetrics(t *testing.T) {
	mc := metrics.New(metrics.Settings{Jobs: true})
	r := New()
	r.SetMetrics(mc.Jobs())
	done := make(chan struct{})
	r.Add("Scheduled backups", func(ctx context.Context) {
		Ran(ctx, nil)
		Ran(ctx, errors.New("disk full"))
		close(done)
		<-ctx.Done()
	})
	r.Start(t.Context())
	defer r.Stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the job did not run")
	}
	var out bytes.Buffer
	if err := mc.WritePrometheus(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`neopbx_job_runs_total{name="scheduled_backups",result="success"} 1`,
		`neopbx_job_runs_total{name="scheduled_backups",result="failure"} 1`,
		`neopbx_job_last_run_success{name="scheduled_backups"} 0`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("metrics lack %s:\n%s", want, out.String())
		}
	}
}

// Ran outside a job, or without metrics, does nothing.
func TestRanOutsideAJob(t *testing.T) {
	Ran(context.Background(), nil)
	r := New()
	done := make(chan struct{})
	r.Add("x", func(ctx context.Context) { Ran(ctx, nil); close(done); <-ctx.Done() })
	r.Start(t.Context())
	defer r.Stop()
	<-done
}
