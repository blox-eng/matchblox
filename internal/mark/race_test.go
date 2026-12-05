//go:build race

package mark

// Under the race detector the up-to-date test checks the images up to 256
// pixels only: the large ones take minutes there. Test runs without -race
// check them all.
const imageLimit = 256
