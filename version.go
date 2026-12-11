package main

import "strconv"

// buildStamp is stamped at compile time with the Unix seconds of the build:
//
//	go build -ldflags "-X main.buildStamp=$(date +%s)"
//
// It is the version peers compare to decide who pushes an update. Dev builds
// without the stamp compare as the oldest possible version (0), so any stamped
// release always wins.
var buildStamp string

func buildVersion() int64 {
	v, _ := strconv.ParseInt(buildStamp, 10, 64)
	return v
}
