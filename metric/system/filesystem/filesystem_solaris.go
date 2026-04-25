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

package filesystem

import (
	"fmt"

	"github.com/elastic/elastic-agent-libs/opt"
	"golang.org/x/sys/unix"
)

// GetUsage returns the filesystem usage.
//
// illumos/solaris use statvfs(2) rather than statfs(2). Byte sizes are
// derived from Frsize (the fundamental fs block size) per POSIX.
func (fs *FSStat) GetUsage() error {
	var stat unix.Statvfs_t
	if err := unix.Statvfs(fs.Directory, &stat); err != nil {
		return fmt.Errorf("statvfs %s: %w", fs.Directory, err)
	}

	fs.Total = opt.UintWith(stat.Blocks).MultUint64OrNone(stat.Frsize)
	fs.Free = opt.UintWith(stat.Bfree).MultUint64OrNone(stat.Frsize)
	fs.Avail = opt.UintWith(stat.Bavail).MultUint64OrNone(stat.Frsize)
	fs.Files = opt.UintWith(stat.Files)
	fs.FreeFiles = opt.UintWith(stat.Ffree)

	fs.fillMetrics()
	return nil
}
