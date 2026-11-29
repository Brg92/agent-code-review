package guards

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const releaseWorkflow = ".github/workflows/release.yml"

// block returns the lines below the line "<indent spaces><key>:" that are
// indented deeper than it, comments and blank lines left out and each trimmed
// of its indentation. The workflows of this repository are plain block YAML,
// which is all this reads. ok is false when the key is not there.
func block(lines []string, indent int, key string) (body []string, ok bool) {
	head := strings.Repeat(" ", indent) + key + ":"
	for i, l := range lines {
		if strings.TrimRight(l, " ") != head && !strings.HasPrefix(l, head+" ") {
			continue
		}
		for _, next := range lines[i+1:] {
			trimmed := strings.TrimSpace(next)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if len(next)-len(strings.TrimLeft(next, " ")) <= indent {
				break
			}
			body = append(body, next)
		}
		return body, true
	}
	return nil, false
}

func trimmed(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, strings.TrimSpace(l))
	}
	return out
}

// keys returns the keys of the mapping whose lines are at exactly indent.
func keys(lines []string, indent int) []string {
	var out []string
	for _, l := range lines {
		if len(l)-len(strings.TrimLeft(l, " ")) == indent && strings.HasSuffix(strings.TrimSpace(l), ":") {
			out = append(out, strings.TrimSuffix(strings.TrimSpace(l), ":"))
		}
	}
	return out
}

const (
	// targetDefault is this repository and the branch release, a constant of
	// the file. Changing where the workflow force-pushes is a change of this
	// line and of this test, so it goes through a pull request with review and
	// CI, never through a repository setting (D275).
	targetDefault = "${{ github.repository }}#release"
	pushLine      = `git push "git@github.com:${repo}.git" "+HEAD:refs/heads/${branch}"`
	commitLine    = `git commit --quiet --message "release: v${VERSION}"`
)

// targetSteps are the lines of the push step that split and check the target.
var targetSteps = []string{
	`target="$RELEASE_TARGET"`,
	`repo="${target%%#*}"`,
	`branch="${target#*#}"`,
	`|| [ "$branch" = main ]; then`,
}

var pinned = regexp.MustCompile(`^\s*(?:-\s+)?uses:\s+\S+@[0-9a-f]{40}\s+#\s+v\d`)

