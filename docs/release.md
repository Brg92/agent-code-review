# Release

How a release of `agent-code-review` is built and published, written for the
developer. Section 1 records the two checks that decide how the `release` branch
is protected and installed; sections 2 to 6 are the workflow, the one-time setup,
the steps of a release, how to verify what it produced and what to do when a run
fails halfway.

The development agent never does any of the steps below: it does not create or
push a tag, run the workflow for real, or create a key, a secret, an environment
or a ruleset (see [AGENTS.md](../AGENTS.md), section 6).

## 1. Checks before the workflow (read 2026-11-29)

Read from the vendors' own documentation. The pages were fetched through a tool
that cuts long pages and summarises the rest, so each fact below says whether it
was read verbatim. None of the pages shows a "last updated" date.

### 1.1 Can a deploy key bypass a ruleset on `release`?

**Answer: the API says yes; the documentation does not confirm it for the web
interface, for personal repositories or for the free plan. It is not proven.**

- The REST endpoint that creates a repository ruleset lists the bypass actor types
  `Integration`, `OrganizationAdmin`, `RepositoryRole`, `Team`, `DeployKey` and
  `User`. For `DeployKey` the `actor_id` "should be null" (read verbatim). The
  `bypass_mode` values are `always`, `pull_request` and `exempt`; `pull_request` is
  "not applicable for the DeployKey actor type", so the bypass entry must use
  `always`.
  <https://docs.github.com/en/rest/repos/rules>
- The page that explains how to create a ruleset in the web interface lists the
  eligible bypass actors as repository admins, organisation owners, the maintain
  or write role (and custom roles based on it), teams, GitHub Apps and Dependabot.
  **It does not list deploy keys.**
  <https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository>
- Not documented anywhere I read: whether the interface can select a deploy key,
  whether a deploy key bypass applies to a user-owned repository, whether it needs
  a paid plan, and whether it covers the `update`, `deletion` and
  `non_fast_forward` rules. The rule descriptions say only that users "with bypass
  permission" may update or delete matching refs.
  <https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets>
- The deploy keys page says a key is read-only unless "Allow write access" is
  ticked, and recommends GitHub Apps over deploy keys.
  <https://docs.github.com/en/authentication/connecting-to-github-with-ssh/managing-deploy-keys>

What this means for the plan:

- The deploy key is the cheaper identity (one key, one environment secret). It is
  only worth building on once the developer has seen the ruleset accept it. The
  one-time setup must therefore start with that test: create the
  ruleset, add the key, and push a throwaway commit to a scratch branch covered by
  an identical ruleset before relying on it for `release`.
- If the ruleset refuses the deploy key, the identity that can be a bypass actor
  and is documented is a **GitHub App** (`Integration`, "Add bypass" modal,
  "Add Selected"). Its cost: create the App, install it on this repository only
  with the `contents: write` permission, store the App id and its private key as
  environment secrets, and mint a short-lived installation token in the publish job
  with a pinned `actions/create-github-app-token`. That replaces the deploy key,
  adds one third-party action and one secret more. The page does not document the
  steps to create an App under a personal account; that has to be checked at
  setup time.

### 1.2 Can the hosts add the marketplace at a ref other than the default branch?

| Host | Answer | Exact command |
|---|---|---|
| Claude Code | Yes | `claude plugin marketplace add <owner>/<repo>#release`, or in a session `/plugin marketplace add <owner>/<repo>#release`; for a plain git URL, `https://host/team/repo.git#release` |
| GitHub Copilot CLI | Yes | `copilot plugin marketplace add <owner>/<repo>#release` |
| GitHub Copilot in JetBrains IDEs | **Not documented** | none found |

- Claude Code: the plugin marketplace page says "Add `#ref` to pin a branch or
  tag" (read verbatim); the marketplace reference lists the GitHub input as
  `owner/repo`, `owner/repo@ref` or `owner/repo#ref`. No `--ref` flag exists in the
  pages read. A marketplace can also be declared in settings with a `ref`, for
  example `{"source": "github", "repo": "<owner>/<repo>", "ref": "release"}`; that
  JSON was built from the documented field names, not copied from an example.
  <https://code.claude.com/docs/en/plugin-marketplaces>,
  <https://code.claude.com/docs/en/plugins/marketplace-reference>,
  <https://code.claude.com/docs/en/discover-plugins>
