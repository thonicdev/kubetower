//go:build !race

package fieldpath

// raceEnabled says the race detector is on, which slows every walk several
// times over: a time ceiling is not measured under it.
const raceEnabled = false
