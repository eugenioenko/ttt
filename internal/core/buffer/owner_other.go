//go:build !unix

package buffer

import "os"

const openNoFollow = 0

func keepOwner(*os.File, os.FileInfo) error { return nil }

func hardLinked(os.FileInfo) bool { return false }
