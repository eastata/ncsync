package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func space(dir, source string) {
	var fs unix.Statfs_t
	must(unix.Statfs(dir, &fs))
	info, err := os.Stat(source)
	must(err)
	fds, _ := os.ReadDir("/proc/self/fd")
	fmt.Printf("space filesystem_type=%x db_bytes=%d available_bytes=%d free_inodes=%d process_fds=%d\n", fs.Type, info.Size(), uint64(fs.Bavail)*uint64(fs.Bsize), fs.Ffree, len(fds))
}
