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
		`gh api repos/o/r/actions/jobs/7/logs`,
		`gh api repos/o/r/pulls/7 -q .title`,
		`gh api --paginate --slurp repos/o/r/issues -i`,
		`gh -R o/r api repos/o/r/commits --template '{{.sha}}'`,
		`gh api repos/o/r | jq .name`,
		`gh api repos/o/r --jq ".name" | head -3`,
		`gh api repos/o/r/actions/jobs/7/logs | grep -n 'error' | tail -20`,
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
		// Only > and >> to a named file are plain redirects.
		`gh api repos/o/r/issues >&2 -XPOST`,
		`gh api repos/o/r/issues &> f -XPOST`,
		`gh api repos/o/r/issues 2>&1 -XPOST`,
		`gh api repos/o/r/issues 2> f`,
		`gh api repos/o/r >| f`,
		`gh api repos/o/r > >(bash)`,
		`gh api repos/o/r < body.json`,
		// A pipe goes to a text filter, or the call keeps its go.
		`gh api repos/o/r | while read l; do $l; done`,
		`gh api repos/o/r | { bash; }`,
		`gh api repos/o/r | sort --compress-program=sh`,
		`gh api repos/o/r | xargs -n1 echo`,
		`gh api repos/o/r | awk '{system($0)}'`,
		`gh api repos/o/r |& tee f`,
		`gh api repos/o/r | /tmp/jq .`,
		// Nothing sets a variable for the call or runs it by another name.
		`GH_HOST=example.com gh api repos/o/r`,
		`env GH_HOST=example.com gh api repos/o/r`,
		`/tmp/gh api repos/o/r`,
		`time gh api repos/o/r`,
		// A byte the shell drops or reads its own way.
		"gh api repos/o/r $'\\x00-XPOST'",
		"gh api repos/o/r\t-XPOST\x00",
		"gh api repos/o/r \\\n -XPOST",
		"gh api repos/o/r # x\n-XPOST",
		`gh api repos/o/r & gh api -XPOST repos/o/r/issues`,
		// One command on the line, and no redirect: a redirect's target was
		// read as the subcommand or as a filter, and an earlier command set
		// what the call runs with.
		`gh > api workflow run x.yml`,
		`gh > api release create v1`,
		`gh > api pr merge 7`,
		`gh api repos/o/r | > cat bash`,
		`gh api repos/o/r | >> tee sh`,
		`gh api repos/o/r > job.log`,
		`gh api repos/o/r | tee job.log`,
		`if true; then true; gh api repos/o/r; fi | bash`,
		`for x in 1; do gh api repos/o/r; done | bash`,
		`export GH_HOST=example.com; gh api repos/o/r`,
		`export PATH=/tmp/x && gh api repos/o/r`,
		`cd x && gh api repos/o/r`,
		`gh --version | head -1; gh api repos/o/r`,
		`gh api repos/o/r || echo none`,
		`cat body | gh api repos/o/r`,
		// Found by the review: watch gives its words to a shell again, and
		// a quote inside a word hid the path of a merge.
		`watch gh api "'-X'PUT" "repos/o/r/pulls/1/m'e'rge"`,
		`watch gh api "y; g'h' pr merge 5"`,
		`gh api 2>&1 -XPUT repos/o/r/pulls/1/mer"g"e`,
		`gh api repos/o/r | uniq - out.txt`,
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