// checkReleaseWorkflow returns every way the release workflow breaks the
// rules of docs/release.md: it runs only on a pushed tag, the build job has no
// secret and no write permission, the publish job has the three permissions it
// needs and the environment release, every action is pinned by SHA, and nothing
// pushes anywhere but the release branch or touches a tag or a Release it did
// not create.
func checkReleaseWorkflow(text string) []string {
	lines := strings.Split(text, "\n")
	var problems []string
	fail := func(format string, args ...any) {
		problems = append(problems, strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", " "))
	}

	if on, ok := block(lines, 0, "on"); !ok || !slices.Equal(trimmed(on), []string{"push:", "tags:", "- 'v*'"}) {
		fail("`on` must be exactly a push of tags v*, got %q", trimmed(on))
	}
	if perm, ok := block(lines, 0, "permissions"); !ok || !slices.Equal(trimmed(perm), []string{"contents: read"}) {
		fail("top-level permissions must be exactly contents: read, got %q", trimmed(perm))
	}

	jobs, ok := block(lines, 0, "jobs")
	if !ok || !slices.Equal(keys(jobs, 2), []string{"build", "publish"}) {
		fail("jobs must be exactly build and publish, got %q", keys(jobs, 2))
		return problems
	}
	build, _ := block(jobs, 2, "build")
	publish, _ := block(jobs, 2, "publish")

	if perm, ok := block(build, 4, "permissions"); !ok || !slices.Equal(trimmed(perm), []string{"contents: read"}) {
		fail("the build job must have exactly contents: read, got %q", trimmed(perm))
	}
	for _, l := range build {
		if strings.Contains(l, "secrets.") || strings.HasPrefix(strings.TrimSpace(l), "environment:") {
			fail("the build job must have no secret and no environment: %q", strings.TrimSpace(l))
		}
	}

	want := []string{"attestations: write", "contents: write", "id-token: write"}
	perm, _ := block(publish, 4, "permissions")
	got := trimmed(perm)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		fail("the publish job must have exactly %q, got %q", want, got)
	}
	if !slices.Contains(trimmed(publish), "environment: release") {
		fail("the publish job must run in the environment release")
	}
	if !slices.Contains(trimmed(publish), "needs: build") {
		fail("the publish job must need the build job")
	}

	pushes := 0
	for _, l := range lines {
		code := strings.TrimSpace(l)
		if strings.HasPrefix(code, "#") {
			continue
		}
		if strings.Contains(code, "uses:") && !pinned.MatchString(l) {
			fail("action not pinned by a full commit SHA with its tag in a comment: %q", code)
		}
		if strings.Contains(code, "git push") {
			pushes++
			if code != pushLine {
				fail("the only push is %s, got %q", pushLine, code)
			}
		}
		for _, banned := range []string{"git tag", "--tags", "--mirror", "--delete", "git branch", "gh release delete", "gh release edit", "gh api", "git rebase", "git merge ", "pull_request",
			// Nothing outside the file may reach the target: no repository
			// variable, input, event payload, earlier step or env context.
			"vars.", "inputs.", "github.event", "GITHUB_ENV", "${{ env.", "workflow_dispatch", "workflow_call"} {
			if strings.Contains(code, banned) {
				fail("%q is not allowed in the release workflow: %q", banned, code)
			}
		}
		if i := strings.Index(code, "gh release "); i >= 0 {
			if sub := strings.Fields(code[i:]); len(sub) < 3 || (sub[2] != "view" && sub[2] != "create") {
				fail("gh release may only view and create: %q", code)
			}
		}
		lower := strings.ToLower(code)
		for _, attribution := range []string{"co-authored-by", "generated with", "claude"} {
			if strings.Contains(lower, attribution) {
				fail("AI attribution %q in the workflow: %q", attribution, code)
			}
		}
	}
	if pushes != 1 {
		fail("the workflow must push exactly once, to the target; it pushes %d times", pushes)
	}
	if strings.Contains(strings.Join(build, "\n"), "git push") {
		fail("the build job must not push")
	}

	// The target is one parameter, defined once for the whole workflow.
	if env, ok := block(lines, 0, "env"); !ok || !slices.Equal(trimmed(env), []string{"RELEASE_TARGET: " + targetDefault}) {
		fail("the workflow env must be exactly RELEASE_TARGET: %s, got %q", targetDefault, trimmed(env))
	}
	definitions := 0
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "RELEASE_TARGET:") {
			definitions++
		}
	}
	if definitions != 1 {
		fail("RELEASE_TARGET must be defined once, it is defined %d times", definitions)
	}

	// The push step splits it, refuses what is not <owner>/<repo>#<branch> or
	// is main, and only then pushes, to what it split.
	script := strings.Join(trimmed(publish), "\n")
	last := -1
	for _, want := range targetSteps {
		i := strings.Index(script, want)
		if i < 0 || i < last {
			fail("the push step must contain, in this order, %q", want)
			break
		}
		last = i
	}
	if i, j := strings.Index(script, targetSteps[len(targetSteps)-1]), strings.Index(script, pushLine); i < 0 || j < i {
		fail("the push must come after the checks of the target")
	}
	if !slices.Contains(trimmed(publish), commitLine) {
		fail("the orphan commit must be made with exactly %q", commitLine)
	}
	return problems
}

