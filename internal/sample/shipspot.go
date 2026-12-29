package sample

import "time"

// ShipSpot is a session's place in the merge queue, as its host keeps it
// (internal/mergeq). The console and the lists of the apps group by it. On
// a session, nil means that no queue speaks for it: each list then goes by
// the rules it had before the queue.
type ShipSpot struct {
	// State is "in", "failed" (a pull request needs the person), or "".
	State string `json:"state,omitempty"`
	// Was, on a failed one: the session was in the queue.
	Was bool `json:"was,omitempty"`
	// Asks: a review card or a stoker's go waits for the person.
	Asks bool   `json:"asks,omitempty"`
	Repo string `json:"repo,omitempty"`
	// Number is the pull request that merges next; on a row that deploys,
	// the one that merged. Word is its state as ships.Ship.Word says it.
	Number int    `json:"number,omitempty"`
	Word   string `json:"word,omitempty"`
	Open   int    `json:"open,omitempty"`   // the session's open pull requests
	Can    bool   `json:"can,omitempty"`    // it can merge, as last read
	Behind bool   `json:"behind,omitempty"` // it is only behind
	Going  bool   `json:"going,omitempty"`  // it merged, and its deploy runs
	Head   string `json:"head,omitempty"`   // the head commit that was read
	// Merging: a phone's merge of it runs, or ran and GitHub was not read
	// since.
	Merging bool `json:"merging,omitempty"`
	// Ready is since when it can merge or is only behind.
	Ready time.Time `json:"ready,omitzero"`
	// Old is when an old reading was made: nothing merges on it.
	Old time.Time `json:"old,omitzero"`
	// Place is the person's own place in the queue, higher first; 0: none.
	Place float64 `json:"place,omitempty"`
	// On is the lowest open pull request built on it; 0: none.
	On int `json:"on,omitempty"`
	// Files are its changed files, at most 100; nil: not read yet.
	Files []string `json:"files,omitempty"`
}
