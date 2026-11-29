# Release

How a release of `agent-code-review` is built and published. This file grows with
the release workflow; the first section records the two checks that decide how the
`release` branch can be protected and installed.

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
