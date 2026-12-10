package metadata_test

import (
	"context"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestTargetJobStates(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	ctx := context.Background()
	tg := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	if j, err := e.svc.Queue.TargetJob(ctx, tg); err != nil || j.State != "none" {
		t.Fatalf("idle: %+v %v", j, err)
	}
	if _, err := e.svc.Queue.Enqueue(ctx, metadata.JobRefresh, 10, false, tg); err != nil {
		t.Fatal(err)
	}
	if j, _ := e.svc.Queue.TargetJob(ctx, tg); j.State != "queued" || j.Kind != "refresh" {
		t.Fatalf("queued: %+v", j)
	}
	job, err := e.svc.Queue.Claim(ctx)
	if err != nil || job == nil {
		t.Fatal(err)
	}
	if j, _ := e.svc.Queue.TargetJob(ctx, tg); j.State != "running" {
		t.Fatalf("running: %+v", j)
	}
	if err := e.svc.Queue.Complete(ctx, job); err != nil {
		t.Fatal(err)
	}
	if j, _ := e.svc.Queue.TargetJob(ctx, tg); j.State != "none" {
		t.Fatalf("done: %+v", j)
	}
}
