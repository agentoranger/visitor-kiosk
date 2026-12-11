package sched

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// seen is what the jobs of the test record, read by the test while the
// scheduler waits for its next tick.
type seen struct {
	mu       sync.Mutex
	runs     []time.Duration
	failures int
	logs     strings.Builder
}

func (s *seen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logs.Write(p)
}

func (s *seen) read() (runs []time.Duration, failures int, logs string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.runs...), s.failures, s.logs.String()
}

func TestRunRunsAtStartupAndAtEveryTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		s := &seen{}
		start := time.Now()

		done := make(chan struct{})
		go func() {
			defer close(done)
			Run(ctx, slog.New(slog.NewTextHandler(s, nil)), time.Minute,
				Job{Name: "fails", Run: func(context.Context, time.Time) error {
					s.mu.Lock()
					defer s.mu.Unlock()
					s.failures++
					return errors.New("no luck")
				}},
				Job{Name: "counts", Run: func(_ context.Context, now time.Time) error {
					s.mu.Lock()
					defer s.mu.Unlock()
					s.runs = append(s.runs, now.Sub(start))
					return nil
				}},
			)
		}()

		// At once, without waiting for the first tick.
		synctest.Wait()
		if runs, _, _ := s.read(); len(runs) != 1 || runs[0] != 0 {
			t.Fatalf("at startup: %v", runs)
		}
		time.Sleep(3*time.Minute + time.Second)
		synctest.Wait()
		runs, failures, logs := s.read()
		if len(runs) != 4 || runs[3] != 3*time.Minute {
			t.Errorf("after three minutes: %v", runs)
		}
		// A job that fails is logged by its name, tried again each time, and
		// does not stop the job after it.
		if failures != 4 || strings.Count(logs, "job=fails") != 4 || !strings.Contains(logs, "no luck") {
			t.Errorf("%d failures, log: %s", failures, logs)
		}

		cancel()
		<-done
		time.Sleep(5 * time.Minute)
		if runs, _, _ := s.read(); len(runs) != 4 {
			t.Errorf("ran after its context ended: %v", runs)
		}
	})
}