func readReleaseWorkflow(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(releaseWorkflow)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReleaseWorkflowFollowsTheRules(t *testing.T) {
	if problems := checkReleaseWorkflow(readReleaseWorkflow(t)); len(problems) > 0 {
		t.Errorf("%s:\n- %s", releaseWorkflow, strings.Join(problems, "\n- "))
	}
}

// The check is only worth having if it fails on what it forbids.
func TestReleaseWorkflowCheckCatchesBreaches(t *testing.T) {
	text := readReleaseWorkflow(t)
	const sha = "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name    string
		mutate  func(string) string
		contain string
	}{
		{"runs on a branch", func(s string) string {
			return strings.Replace(s, "push:\n    tags:", "push:\n    branches: [main]\n    tags:", 1)
		}, "`on`"},
		{"runs on pull requests", func(s string) string { return strings.Replace(s, "on:\n", "on:\n  pull_request:\n", 1) }, "`on`"},
		{"any tag", func(s string) string { return strings.Replace(s, "- 'v*'", "- '*'", 1) }, "`on`"},
		{"wider top-level permissions", func(s string) string {
			return strings.Replace(s, "permissions:\n  contents: read", "permissions:\n  contents: write", 1)
		}, "top-level"},
		{"publish can write packages", func(s string) string {
			return strings.Replace(s, "attestations: write", "attestations: write\n      packages: write", 1)
		}, "publish job must have exactly"},
		{"publish loses id-token", func(s string) string { return strings.Replace(s, "id-token: write\n", "", 1) }, "publish job must have exactly"},
		{"no environment", func(s string) string { return strings.Replace(s, "environment: release", "environment: staging", 1) }, "environment release"},
		{"unpinned action", func(s string) string { return strings.Replace(s, "actions/checkout@", "actions/checkout@v4 # ", 1) }, "not pinned"},
		{"short sha", func(s string) string {
			return strings.Replace(s, "uses: actions/checkout@", "uses: actions/checkout@"+sha[:7]+" # v1\n      - uses: actions/checkout@", 1)
		}, "not pinned"},
		{"push to main", func(s string) string { return s + "      - run: git push origin HEAD:main\n" }, "the only push is"},
		{"push to another repository", func(s string) string {
			return strings.Replace(s, `"git@github.com:${repo}.git"`, `"git@github.com:other/repo.git"`, 1)
		}, "the only push is"},
		{"push to a fixed branch", func(s string) string {
			return strings.Replace(s, `"+HEAD:refs/heads/${branch}"`, `"+HEAD:refs/heads/release"`, 1)
		}, "the only push is"},
		{"target defaults to main", func(s string) string { return strings.Replace(s, "}}#release", "}}#main", 1) }, "RELEASE_TARGET"},
		{"target from a repository variable", func(s string) string {
			return strings.Replace(s, "${{ github.repository }}#release", "${{ vars.RELEASE_TARGET || format('{0}#release', github.repository) }}", 1)
		}, "vars."},
		{"target from a variable only", func(s string) string {
			return strings.Replace(s, "${{ github.repository }}#release", "${{ vars.RELEASE_TARGET }}", 1)
		}, "RELEASE_TARGET: ${{ github.repository }}#release"},
		{"target from an input", func(s string) string {
			return strings.Replace(s, "${{ github.repository }}#release", "${{ inputs.target }}", 1)
		}, "inputs."},
		{"target from the event", func(s string) string {
			return strings.Replace(s, "${{ github.repository }}#release", "${{ github.event.head_commit.message }}", 1)
		}, "github.event"},
		{"target from the env context", func(s string) string {
			return strings.Replace(s, "${{ github.repository }}#release", "${{ env.OTHER }}", 1)
		}, "${{ env."},
		{"target set by an earlier step", func(s string) string {
			return strings.Replace(s, "          set -euo pipefail\n          target=", "          set -euo pipefail\n          echo \"RELEASE_TARGET=x/y#z\" >> \"$GITHUB_ENV\"\n          target=", 1)
		}, "GITHUB_ENV"},
		{"step overrides the target", func(s string) string {
			return strings.Replace(s, "          DEPLOY_KEY: ${{ secrets.RELEASE_DEPLOY_KEY }}", "          DEPLOY_KEY: ${{ secrets.RELEASE_DEPLOY_KEY }}\n          RELEASE_TARGET: x/y#z", 1)
		}, "defined"},
		{"target defined twice", func(s string) string {
			return strings.Replace(s, "      TAG: ${{ github.ref_name }}", "      RELEASE_TARGET: other/repo#main\n      TAG: ${{ github.ref_name }}", 1)
		}, "defined"},
		{"target not split", func(s string) string { return strings.Replace(s, `repo="${target%%#*}"`, `repo="$RELEASE_TARGET"`, 1) }, "in this order"},
		{"main is not refused", func(s string) string { return strings.Replace(s, ` || [ "$branch" = main ]`, "", 1) }, "in this order"},
		{"commit message differs", func(s string) string {
			return strings.Replace(s, `--message "release: v${VERSION}"`, `--message "release ${VERSION}"`, 1)
		}, "orphan commit"},
		{"commit message with attribution", func(s string) string {
			return strings.Replace(s, `--message "release: v${VERSION}"`, `--message "release: v${VERSION}" --message "Co-Authored-By: x"`, 1)
		}, "attribution"},
		{"push tags", func(s string) string { return s + "      - run: git push --tags\n" }, "not allowed"},
		{"delete a release", func(s string) string { return s + "      - run: gh release delete v1\n" }, "gh release"},
		{"create a tag", func(s string) string { return s + "      - run: git tag v1\n" }, "git tag"},
		{"call the api", func(s string) string { return s + "      - run: gh api -X DELETE x\n" }, "gh api"},
		{"secret in the build job", func(s string) string {
			return strings.Replace(s, "  build:\n", "  build:\n    env:\n      K: ${{ secrets.RELEASE_DEPLOY_KEY }}\n", 1)
		}, "no secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mutated := tt.mutate(text)
			if mutated == text {
				t.Fatal("the mutation changed nothing")
			}
			problems := checkReleaseWorkflow(mutated)
			if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, tt.contain) }) {
				t.Errorf("problems = %q, want one that contains %q", problems, tt.contain)
			}
		})
	}
}
