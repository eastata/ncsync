//go:build linux

package main

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

// convRandomOps applies random legitimate server-side changes over a small name
// space, so paths repeatedly collide: a name is a file, then a directory, then
// gone, then recreated, at every depth.
type convRandomOps struct {
	mu      sync.Mutex // serializes changes made from mid-pass hooks on several workers
	rng     *rand.Rand
	remote  *convRemote
	counter int
	log     func(string)
}

func (o *convRandomOps) path(maxDepth int) string {
	names := []string{"a", "b", "c", "d"}
	depth := 1 + o.rng.Intn(maxDepth)
	out := names[o.rng.Intn(len(names))]
	for i := 1; i < depth; i++ {
		out += "/" + names[o.rng.Intn(len(names))]
	}
	return out
}

func (o *convRandomOps) existing(kind string) (string, bool) {
	paths := o.remote.Paths(kind)
	if len(paths) == 0 {
		return "", false
	}
	return paths[o.rng.Intn(len(paths))], true
}

func (o *convRandomOps) content() []byte {
	o.counter++
	return []byte(fmt.Sprintf("version %d", o.counter))
}

// apply performs one random change and reports what it did.
func (o *convRandomOps) apply() {
	o.mu.Lock()
	defer o.mu.Unlock()
	describe := func(ok bool, format string, args ...any) {
		status := ""
		if !ok {
			status = " (not applicable)"
		}
		o.log(fmt.Sprintf(format, args...) + status)
	}
	switch choice := o.rng.Intn(12); {
	case choice <= 2:
		name, data := o.path(4), o.content()
		describe(o.remote.Put(name, data), "put %s", name)
	case choice == 3:
		if name, found := o.existing(""); found {
			describe(o.remote.Remove(name), "remove %s", name)
		}
	case choice == 4:
		if name, found := o.existing("file"); found {
			describe(o.remote.Put(name, o.content()), "modify %s", name)
		}
	case choice == 5:
		if name, found := o.existing(""); found {
			to := o.path(4)
			describe(o.remote.Move(name, to), "move %s -> %s", name, to)
		}
	case choice == 6:
		if name, found := o.existing("file"); found {
			describe(o.remote.Replace(name, true, nil) && o.remote.Put(name+"/"+"in", o.content()), "replace file %s with a directory", name)
		}
	case choice == 7:
		if name, found := o.existing("dir"); found {
			describe(o.remote.Replace(name, false, o.content()), "replace directory %s with a file", name)
		}
	case choice == 8:
		name := o.path(3)
		describe(o.remote.Mkdir(name), "mkdir %s", name)
	case choice == 9:
		if name, found := o.existing("dir"); found {
			ok := o.remote.Remove(name)
			describe(ok && o.remote.Put(name+"/again", o.content()), "recreate directory %s", name)
		}
	case choice == 10:
		if name, found := o.existing("dir"); found {
			describe(o.remote.Remove(name), "remove directory tree %s", name)
		}
	default:
		if name, found := o.existing("file"); found {
			describe(o.remote.Remove(name), "remove file %s", name)
		}
	}
}

// convSeedRange returns the first seed and the number of seeds to run.
// NCSYNC_CONVERGENCE_SEEDS widens the search and NCSYNC_CONVERGENCE_FIRST_SEED
// moves it, so a long exploratory run can cover seeds the default run skips.
func convSeedRange() (first, count int) {
	first, count = 1, 5
	if value, err := strconv.Atoi(os.Getenv("NCSYNC_CONVERGENCE_SEEDS")); err == nil && value > 0 {
		count = value
	}
	if value, err := strconv.Atoi(os.Getenv("NCSYNC_CONVERGENCE_FIRST_SEED")); err == nil && value > 0 {
		first = value
	}
	return first, count
}

// TestMirrorConvergesUnderRandomServerChanges is the end-user contract as a
// property: whatever legitimate changes happen on the server, in whatever
// order and at whatever depth, including in the middle of a reconciliation
// pass, once they stop the mirror becomes an exact copy of the server.
func TestMirrorConvergesUnderRandomServerChanges(t *testing.T) {
	first, count := convSeedRange()
	for seed := first; seed < first+count; seed++ {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			h := newConvHarness(t)
			ops := &convRandomOps{rng: rand.New(rand.NewSource(int64(seed))), remote: h.remote}
			ops.log = func(line string) { h.trace = append(h.trace, line) }
			for i := 0; i < 6; i++ {
				ops.apply()
			}
			h.minutes(2)

			for step := 0; step < 16; step++ {
				// Occasionally the server changes while the mirror is mid-pass,
				// at the next listing or download it makes.
				if ops.rng.Intn(5) == 0 {
					hook := func(string) {
						h.remote.onList, h.remote.onOpen = nil, nil
						h.trace = append(h.trace, "(during a reconciliation pass)")
						ops.apply()
					}
					if ops.rng.Intn(2) == 0 {
						h.remote.onList = hook
					} else {
						h.remote.onOpen = hook
					}
				}
				ops.apply()
				switch ops.rng.Intn(7) {
				case 0, 1:
					h.minutes(1 + ops.rng.Intn(3))
				case 2:
					h.advance(time.Hour)
					_ = h.pass()
				case 3:
					// Long gaps let deletion holds mature in the middle of the churn.
					h.advance(26 * time.Hour)
					if err := h.rec.ScheduleFullScan(h.ctx); err != nil {
						t.Fatalf("schedule full scan: %v", err)
					}
					_ = h.pass()
				case 4:
					_ = h.pass()
				}
			}
			h.remote.onList, h.remote.onOpen = nil, nil
			h.settle()
			h.requireConverged(fmt.Sprintf("seed %d", seed))
		})
	}
}
