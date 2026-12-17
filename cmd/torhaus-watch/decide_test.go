package main

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func kinds(as []action) map[string]string {
	m := map[string]string{}
	for _, a := range as {
		m[a.Unit] = a.Kind
	}
	return m
}

func TestAPartThatShouldRunAndDoesNotIsStarted(t *testing.T) {
	w := newWatch()
	got := kinds(w.decide([]unitObs{{Name: "a.service", Active: "failed"}, {Name: "b.service", Active: "active"}}, t0))
	if got["a.service"] != "start" || got["b.service"] != "" {
		t.Fatalf("%v", got)
	}
}

func TestAPartThatIsStartingIsLeftAlone(t *testing.T) {
	w := newWatch()
	if got := w.decide([]unitObs{{Name: "a.service", Active: "activating"}}, t0); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestAPartSetToStoppedIsKeptStopped(t *testing.T) {
	w := newWatch()
	w.Want["a.service"] = "stopped"
	got := kinds(w.decide([]unitObs{{Name: "a.service", Active: "active"}}, t0))
	if got["a.service"] != "stop" {
		t.Fatalf("a running part that should be stopped: %v", got)
	}
	if got := w.decide([]unitObs{{Name: "a.service", Active: "inactive"}}, t0); len(got) != 0 {
		t.Fatalf("a stopped part that should be stopped was touched: %v", got)
	}
}

func TestAPartThatCrashesInALoopIsGivenUpOnOnce(t *testing.T) {
	w := newWatch()
	down := []unitObs{{Name: "a.service", Active: "failed"}}
	for i := 0; i < 3; i++ {
		if got := kinds(w.decide(down, t0.Add(time.Duration(i)*time.Minute))); got["a.service"] != "start" {
			t.Fatalf("start %d: %v", i, got)
		}
	}
	if got := kinds(w.decide(down, t0.Add(4*time.Minute))); got["a.service"] != "giveup" {
		t.Fatalf("the fourth time within ten minutes: %v", got)
	}
	if got := w.decide(down, t0.Add(5*time.Minute)); len(got) != 0 {
		t.Fatalf("given up is said once and then left alone: %v", got)
	}
	// A human starts it again: the count begins anew.
	w.forgive("a.service")
	if got := kinds(w.decide(down, t0.Add(6*time.Minute))); got["a.service"] != "start" {
		t.Fatalf("after a human's start: %v", got)
	}
}

func TestOldStartsAreForgotten(t *testing.T) {
	w := newWatch()
	down := []unitObs{{Name: "a.service", Active: "failed"}}
	for i := 0; i < 3; i++ {
		w.decide(down, t0.Add(time.Duration(i)*time.Minute))
	}
	if got := kinds(w.decide(down, t0.Add(30*time.Minute))); got["a.service"] != "start" {
		t.Fatalf("three starts half an hour ago are not a loop: %v", got)
	}
}

func TestResourcesAreJudgedInThreeLevels(t *testing.T) {
	level := func(r resources) map[string]string {
		m := map[string]string{}
		for _, f := range judge(r) {
			m[f.What] = f.Level
		}
		return m
	}
	ok := resources{DiskFreePct: 40, MemAvailPct: 20, Load1: 2, CPUs: 20}
	if got := level(ok); len(got) != 0 {
		t.Fatalf("a healthy machine: %v", got)
	}
	if got := level(resources{DiskFreePct: 8, MemAvailPct: 20, CPUs: 20}); got["disk"] != "warn" {
		t.Fatalf("%v", got)
	}
	if got := level(resources{DiskFreePct: 3, MemAvailPct: 2, Load1: 80, CPUs: 20}); got["disk"] != "alarm" || got["memory"] != "alarm" || got["cpu"] != "warn" {
		t.Fatalf("%v", got)
	}
}

func TestAStateIsReportedWhenItChangesNotEveryRound(t *testing.T) {
	w := newWatch()
	if !w.changed("disk", "warn") {
		t.Fatal("the first warn is news")
	}
	if w.changed("disk", "warn") {
		t.Fatal("the same warn again is not")
	}
	if !w.changed("disk", "ok") {
		t.Fatal("the recovery is")
	}
	if w.changed("memory", "ok") {
		t.Fatal("a thing that was never wrong has nothing to report")
	}
}
