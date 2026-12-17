package main

import "time"

// What the watchman decides, apart from how it looks and how it acts. No
// model is asked here: a part runs or it does not, a disk is full or it is not.

type unitObs struct {
	Name   string `json:"name"`
	Active string `json:"active"` // systemd's word: active, activating, inactive, failed, deactivating
	Sub    string `json:"sub,omitempty"`
}

type action struct {
	Kind string // start | stop | giveup
	Unit string
}

type resources struct {
	DiskFreePct float64 `json:"disk_free_pct"`
	MemAvailPct float64 `json:"mem_avail_pct"`
	Load1       float64 `json:"load1"`
	CPUs        int     `json:"cpus"`
}

type finding struct {
	What  string `json:"what"`
	Level string `json:"level"` // warn | alarm
	Text  string `json:"text"`
}

const (
	loopStarts = 3                // this many starts of one part ...
	loopWindow = 10 * time.Minute // ... within this time is a crash loop
)

type watch struct {
	Want    map[string]string      `json:"want"` // unit -> "stopped"; anything else should run
	starts  map[string][]time.Time // the watchman's own starts, per unit
	givenUp map[string]bool
	last    map[string]string // what was last reported per subject, to report changes only
}

func newWatch() *watch {
	return &watch{Want: map[string]string{}, starts: map[string][]time.Time{}, givenUp: map[string]bool{}, last: map[string]string{}}
}

// decide looks at the parts and says what to do about each, if anything.
func (w *watch) decide(obs []unitObs, now time.Time) []action {
	var out []action
	for _, u := range obs {
		down := u.Active == "inactive" || u.Active == "failed"
		if w.Want[u.Name] == "stopped" {
			if u.Active == "active" || u.Active == "activating" {
				out = append(out, action{"stop", u.Name})
			}
			continue
		}
		if !down || w.givenUp[u.Name] {
			continue
		}
		var recent []time.Time
		for _, t := range w.starts[u.Name] {
			if now.Sub(t) < loopWindow {
				recent = append(recent, t)
			}
		}
		if len(recent) >= loopStarts {
			w.givenUp[u.Name] = true
			w.starts[u.Name] = recent
			out = append(out, action{"giveup", u.Name})
			continue
		}
		w.starts[u.Name] = append(recent, now)
		out = append(out, action{"start", u.Name})
	}
	return out
}

// forgive is what a human's own start does: the part gets its chances back.
func (w *watch) forgive(unit string) {
	delete(w.givenUp, unit)
	delete(w.starts, unit)
}

func judge(r resources) []finding {
	var out []finding
	switch {
	case r.DiskFreePct < 5:
		out = append(out, finding{"disk", "alarm", "less than 5% of the disk is free"})
	case r.DiskFreePct < 10:
		out = append(out, finding{"disk", "warn", "less than 10% of the disk is free"})
	}
	switch {
	case r.MemAvailPct < 3:
		out = append(out, finding{"memory", "alarm", "less than 3% of the memory is available"})
	case r.MemAvailPct < 6:
		out = append(out, finding{"memory", "warn", "less than 6% of the memory is available"})
	}
	if r.CPUs > 0 && r.Load1 > 2*float64(r.CPUs) {
		out = append(out, finding{"cpu", "warn", "the load is more than twice the number of cores"})
	}
	return out
}

// changed says whether a subject's level is news. "ok" is news only after
// something else.
func (w *watch) changed(subject, level string) bool {
	prev, seen := w.last[subject]
	if !seen {
		prev = "ok"
	}
	w.last[subject] = level
	return prev != level
}
