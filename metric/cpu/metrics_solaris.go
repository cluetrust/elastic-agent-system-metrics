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

package cpu

/*
#include <unistd.h>
*/
import "C"

import (
	"fmt"

	"github.com/elastic/elastic-agent-libs/opt"
	"github.com/siebenmann/go-kstat"
)

var system struct {
	ticks uint64
}

func init() {
	system.ticks = uint64(C.sysconf(C._SC_CLK_TCK))
}

func tick2msec(val uint64) uint64 {
	return val * 1000 / system.ticks
}

type cpuTicks struct {
	user, sys, idle, wait uint64
}

// Get returns CPUMetrics for solaris/illumos using kstat.
// Per-CPU ticks come from "cpu:N:sys" named statistics
// (cpu_ticks_user/kernel/idle/wait); CPU info comes from
// "cpu_info:N:cpu_infoN".
func Get(_ *Monitor) (CPUMetrics, error) {
	tok, err := kstat.Open()
	if err != nil {
		return CPUMetrics{}, fmt.Errorf("kstat open: %w", err)
	}
	defer tok.Close()

	var total cpuTicks
	var perCPU []CPU
	var info []CPUInfo

	for _, ks := range tok.All() {
		switch ks.Module {
		case "cpu":
			if ks.Name != "sys" {
				continue
			}
			t, err := readCPUSys(ks)
			if err != nil {
				return CPUMetrics{}, err
			}
			perCPU = append(perCPU, CPU{
				User: opt.UintWith(tick2msec(t.user)),
				Sys:  opt.UintWith(tick2msec(t.sys)),
				Idle: opt.UintWith(tick2msec(t.idle)),
				Wait: opt.UintWith(tick2msec(t.wait)),
			})
			total.user += t.user
			total.sys += t.sys
			total.idle += t.idle
			total.wait += t.wait
		case "cpu_info":
			ci, err := readCPUInfo(ks)
			if err != nil {
				return CPUMetrics{}, err
			}
			info = append(info, ci)
		}
	}

	return CPUMetrics{
		totals: CPU{
			User: opt.UintWith(tick2msec(total.user)),
			Sys:  opt.UintWith(tick2msec(total.sys)),
			Idle: opt.UintWith(tick2msec(total.idle)),
			Wait: opt.UintWith(tick2msec(total.wait)),
		},
		list:    perCPU,
		CPUInfo: info,
	}, nil
}

func readCPUSys(ks *kstat.KStat) (cpuTicks, error) {
	if err := ks.Refresh(); err != nil {
		return cpuTicks{}, fmt.Errorf("kstat refresh %s: %w", ks, err)
	}
	get := func(name string) (uint64, error) {
		n, err := ks.GetNamed(name)
		if err != nil {
			return 0, fmt.Errorf("kstat %s:%s: %w", ks, name, err)
		}
		return n.UintVal, nil
	}
	var t cpuTicks
	var err error
	if t.user, err = get("cpu_ticks_user"); err != nil {
		return cpuTicks{}, err
	}
	if t.sys, err = get("cpu_ticks_kernel"); err != nil {
		return cpuTicks{}, err
	}
	if t.idle, err = get("cpu_ticks_idle"); err != nil {
		return cpuTicks{}, err
	}
	if t.wait, err = get("cpu_ticks_wait"); err != nil {
		return cpuTicks{}, err
	}
	return t, nil
}

func readCPUInfo(ks *kstat.KStat) (CPUInfo, error) {
	if err := ks.Refresh(); err != nil {
		return CPUInfo{}, fmt.Errorf("kstat refresh %s: %w", ks, err)
	}
	var info CPUInfo
	if n, err := ks.GetNamed("brand"); err == nil {
		info.ModelName = n.StringVal
	}
	if n, err := ks.GetNamed("clock_MHz"); err == nil {
		info.Mhz = float64(n.IntVal)
	}
	if n, err := ks.GetNamed("chip_id"); err == nil {
		info.PhysicalID = int(n.IntVal)
	}
	if n, err := ks.GetNamed("core_id"); err == nil {
		info.CoreID = int(n.IntVal)
	}
	return info, nil
}
