//go:build !unix || ios

package service

import "io/fs"

func ownFile(fs.FileInfo) bool { return false }

func devOf(string) (ttyDevice, bool) { return ttyDevice{}, false }
