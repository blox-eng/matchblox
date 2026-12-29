package stoker

import (
	"strings"
	"testing"
)

// TestAnAPICallThatOnlyReadsNeedsNoGo: in a run of 22 hours both waits for
// a go were reads, one of a job's log and one of a repository's settings.
// A call the shell reading knows to be a read passes.
func TestAnAPICallThatOnlyReadsNeedsNoGo(t *testing.T) {
	for _, cmd := range []string{
		`gh api repos/o/r`,
		`gh api repos/o/r --jq '{squash:.allow_squash_merge}'`,
		`gh api repos/o/r/actions/jobs/7/logs > job.log`,
		`gh --version | head -1; gh api repos/o/r/pulls/7 -q .title`,
		`gh api --paginate --slurp repos/o/r/issues -i`,
		`gh -R o/r api repos/o/r/commits --template '{{.sha}}'`,
	} {
		if gs := Guards(cmd); len(gs) != 0 {
			t.Errorf("%q needs %v, want no go", cmd, gs)
		}
	}
}

// TestAnAPICallThatMayWriteStillNeedsItsGo: only a call the guard reads to
// its end as a read passes. Anything that sets a method, a field, a body
// or a header, any flag the guard does not know, and any word the shell
// fills in, keeps the merge go, as before.
func TestAnAPICallThatMayWriteStillNeedsItsGo(t *testing.T) {
	for _, cmd := range []string{
		`gh api -X PUT repos/o/r/pulls/7/merge`,
		`gh api repos/o/r/pulls/7/merge`,
		`gh api -XDELETE repos/o/r/git/refs/heads/x`,
		`gh api --method=PATCH repos/o/r`,
		`gh api -iXPOST repos/o/r/issues`,
		`gh api repos/o/r/issues -f title=x`,
		`gh api repos/o/r/issues -F n=1`,
		`gh api repos/o/r/issues --raw-field a=b`,
		`gh api repos/o/r/issues --input body.json`,
		`gh api graphql -f query='{viewer{login}}'`,
		`gh api graphql`,
		`gh api -H "X-HTTP-Method-Override: PUT" repos/o/r/pulls/7`,
		`gh api $ARGS repos/o/r`,
		`gh api repos/o/r "$(cat flags)"`,
		"gh api repos/o/r `cat flags`",
		`gh api --unknown-flag repos/o/r`,
		`echo -XPOST | xargs gh api repos/o/r/issues`,
		`find . -name f -exec gh api repos/o/r {} +`,
		`bash -c "gh api -X PUT repos/o/r/pulls/7/merge"`,
		`ssh box "gh api repos/o/r"`,
		// A flag before the subcommand is not read as one of the call's.
		`gh -XPOST api repos/o/r/issues`,
		`gh --method=DELETE api repos/o/r/git/refs/heads/x`,
		// A redirect's target is no value: the flag after it is the call's.
		`gh api repos/o/r/issues > --jq -XPOST`,
		`gh api repos/o/r/issues --jq >out -XPOST`,
		`gh api repos/o/r --jq -XPOST`,
		`gh api repos/o/r --jq`,
		// The shell makes words of these: {-X,POST} is -X POST.
		`gh api {-X,POST} repos/o/r/issues`,
		`gh api repos/o/r/issues --jq {.a,-XPOST}`,
		`gh api repos/o/r/issue* -q .x`,
		`gh api ~/x`,
		"gh api repos/o/r --jq .[0].tag_name",
		// What a read prints must not reach a command that runs it.
		`gh api repos/o/r/contents/x --jq .content | bash`,
		`gh api repos/o/r/contents/x | base64 -d | sh`,
		`bash <(gh api repos/o/r/contents/x)`,
		`(gh api repos/o/r)`,
		`gh api repos/o/r --hostname example.com`,
		`gh api repos/o/r --paginate=POST`,
	} {
		if gs := Guards(cmd); len(gs) == 0 {
			t.Errorf("%q passes with no go", cmd)
		}
	}
}

// TestTheBriefSaysWhenTheStokerAnswersForTheBuilder: a stoker said yes to
// a session's question about a push, in the builder's place, in a run whose
// order said nothing of pushes.
func TestTheBriefSaysWhenTheStokerAnswersForTheBuilder(t *testing.T) {
	got := Brief(Order{ID: "run-1", Words: "keep going"}, "ways.md", Hands, Board{})
	for _, want := range []string{
		"asks the builder for a yes",
		"only when the order above says in plain words that you may",
		"Start each message with `Stoker:`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the brief lacks %q", want)
		}
	}
}
