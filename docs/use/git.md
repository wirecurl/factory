# Git and GitHub

A run can work in a GitHub repository. Its sandbox clones the repository, the agent works on a branch of its own, and at the end you open a pull request from that branch, from the run's page or through the API.

The GitHub token stays on the central server. The sandbox's Git talks to the host's gateway; the server adds the token on the way to GitHub, and only for the run's own repository. An agent that is talked into doing something else by what it reads cannot push to another repository, or to another branch, with it.

## Connecting GitHub

In **Settings → Git and GitHub**, paste a token. Factory asks GitHub who it belongs to before keeping it, and keeps it encrypted with the other credentials.

Use a **fine-grained personal access token** limited to the repositories runs may work in, with these repository permissions:

| Permission | Access | For |
|---|---|---|
| Contents | Read and write | cloning and pushing |
| Pull requests | Read and write | opening pull requests and following their state |
| Metadata | Read | always on |

A classic token with the `repo` scope works as well, but reaches all of your repositories.

Without a token, runs can still clone public repositories. They cannot push, and Factory cannot open pull requests.

## A token per run

A program that starts runs through the API can give each run a GitHub token of its own, such as an installation token of its GitHub App for the customer's organization. The run then uses it for all its GitHub access instead of the token in the settings, and the program renews it while the run goes on: installation tokens last an hour. The token stays on the server like the other, encrypted, and is forgotten with the run's work state. When it expires before a new one arrives, the run goes on working; only what needs GitHub waits, and the run's log says so. See [GitHub tokens per run](../reference/api.md#github-tokens-per-run).

On the same page:

- **Branch names**: what every run's branch starts with, `factory/` by default, followed by the run's id.
- **Commits are by**: the name and address on the run's commits. Empty means the token's GitHub account with its no-reply address, so commits show up as yours on GitHub. The agent cannot change it.
- **Agents may push to any branch**: off by default. Then a push that updates anything but the run's branch, such as `main` or a tag, is refused at the server.
- **Open pull requests ready for review**: off by default, so pull requests open as drafts.

## Starting a run in a repository

Click the repository button next to the profile in the box on the home page and pick a repository. The list holds the repositories the token may push to, the most recently pushed first. You can also type `owner/name`, for example a public repository without a token. Under **Start from** you can name another branch than the default. The choice is remembered for the next run.

Through the API, give `repo` and optionally `base`:

```json
POST /api/runs
{ "prompt": "Fix the rounding in the cart total", "repo": "acme/shop", "base": "main" }
```

When the first sandbox starts, it clones the repository into `/work` and checks out the run's branch. If cloning fails, for example because the repository is private and no token reaches it, the turn fails with Git's message. Later sandboxes of the same run find the clone on the work volume.

The agent is told about the repository in its instructions: which branch it is on, that it should commit as it goes, that `git push` publishes the branch, and that it should end with a summary of what it changed and how it checked it.

## The branch line

A run in a repository has a line under the tabs of its workspace, whatever the workspace shows:

- the branch, its base, how many commits it is ahead of the base, whether anything is uncommitted and whether the branch is on GitHub
- **Push**, and **Open pull request**

A click on the line opens the branch's own view:

- the commits on the branch; those not pushed yet are marked
- the uncommitted files, with **Commit all** and a message, or **Ask the agent to commit**, which sends the agent a message to commit and push with messages of its own

These steps run in the run's sandbox. If it is asleep, it wakes for them. While the agent is working on a turn, they wait, so that nothing is committed halfway.

## Pull requests

**Open pull request** pushes the branch, then opens a pull request from it against the base. The title defaults to the run's title. The description defaults to what the agent said at the end of its last turn, with a line saying which run and person it comes from and, if the run has a `source`, a link to the ticket. You can change both, and choose whether it is a draft.

If a pull request from the branch is open already, Factory takes it up instead of opening another one. The pull request shows in the run's header, in the sidebar and on its project's **Pull requests** tab. Its state (open, draft, merged, closed) is looked up on GitHub every now and then while the run's page is open. Further pushes to the branch update the pull request as usual.

## When the work state goes

The work state of a run is removed after its retention time, or when you delete the run. What was pushed stays on GitHub. What was not is kept first: unpushed commits as a Git bundle, uncommitted changes, new files too, as a patch. The run's log notes it, and the branch's view offers both for download. To get the work back in a clone of the repository:

```sh
git fetch <run>-work.bundle factory/<run>:factory/<run>
git checkout factory/<run>
git apply <run>-uncommitted.patch
```

If keeping the work fails, cleanup tries again at its next pass, for up to a day, before it removes the work state anyway. Under disk pressure it does not wait.

## What the agent can and cannot do

| | Run's repository | Other repositories |
|---|---|---|
| Fetch, clone | yes, with the token | public ones, without the token, if `github.com` is allowed in [Network](network.md) |
| Push to the run's branch | yes | no |
| Push to other branches or tags | only if allowed in the settings | no |
| GitHub API | no | no |

Every Git request is listed in **Settings → Network** with the kind `git`, the repository, and whether it was a fetch or a push.