- Copilot CLI: the reference lists `add SOURCE` as `owner/repo`, `owner/repo#ref`,
  a URL or a local path. It reads `.claude-plugin/marketplace.json`.
  <https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-plugin-reference>
- Copilot in JetBrains IDEs and Android Studio: the plugin pages name VS Code, the
  Copilot CLI, the Copilot app and the cloud agent. They give no setting or screen
  for adding a marketplace in a JetBrains IDE, so whether it takes a ref is
  unknown. This agrees with [plugin-formats.md](plugin-formats.md) section 4; the
  only evidence is that the legacy plugin was installed from a git repository in
  Android Studio. The pages for the IDE side were not all fetched, so "not
  documented" means "not found in the pages read".
  <https://docs.github.com/en/copilot/concepts/customizations/plugins>,
  <https://docs.github.com/en/copilot/reference/plugin-and-marketplace-reference>

What this means for the plan:

- Claude Code and the Copilot CLI work with the `release` branch as it is.
- For Android Studio the answer is "unknown", which the plan treats as "no": if the
  IDE can only add a repository at its default branch, `release` cannot be used
  there, and the fallback is the dedicated distribution repository whose default
  branch holds the generated tree. The workflow would then force-push to that
  repository instead of a branch of this one, with the same environment and
  identity. This is decided after the developer confirms or tests the IDE
  (milestone M6 verifies the host).

## 2. What a release is

A release of version `X.Y.Z` (or `X.Y.Z-beta.N`) is made by pushing the tag
`vX.Y.Z` from `main`. The workflow `.github/workflows/release.yml` runs on a pushed
tag `v*` and on nothing else; it is not a required check of `protect-main`.

**Job `build`** has no secret and `contents: read`:

1. the tag is `v` and a SemVer version without build metadata
   (`go run ./tools/releasetree -tag <tag>`); a version with a `-` part, such as
   `-beta.1`, is a pre-release;
2. the commit of the tag is reachable from `main`;
3. no GitHub Release exists for the tag (it never deletes one);
4. `tools/releasebuild` builds the six executables: `CGO_ENABLED=0`, `-trimpath`,
   `-buildvcs=false`, the version injected with `-ldflags`, every file dated
   1980-01-01 (linux, darwin and windows on amd64 and arm64);
5. `tools/releasetree` writes the release tree with the executables in
   `bin/<os>-<arch>/` next to the launchers, builds the seven archives and
   `SHA256SUMS`, and checks that the executables inside the archives are
   byte-identical to the ones in the tree;
6. the archives and the executables are uploaded as workflow artifacts (7 days).

**Job `publish`** needs `build`, runs in the environment `release` (it waits for
your approval) and has `contents: write`, `id-token: write` and
`attestations: write`, nothing else:

1. stops if a GitHub Release for the tag exists, before writing anything;
2. checks the downloaded archives against `SHA256SUMS`;
3. attests build provenance of the seven archives, `SHA256SUMS` and the six
   executables;
4. unpacks the plugin archive (the same bytes that were attested and that are in
   the Release), builds one orphan commit, `release: v<version>`, and
   force-pushes it to the target with the deploy key; it refuses to push unless
   exactly eight files have mode `100755` (both launchers and the six
   executables, which the plugin archive keeps, see below);
5. creates the GitHub Release for the tag, marked pre-release for `-beta.N`, with
   the seven archives and `SHA256SUMS`.

The Release is created **last** on purpose: it is the mark of a finished run. A run
that fails before it can be run again; a run that stopped after it cannot, which
is the rule "never write when a Release exists".

