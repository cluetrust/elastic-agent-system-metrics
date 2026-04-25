// Licensed to Elasticsearch B.V. under one or more contributor
// license agreements. See the NOTICE file distributed with
// this work for additional information regarding copyright
// ownership. Elasticsearch B.V. licenses this file to you under
// the Apache License, Version 2.0 (the "License"); you may
// not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

//go:build solaris

package memory

import (
	"fmt"
	"os"

	"github.com/elastic/elastic-agent-libs/opt"
	"github.com/elastic/elastic-agent-system-metrics/metric/system/resolve"
	"github.com/siebenmann/go-kstat"
)

var pagesize uint64

func init() {
	pagesize = uint64(os.Getpagesize())
}

// get returns system memory metrics for solaris/illumos using kstat.
//
// In a non-global zone the per-zone "memory_cap" kstat is preferred — that
// reports the zone's physical and swap caps along with current rss/swap
// usage in bytes, matching what the zone admin sees. In the global zone
// (or if the cap kstat is unavailable) we fall back to "unix:0:system_pages"
// for host-wide physmem/freemem and "unix:0:vminfo" for swap totals.
func get(_ resolve.Resolver) (Memory, error) {
	var mem Memory

	tok, err := kstat.Open()
	if err != nil {
		return mem, fmt.Errorf("kstat open: %w", err)
	}
	defer tok.Close()

	if readZoneCappedMemory(tok, &mem) {
		return mem, nil
	}
	return mem, readHostMemory(tok, &mem)
}

// readZoneCappedMemory populates mem from the per-zone memory_cap kstat if
// we appear to be in a non-global zone with a memory cap. Detection is
// based on visibility: non-global zones only see their own memory_cap
// kstat, so exactly one visible memory_cap means we are in that zone.
// Returns true if values were set.
func readZoneCappedMemory(tok *kstat.Token, mem *Memory) bool {
	var capKS *kstat.KStat
	count := 0
	for _, ks := range tok.All() {
		if ks.Module == "memory_cap" {
			count++
			capKS = ks
		}
	}
	if count != 1 || capKS == nil {
		return false
	}
	if err := capKS.Refresh(); err != nil {
		return false
	}
	physcap, err := capKS.GetNamed("physcap")
	if err != nil || physcap.UintVal == 0 {
		// physcap == 0 means uncapped; treat as host-wide.
		return false
	}
	rss, err := capKS.GetNamed("rss")
	if err != nil {
		return false
	}

	total := physcap.UintVal
	used := rss.UintVal
	if used > total {
		used = total
	}
	free := total - used

	mem.Total = opt.UintWith(total)
	mem.Free = opt.UintWith(free)
	mem.Used.Bytes = opt.UintWith(used)
	mem.Actual.Free = opt.UintWith(free)
	mem.Actual.Used.Bytes = opt.UintWith(used)

	if swapcap, err := capKS.GetNamed("swapcap"); err == nil && swapcap.UintVal > 0 {
		if swap, err := capKS.GetNamed("swap"); err == nil {
			sw := swap.UintVal
			sc := swapcap.UintVal
			mem.Swap.Total = opt.UintWith(sc)
			mem.Swap.Used.Bytes = opt.UintWith(sw)
			if sc >= sw {
				mem.Swap.Free = opt.UintWith(sc - sw)
			}
		}
	}

	return true
}

// readHostMemory populates mem from host-wide kstats — used in the global
// zone or when no per-zone memory_cap is available.
func readHostMemory(tok *kstat.Token, mem *Memory) error {
	physmem, err := tok.GetNamed("unix", 0, "system_pages", "physmem")
	if err != nil {
		return fmt.Errorf("kstat unix:0:system_pages:physmem: %w", err)
	}
	freemem, err := tok.GetNamed("unix", 0, "system_pages", "freemem")
	if err != nil {
		return fmt.Errorf("kstat unix:0:system_pages:freemem: %w", err)
	}

	totalBytes := physmem.UintVal * pagesize
	freeBytes := freemem.UintVal * pagesize
	usedBytes := totalBytes - freeBytes

	mem.Total = opt.UintWith(totalBytes)
	mem.Free = opt.UintWith(freeBytes)
	mem.Used.Bytes = opt.UintWith(usedBytes)
	mem.Actual.Free = opt.UintWith(freeBytes)
	mem.Actual.Used.Bytes = opt.UintWith(usedBytes)

	if total, used, free, ok := readSwap(tok); ok {
		mem.Swap.Total = opt.UintWith(total)
		mem.Swap.Used.Bytes = opt.UintWith(used)
		mem.Swap.Free = opt.UintWith(free)
	}
	return nil
}

// readSwap reads vminfo accumulators from kstat and returns instantaneous
// total/used/free swap in bytes. Returns ok=false if any field is missing
// or the updates counter is zero — vminfo is host-scoped and typically
// inaccessible inside a non-global zone, so this is best-effort.
func readSwap(tok *kstat.Token) (total, used, free uint64, ok bool) {
	updates, err := tok.GetNamed("unix", 0, "vminfo", "updates")
	if err != nil || updates.UintVal == 0 {
		return 0, 0, 0, false
	}
	alloc, err := tok.GetNamed("unix", 0, "vminfo", "swap_alloc")
	if err != nil {
		return 0, 0, 0, false
	}
	avail, err := tok.GetNamed("unix", 0, "vminfo", "swap_avail")
	if err != nil {
		return 0, 0, 0, false
	}
	resv, err := tok.GetNamed("unix", 0, "vminfo", "swap_resv")
	if err != nil {
		return 0, 0, 0, false
	}
	n := updates.UintVal
	used = alloc.UintVal / n * pagesize
	free = avail.UintVal / n * pagesize
	total = (alloc.UintVal + avail.UintVal + resv.UintVal) / n * pagesize
	return total, used, free, true
}
