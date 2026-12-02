# Lifetimes and cleanup

## Lifetime defaults

**Settings → Lifetime defaults** applies to every host and takes effect without a restart.

| Setting | Default | Meaning |
|---|---|---|
| Idle timeout | 15m | How long a sandbox waits for the next message before it sleeps. `0s` sleeps right after each turn; `never` stays awake until someone puts it to sleep. |
| Longest sandbox life | 12h | A sandbox is replaced after this long, even while it works. The limit is written on the container itself, so it holds even if the host service restarts. |
| Longest turn | 2h | A turn that runs longer is stopped. Time spent waiting for an answer does not count. |
| Retention | 7d | How long a run's work state stays after its last turn. |
| Compact from | 200000 | Tokens in the agent's context. A sandbox about to sleep with more first has its agent compact the context, see below. `0` never. |
| Fresh session from | 400000 | Tokens in the agent's context after a turn. With more, the run goes on in a fresh session, see [Runs](../use/runs.md#when-the-context-fills-up). `0` never. |
| Wake a sleeping sandbox when its preview is opened | off | Opening a preview of a sleeping run wakes it and starts the servers it remembers, at most once a minute. See [Previews](previews.md#when-the-sandbox-sleeps). |

Durations are written like `30s`, `15m`, `12h`, `7d`. Each run can set its own idle timeout and retention, at the start through the API or later in its sandbox menu. An automated caller might start runs with idle timeout `0s`, so sandboxes sleep as soon as they finish but the work stays for follow-ups.

## Sleeping and waking

Sleeping removes the container and keeps the volumes: files, the agent's session and the run's diff baseline.

Before a sandbox sleeps with a large context, its agent compacts it: Factory sends `/compact` as a turn of its own and lets the sandbox sleep when it has ended. The agent's prompt cache is still warm at that point, so the compaction reads the context at the cache price, and the next message after the sleep starts from a short summary instead of paying for the whole context again. It happens only when the context holds at least **Compact from** tokens, only for agents that offer a compact command (Claude Code does), at most once between two messages, and not while the subscription refuses requests or warns that it soon will. The chat shows it, with the size before and after. The next message, or **Wake** in the sandbox menu, starts a new sandbox on them. Processes do not survive; the servers a run remembers start again with **Wake and start servers** in the preview, see [Workspace](../use/workspace.md#after-the-sandbox-slept). Files and changes stay readable while the run sleeps.

## Cleanup

Every minute, and on demand, each host compares its runs with what Docker has and tidies up, with a reason for everything it does:

- containers of runs that are gone, sandboxes that are not their run's current one, sandboxes past their longest life;
- volumes of runs whose retention has passed (the run becomes **expired**: its conversation stays readable, its work is gone; for a run in a repository, unpushed commits and uncommitted changes are kept first, see [Git and GitHub](../use/git.md#when-the-work-state-goes));
- volumes and containers that belong to no run.

Objects younger than two minutes are left alone, so cleanup never races a run being created. Cleanup only touches objects Factory labeled, and only its own host's.

**Settings → Cleanup** runs the cleanup by hand, first as a **preview** that lists what it would do and why. **Runs** lists all runs with their state and machine; tick several to put them to sleep or delete their work at once.

On the command line, `factory gc --dry-run` shows the same for the local machine; `--min-free-gb` additionally expires the oldest idle runs until enough disk is free.