The workflow never touches `main` or a tag. Its only push goes to the **target**,
one workflow parameter, `RELEASE_TARGET`, written `<owner>/<repo>#<branch>`: a
constant of the workflow file, this repository and `release`. No repository
variable, input or setting changes it, so moving the force-push (for example to
the distribution repository of section 1.2) is a change of that line, and of the
guard, in a pull request with review and CI. The push step refuses a target that
is not of that form and a branch called `main`. The commit message is
`release: v<version>`, with nothing else. `internal/guards` fails if the trigger,
the permissions, the environment, the pins, the value of the target (also if it
comes from `vars.`, an input, the event, the `env` context or `GITHUB_ENV`), the
commit message or the single push to the target change.

### The seven archives

All are named with the version of the tag.

| Archive | Holds |
|---|---|
| `agent-code-review_<version>_<os>_<arch>.tar.gz` (linux, darwin) or `.zip` (windows), six of them | one folder with the executable, `packs/`, `schemas/`, `LICENSE` and `README.md`: the layout of [runtime-layout.md](runtime-layout.md) for a release archive |
| `agent-code-review-plugin_<version>.zip` | one folder with the whole release tree, which is also the content of the `release` branch |

`SHA256SUMS` lists the seven, one `<sha256>  <name>` line each, in name order.
Entries are in path order, owned by 0, dated 1980-01-01 and carry an explicit mode:
`0755` for the executables and both launchers (`agent-code-review` and
`agent-code-review.cmd`), `0644` for the rest. A test unpacks the plugin archive
with `unzip` and asks git for the modes: eight files at `100755`, nothing else. The same
sources and the same Go release give the same bytes; CI builds twice and
compares. The `go version` of a release is printed in the job summary.

## 3. One-time setup (by hand)

Do these once, before the first release. `<owner>/<repo>` is this repository.

### 3.1 Deploy key

1. Make a key pair with no passphrase, in a scratch folder:

   ```bash
   ssh-keygen -t ed25519 -N "" -C "agent-code-review release workflow" -f ./release-deploy-key
   ```

2. Repository **Settings → Deploy keys → Add deploy key**: title
   `release workflow`, paste the content of `release-deploy-key.pub`, tick
   **Allow write access**, add.

### 3.2 Environment `release`

1. **Settings → Environments → New environment**, name `release`.
2. Tick **Required reviewers** and add yourself. Leave **Prevent self-review**
   off: you push the tag and you approve the run.
3. **Deployment branches and tags → Selected branches and tags → Add deployment
   branch or tag rule**: type **Tag**, pattern `v*`.
4. **Environment secrets → Add secret**: name `RELEASE_DEPLOY_KEY`, value the whole
   content of the private file `release-deploy-key`, including the first and last
   line.
