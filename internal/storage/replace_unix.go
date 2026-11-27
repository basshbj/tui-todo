//go:build !windows

package storage

import "os"

func replace(from, to string) error    { return os.Rename(from, to) }
func publishNew(from, to string) error { return os.Link(from, to) }
