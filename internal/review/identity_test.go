package review

import (
	"testing"
	"time"
)

func TestIdentityOfAURL(t *testing.T) {
	same := [][]string{
		{"https://github.com/Alice/Desk.git", "git@github.com:alice/desk", "ssh://git@github.com/alice/desk.git", "https://GitHub.com/alice/desk/", "ssh://git@ssh.github.com:443/alice/desk.git", "ssh://git@github.com:22/Alice/Desk"},
		{"ssh://git@build-box:2222/srv/desk.git", "ssh://git@Build-Box:2222/srv/desk.git/"},
		{"git@build-box:srv/desk", "git@BUILD-BOX:srv/desk/"},
		{"https://example.com/alice/desk", "https://EXAMPLE.com/alice/desk/"},
	}
	for _, group := range same {
		for _, u := range group[1:] {
			if Identity(u) != Identity(group[0]) {
				t.Errorf("Identity(%q) = %q, want %q as of %q", u, Identity(u), Identity(group[0]), group[0])
			}
		}
	}
	// Hostile: spellings that may reach two repositories stay two.
	for _, pair := range [][2]string{
		{"https://example.com/Alice/Desk", "https://example.com/alice/desk"},
		{"git@github.com:alice/desk", "git@github.com:alice/other"},
		{"ssh://build-box:2222/srv/desk", "ssh://build-box/srv/desk"},
		{"ssh://git@build-box/srv/desk.git", "ssh://git@build-box/srv/desk"},
		{"git@build-box:srv/desk.git", "git@build-box:srv/desk"},
		{"https://example.com/alice/desk.git", "https://example.com/alice/desk"},
		{"ssh://alice@build-box/srv/desk", "ssh://bob@build-box/srv/desk"},
		{"alice@build-box:srv/desk", "bob@build-box:srv/desk"},
		{"/srv/desk.git", "/srv/desk"},
		{"/srv/desk.git", "/srv/desk.git/."},
		{"ssh://bob@github.com/alice/desk", "git@github.com:alice/desk"},
	} {
		if Identity(pair[0]) == Identity(pair[1]) {
			t.Errorf("Identity(%q) == Identity(%q)", pair[0], pair[1])
		}
	}
}

// Hostile: the remote it first knew is the URL every alias of its
// repository is kept under, and the remotes a checkout ever named stay
// known after its config drops them.
func TestKnownRemotesOfACheckout(t *testing.T) {
	r, err := OpenRecords(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SeeRemotes("/c/.git", []string{"https://github.com/alice/desk.git"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := r.Canonical("git@github.com:Alice/Desk"); got != "https://github.com/alice/desk.git" {
		t.Errorf("Canonical of an alias = %q", got)
	}
	if got := r.Canonical("https://github.com/alice/desk.git/."); got != "https://github.com/alice/desk.git/." {
		t.Errorf("Canonical of another = %q", got)
	}
	if err := r.SeeRemotes("/c/.git", []string{"git@github.com:alice/desk", "/nowhere"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := r.KnownRemotes("/c/.git", time.Now()); len(got) != 2 || got[0] != "https://github.com/alice/desk.git" || got[1] != "/nowhere" {
		t.Errorf("KnownRemotes = %q, want the first spelling and /nowhere", got)
	}
	if got := r.KnownRemotes("/c/.git", time.Now().Add(knownKept+time.Hour)); len(got) != 0 {
		t.Errorf("KnownRemotes past knownKept = %q", got)
	}
}
