//go:build race

package mark

// Under the race detector the up-to-date test checks the images up to 64
// pixels only: the large ones take minutes there and crowd the other
// packages. Test runs without -race check them all.
const imageLimit = 64
