package service

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/sample"
)

// noReach is why a message may not go: send is what its sender hears at
// once, with the command that helps, and late what it hears of a line that
// waited, after "did not get your line". Both "": it may go. unread: an
// owner cannot be read now, so a line that waited waits on.
type noReach struct {
	send, late string
	unread     bool
}

// mayReach tells if from may message to: both share a chain, or their
// repositories one GitHub owner, and to is not off. chain is the id of the
// chain they share, and owner the owner, "" for none. It runs git, so
// callers must not hold mu.
func (s *Service) mayReach(from, to sample.Session) (chain, owner string, no noReach) {
	return s.reach(memberOf(from), to, func() (string, error) { return s.repoOwner(from.Cwd) },
		func() (string, error) { return s.repoOwner(to.Cwd) })
}

// mayStillReach is mayReach for a line that waited, as it goes. A sender
// that ended counts with the owner it sent the line with. So does a side whose
// folder is gone, while it is still in that folder: it can never be read again.
func (s *Service) mayStillReach(it chains.Item, to sample.Session) noReach {
	ownerAt := func(cwd, sentAt string) (string, error) {
		owner, err := s.repoOwner(cwd)
		if !errors.Is(err, fs.ErrNotExist) {
			return owner, err
		}
		if cwd != sentAt {
			return "", nil
		}
		return it.Owner, nil
	}
	_, _, no := s.reach(it.From, to, func() (string, error) {
		if from, ok := s.sessionOf(it.From); ok {
			return ownerAt(from.Cwd, it.FromDir)
		}
		return it.Owner, nil
	}, func() (string, error) { return ownerAt(to.Cwd, it.ToDir) })
	return no
}

func (s *Service) reach(from chains.Member, to sample.Session, fromOwner, toOwner func() (string, error)) (chain, owner string, no noReach) {
	if s.ChainsSend == "off" {
		return "", "", noReach{send: sendOff, late: "sends are off on this host"}
	}
	s.mu.Lock()
	st := s.chainsLocked()
	off := slices.ContainsFunc(st.Off, memberOf(to).Same)
	c, chained := st.Shared(from, memberOf(to))
	s.mu.Unlock()
	if off {
		return "", "", noReach{send: to.Name + " is off: it takes no messages. It can run: matchblox chain --on", late: chains.LostOff}
	}
	if s.ChainsSend != "owner" {
		if chained {
			return c.ID, "", noReach{}
		}
		return "", "", noReach{send: fmt.Sprintf("%s is not in your chain. Run `matchblox chain %s` first.", to.Name, to.Name), late: chains.LostUnchained}
	}
	mine, mineErr := fromOwner()
	theirs, theirsErr := toOwner()
	if mine != "" && mine == theirs {
		owner = mine
	}
	if chained || owner != "" {
		return c.ID, owner, noReach{}
	}
	why := to.Name + " works for another GitHub owner"
	switch {
	case mine == "":
		why = "matchblox finds no GitHub owner for your folder"
	case theirs == "":
		why = "matchblox finds no GitHub owner for the folder of " + to.Name
	}
	return "", "", noReach{
		send: fmt.Sprintf("%s, and you share no chain. Run `matchblox chain %s` first.", why, to.Name),
		late: "you share no chain and no GitHub owner now",
		// A side that surely has none settles it, whatever the other's is.
		unread: mineErr != nil && (theirsErr != nil || theirs != "") || theirsErr != nil && mine != "",
	}
}