5. Delete the key files from your machine (`shred -u release-deploy-key
   release-deploy-key.pub`, or your system's secure delete).

### 3.3 Ruleset `protect-release`

**Settings → Rules → Rulesets → New ruleset → New branch ruleset**:

- name `protect-release`, enforcement **Active**;
- **Target branches → Add target → Include by pattern**: `release` (the branch of
  `RELEASE_TARGET`; if a pull request changes the target, change the pattern with
  it);
- rules: tick **Restrict deletions**, **Restrict updates** and **Block force
  pushes**; tick nothing else;
- **Bypass list**: only the release identity, the deploy key, with mode
  **Always allow**. Do not add repository admins, yourself or any role.

Section 1.1 says the documentation lists deploy keys for the API but not for the
web interface. If **Add bypass** does not offer the deploy key, create the ruleset
with an empty bypass list and then add the key through the API, with your own
`gh`; this body is the one of the documented `DeployKey` actor, not tested here:

```bash
gh api --method POST repos/<owner>/<repo>/rulesets --input - <<'JSON'
{
  "name": "protect-release",
  "target": "branch",
  "enforcement": "active",
  "conditions": {"ref_name": {"include": ["refs/heads/release"], "exclude": []}},
  "rules": [{"type": "deletion"}, {"type": "update"}, {"type": "non_fast_forward"}],
  "bypass_actors": [{"actor_type": "DeployKey", "actor_id": null, "bypass_mode": "always"}]
}
JSON
```

If the ruleset has already been created in the web interface, change it with
`PUT repos/<owner>/<repo>/rulesets/<id>` and the same body instead.

### 3.4 Prove the bypass before the first release

The documentation does not say that a deploy key bypass covers updates, force
pushes and deletions, so test it on a scratch branch, which costs nothing:

1. Add the pattern `release-bypass-test` to the ruleset's **Include by pattern**.
2. With the deploy key (`GIT_SSH_COMMAND="ssh -i ./release-deploy-key -o
   IdentitiesOnly=yes"`, kept in a scratch folder for this test; do not delete the
   key files until it is over), push a commit to `release-bypass-test`, then an
   unrelated orphan commit with `git push --force`: both must succeed.
3. Push another unrelated commit with your own account, also with `--force`: it
   must be **rejected** by the ruleset.
4. Delete the scratch branch with the deploy key (`git push --delete`), remove the
   pattern from the ruleset and delete the key files.

If step 2 is rejected or step 3 is accepted, stop: use a GitHub App instead
(section 1.1) and change the workflow's push step before releasing.

## 4. Cut a release

1. Pick the version: `X.Y.Z`, or `X.Y.Z-beta.N` for a pre-release. The first
   release is `0.9.0-beta.1`.
2. Be on the commit to release, with a green CI on `main`:

   ```bash
   git checkout main && git pull
   ```

3. Create and push the tag (the only push that starts the workflow):

   ```bash
   git tag -a v0.9.0-beta.1 -m "v0.9.0-beta.1"
   ```

   ```bash
   git push origin v0.9.0-beta.1
   ```

4. **Actions → Release**: the `build` job runs. When `publish` shows **Waiting**,
   open it, **Review deployments**, tick `release`, **Approve and deploy**.
5. Check the outcome:
   - the Release `v0.9.0-beta.1` has the seven archives and `SHA256SUMS`, and is
     marked **Pre-release** for a `-beta.N`;
   - `git ls-remote origin release` shows one new commit; `git log --oneline -1
     origin/release` is `release: v0.9.0-beta.1`;
   - on a clean configuration, `claude plugin marketplace add
     <owner>/<repo>#release` and `claude plugin install
     agent-code-review@agent-code-review` work and `agent-code-review version`
     prints the version.

## 5. Verify an archive (optional)

The product never needs `gh`; these steps are for whoever wants the proof.

```bash
sha256sum --check --ignore-missing SHA256SUMS
```

(macOS: `shasum -a 256 --check --ignore-missing SHA256SUMS`; Windows PowerShell:
`Get-FileHash <file> -Algorithm SHA256` and compare with the line of
`SHA256SUMS`.)

```bash
gh attestation verify agent-code-review_0.9.0-beta.1_linux_amd64.tar.gz --repo <owner>/<repo>
```

The same command verifies `SHA256SUMS` and any executable taken out of an archive;
the attestation names the workflow, the tag and the commit it was built from.

## 6. When a run fails halfway

| Where it stopped | What is written | What to do |
|---|---|---|
| `build`, any step | nothing | Read the error. If it is external (network, runner), **Re-run failed jobs**. If it is the code, fix it on `main` through a pull request, then move the tag: `git tag -d vX.Y.Z`, `git push --delete origin vX.Y.Z`, tag the new commit and push it. Only you touch tags |
| `publish`, before the push | the attestations, nothing else | **Re-run failed jobs** and approve again; the artifacts last 7 days, after that **Re-run all jobs** rebuilds them (same bytes for the same Go release) |
| `publish`, after the push, before the Release | `release` holds the new commit | **Re-run failed jobs**: the push replaces `release` with a new commit with the same tree, then the Release is created |
| after the Release exists | everything | Nothing to re-run: the workflow stops by design. If the Release is wrong, do not edit it; cut the next version. To redo the same version, delete the Release and the tag by hand first |
| "a GitHub Release already exists" | nothing | Expected on a second run of a finished release |

Never fix a failure by weakening a check, deleting a Release from the workflow or
pushing to `release` by hand. If the deploy key leaks, delete it in **Settings →
Deploy keys**, make a new one (section 3.1) and replace the environment secret.
