package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blox-eng/matchblox/internal/config"
	"github.com/blox-eng/matchblox/internal/gitscan"
	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// pushJudgeTimeout bounds the judgment of one push: the remote is asked
// once, and each line of the default branch is read.
const pushJudgeTimeout = 50 * time.Second

const zeroSHA = "0000000000000000000000000000000000000000"

// pushAct judges the push a match's pre-push hook asks about, as the
// hook's process pid: why it waits, "" when it goes. Only a line to the
// remote's default branch is judged; every other line goes. The pass of
// each line that goes is kept in the service's records, which no match can
// write.
func (s *Service) pushAct(ctx context.Context, pid int, ask proto.PushAsk) proto.PushReply {
	ctx, cancel := context.WithTimeout(ctx, pushJudgeTimeout)
	defer cancel()
	records, err := s.reviewRecords()
	if err != nil {
		return proto.PushReply{Why: "push waits: the review cannot open its records: " + err.Error()}
	}
	if !filepath.IsAbs(ask.Dir) {
		return proto.PushReply{Why: "push waits: matchblox cannot tell which checkout pushes"}
	}
	run := s.reviewGit()
	remote, err := review.AskRemote(ctx, s.remoteGit(), ask.Dir, ask.Remote, ask.URL)
	if err != nil {
		return proto.PushReply{Why: review.RemoteUnseen(remote)}
	}
	cfg, err := config.Load(s.configPath())
	if err != nil { // it may hold a stricter gate
		return proto.PushReply{Why: "push waits: config.toml does not parse: " + err.Error()}
	}
	h := hold{run: run, dir: ask.Dir, reviews: s.reviewsRoot(), records: records, remote: remote,
		repo: review.RepoKey(ctx, run, ask.Dir), surfaces: cfg.Review.SurfacesOrDefault()}
	h.stop = cfg.Review.StopFor(h.repo)
	var passes []review.Pass
	sc := bufio.NewScanner(strings.NewReader(ask.Refs))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 4 {
			continue
		}
		local, remoteRef, remoteSHA := f[1], f[2], f[3]
		branch, isBranch := strings.CutPrefix(remoteRef, "refs/heads/")
		if local == zeroSHA || !isBranch || remote.DefaultBranch != "" && branch != remote.DefaultBranch {
			continue // a delete, a tag or a work branch: only what lands on the default branch waits
		}
		p, why := h.ref(ctx, branch, local, remoteRef, remoteSHA)
		if why != "" {
			return proto.PushReply{Why: why}
		}
		passes = append(passes, p)
	}
	for _, p := range passes {
		if err := records.AddPass(p); err != nil {
			return proto.PushReply{Why: "push waits: the review cannot keep that " + p.Head[:7] + " went: " + err.Error()}
		}
	}
	return proto.PushReply{}
}

// hold is what every line of one push is decided with.
type hold struct {
	run                      gitscan.Runner
	dir, reviews, repo, stop string
	records                  *review.Records
	surfaces                 map[string][]string
	remote                   review.RemoteView
}

// ref decides one line of a push: local goes to remoteRef, which the
// remote has at remoteSHA, read in the review of branch. A line that goes
// comes back as the pass to keep once the whole push goes.
func (h hold) ref(ctx context.Context, branch, local, remoteRef, remoteSHA string) (review.Pass, string) {
	cannot := func(err error) string {
		return fmt.Sprintf("push waits: the review cannot read %s for %s: %v · head %s", branch, remoteRef, err, local[:min(7, len(local))])
	}
	store, err := review.Open(h.reviews, h.repo, branch)
	if err != nil {
		return review.Pass{}, cannot(err)
	}
	if remoteSHA == zeroSHA {
		remoteSHA = ""
	}
	j, err := review.Judge(ctx, h.run, h.dir, review.JudgeInput{
		SHA: local, Branch: branch, Ref: remoteRef, RemoteSHA: remoteSHA,
		Remote: h.remote, Repo: h.repo, Store: store, Stop: h.stop, Surfaces: h.surfaces,
		Passes: h.records.Passes(h.remote.URL, remoteRef),
	})
	switch {
	case errors.Is(err, review.ErrUnseen):
		return review.Pass{}, review.RemoteUnseen(h.remote)
	case err != nil:
		return review.Pass{}, cannot(err)
	case j.Verdict.Waits:
		labels := make([]string, len(j.Verdict.Why))
		for i, w := range j.Verdict.Why {
			labels[i] = w.Label
		}
		return review.Pass{}, "push waits: review waits in NEEDS YOU · why: " + strings.Join(labels, ", ") + " · head " + local[:7]
	}
	head := j.Review.Head
	if j.Done {
		head = local
	}
	return review.Pass{URL: h.remote.URL, Ref: remoteRef, Head: head}, ""
}

// remoteGit asks a remote what it has: ReviewGit, else git run outside
// every checkout, so no config a match writes takes part, with the
// owner's own config and credentials.
func (s *Service) remoteGit() gitscan.Runner {
	if s.ReviewGit != nil {
		return s.ReviewGit
	}
	return func(ctx context.Context, _ string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-c", "protocol.ext.allow=never"}, args...)...) //nolint:gosec // ls-remote with its own argv
		cmd.Dir = os.TempDir()
		cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") }), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
		return gitscan.OutputMax(cmd, review.MaxDiff)
	}
}

// reviewRecords are the service's signed records of passes and pushes,
// opened once. The passes older review stores kept move in at that open;
// a move that fails is logged and tried again at the next start.
func (s *Service) reviewRecords() (*review.Records, error) {
	s.reviewRecs.once.Do(func() {
		s.reviewRecs.r, s.reviewRecs.err = review.OpenRecords(s.recordsRoot())
		if s.reviewRecs.err != nil {
			return
		}
		if err := s.reviewRecs.r.MigratePasses(s.reviewsRoot()); err != nil {
			fmt.Fprintln(s.reviewLogger(), "matchblox: review: the passes of the review stores did not move:", err)
		}
	})
	return s.reviewRecs.r, s.reviewRecs.err
}

// recordsOpen is the service's records, opened on first use.
type recordsOpen struct {
	once sync.Once
	r    *review.Records
	err  error
}
