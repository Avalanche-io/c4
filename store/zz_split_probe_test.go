package store

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/Avalanche-io/c4"
)

// A CI probe, not for merging: what an Open that fails during another
// process's split returns on Windows. It repeats the scenario of
// TestTreeStoreSplitKeepsObjectsVisible and records every failed Open's
// error (type, text, errno), then fails with the tally so the log shows it.
func TestZZSplitProbeWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a probe for Windows")
	}
	const rounds, threshold = 4, DefaultSplitThreshold
	tally := map[string]int{}
	var calls, opens, misses, openMisses int64
	for r := 0; r < rounds; r++ {
		dir := t.TempDir()
		w := splitTestStore(t, dir, threshold)
		ids := make([]c4.ID, 0, threshold)
		for i := 0; i < threshold; i++ {
			ids = append(ids, putRandom(t, w))
		}
		o := splitTestStore(t, dir, threshold)
		var stop int32
		var mu sync.Mutex
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pass := 0; atomic.LoadInt32(&stop) == 0 || pass < 1; pass++ {
				for _, id := range ids {
					atomic.AddInt64(&calls, 1)
					if !o.Has(id) {
						atomic.AddInt64(&misses, 1)
					}
					atomic.AddInt64(&opens, 1)
					f, err := o.Open(id)
					if err != nil {
						atomic.AddInt64(&openMisses, 1)
						var errno syscall.Errno
						en := "none"
						if errors.As(err, &errno) {
							en = fmt.Sprintf("%d", uintptr(errno))
						}
						var pe *os.PathError
						op := "?"
						if errors.As(err, &pe) {
							op = pe.Op
						}
						key := fmt.Sprintf("op=%s errno=%s notexist=%v moving=%v text=%q", op, en, os.IsNotExist(err), moving(err), strings.Replace(err.Error(), dir, "DIR", 1))
						key = strings.Replace(key, id.String(), "ID", -1)
						mu.Lock()
						tally[key]++
						mu.Unlock()
						continue
					}
					f.Close()
				}
			}
		}()
		putRandom(t, w)
		atomic.StoreInt32(&stop, 1)
		wg.Wait()
	}
	var keys []string
	for k := range tally {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "%d rounds at threshold %d: %d Has calls, %d misses; %d Opens, %d failed\n", rounds, threshold, calls, misses, opens, openMisses)
	for _, k := range keys {
		fmt.Fprintf(&b, "  %5d  %s\n", tally[k], k)
	}
	t.Errorf("probe result (always reported):\n%s", b.String())
}
