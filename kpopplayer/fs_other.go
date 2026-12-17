//go:build !windows

package main

import "os"

func diskFree(dir string) uint64        { return 0 }
func listDrives() []driveInfo           { return []driveInfo{{Path: "/", Name: "/", Kind: "disk"}} }
func isHiddenEntry(fi os.FileInfo) bool { return false }
