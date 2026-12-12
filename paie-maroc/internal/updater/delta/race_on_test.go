//go:build race

package delta

// The race detector multiplies memory and time: the realistic-size test
// shrinks under -race (CI) and runs at full size in plain go test.
const raceEnabled = true
