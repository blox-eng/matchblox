package service

import (
	"fmt"
	"slices"

	"github.com/blox-eng/matchblox/internal/chains"
	"github.com/blox-eng/matchblox/internal/sample"
)

// noReach is why a message may not go: send is what its sender hears at
// once, with the command that helps, and late what it hears of a line that
// waited, after "did not get your line". Both "": it may go.
type noReach struct{ send, late string }

// mayReach tells if from may message to: both share a chain, or their
// repositories one GitHub owner, and to is not off. chain is the id of the
// chain they share, and owner the owner, "" for none. It runs git, so
// callers must not hold mu.
func (s *Service) mayReach(from, to sample.Session) (chain, owner string, no noReach) {
	return s.reach(memberOf(from), to, func() string { return s.repoOwner(from.Cwd) })
}

// mayStillReach is mayReach for a line that waited, as it goes. A sender
// that ended counts with the owner it sent the line with.
func (s *Service) mayStillReach(it chains.Item, to sample.Session) noReach {
	_, _, no := s.reach(it.From, to, func() string {
		if from, ok := s.sessionOf(it.From); ok {
			return s.repoOwner(from.Cwd)
		}
		return it.Owner
	})
	return no
}

func (s *Service) reach(from chains.Member, to sample.Session, fromOwner func() string) (chain, owner string, no noReach) {
	if s.ChainsSend == "off" {
		return "", "", noReach{sendOff, "sends are off on this host"}
	}
	s.mu.Lock()
	st := s.chainsLocked()
	off := slices.ContainsFunc(st.Off, memberOf(to).Same)
	c, chained := st.Shared(from, memberOf(to))
	s.mu.Unlock()
	if off {
		return "", "", noReach{to.Name + " is off: it takes no messages. It can run: matchblox chain --on", chains.LostOff}
	}
	if s.ChainsSend != "owner" {
		if chained {
			return c.ID, "", noReach{}
		}
		return "", "", noReach{fmt.Sprintf("%s is not in your chain. Run `matchblox chain %s` first.", to.Name, to.Name), chains.LostUnchained}
	}
	mine, theirs := fromOwner(), s.repoOwner(to.Cwd)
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
		fmt.Sprintf("%s, and you share no chain. Run `matchblox chain %s` first.", why, to.Name),
		"you share no chain and no GitHub owner now",
	}
}
