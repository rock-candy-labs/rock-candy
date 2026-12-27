<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/lockup-dark.svg">
    <img alt="Rock Candy" src="docs/lockup-light.svg" width="420">
  </picture>
</h1>

[![Latest release](https://img.shields.io/github/v/release/rock-candy-labs/rock-candy?label=release&labelColor=1F1518&color=B80F3C)](https://github.com/rock-candy-labs/rock-candy/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-B80F3C?labelColor=1F1518)](LICENSE)
[![Runs on Linux and macOS](https://img.shields.io/badge/runs_on-Linux_%7C_macOS-B80F3C?labelColor=1F1518)](#install)
[![Works with any CLI agent](https://img.shields.io/badge/works_with-any_CLI_agent-B80F3C?labelColor=1F1518)](#any-agent)
[![Documentation](https://img.shields.io/badge/docs-rockcandy.dev-B80F3C?labelColor=1F1518)](https://www.rockcandy.dev/docs/)

**Your agents forget how your product works. Rock Candy remembers.**

Rock Candy is a terminal workbench for Claude Code, Codex and any other agent that runs in a terminal. It gives every agent the context of your whole product: its repositories, documents, rules and what you taught before. Run several at once, each task in its own worktrees.

![The home screen, with two agents running and the open tasks of two workspaces](docs/home.png)

- **Knowledge that lasts.** Short knowledge bases for each project, and for how the projects relate. They show when the code moved on, and what you teach an agent is kept once you approve it.
- **The whole product, not one repository.** A workspace groups the repositories, documents, instructions and tools of a product. Each task gets a worktree and a branch in every project it touches, and shows when it may affect another workspace.
- **Several agents, one terminal.** They keep running while you do something else. `ctrl+]` leaves an agent open and `ctrl+\` switches to another. A sound tells you when one stops.
- **Any agent.** Use the ones you already pay for, and take the work to another when you want: what your product knows stays with you.
- **Your data in plain files.** YAML and Markdown in `~/.rock-candy`, with optional sync through your own private git repository. No server, no account and no telemetry.

## Install

It runs on Linux and macOS, and needs git and an agent, such as [Claude Code](https://claude.com/claude-code) or [Codex](https://github.com/openai/codex). See [the others](docs/guide.md#using-any-agent).

```sh
curl -fsSL https://raw.githubusercontent.com/rock-candy-labs/rock-candy/main/scripts/install.sh | sh
```

It checks the download and installs it in `~/.local/bin`. Run it again to update. With Go, `go install github.com/rock-candy-labs/rock-candy@latest` works too, and the [releases](https://github.com/rock-candy-labs/rock-candy/releases) have the files.

## First task

Run `rock-candy`, then:

1. Press `p` to register a repository, or a folder full of them.
2. Press `n` to create a workspace, open it, and press `p` to add the projects.
3. Press `n` to create a task, add its projects with `p`, and choose what the agent does: plan, execute or both.

Press `?` on any screen to see its keys. To look around with fictional data first, clone this repository and run `scripts/demo.sh` (it needs Go).

## Any agent

Claude Code, Codex, Grok Build, OpenCode, Antigravity and Gemini CLI show up once they are installed. Press `b` on the home screen to add any other program that runs in a terminal, or run:

```sh
rock-candy agent add "My Agent" --command 'my-agent {prompt}'
```

All of them receive the same context. When a subscription ends, or another agent suits the work better, choose **Continue with another agent** in a task, or press `w` on a conversation. From Claude Code, the conversation goes along, even after it is uninstalled. The others are asked to keep notes as they work, and the notes go along.

Some features work only with Claude Code and Codex: the guide says [which ones](docs/guide.md#using-any-agent), and what [changing agents](docs/guide.md#changing-agents) takes along.

![A workspace, with its projects, knowledge, documents, tools, conversations and tasks](docs/workspace.png)

## What it changes on your machine

- Its data lives in `~/.rock-candy`, and temporary checkouts in `/tmp/rock-candy`.
- Tasks add worktrees and `task/<name>` branches to your repositories. Archiving a task keeps the branches and unsaved changes.
- It changes Claude Code's and Codex's settings only if you accept its offer to stop the "do you trust this folder?" questions. `rock-candy trust off` undoes it.
- Agents run with your own accounts, settings and permissions. Taking a conversation to another agent sends its text to that agent's provider.

## More

The [guide](docs/guide.md) covers agents, tasks, instructions, knowledge, tools and skills, documents, sync, sharing a workspace and colors.

Rock Candy is new, and may change between versions. When you [report a problem](https://github.com/rock-candy-labs/rock-candy/issues), include the output of `rock-candy version`.

## Code

- `internal/store`: the data, git and sync
- `internal/launch`: the context and commands for agents, scripts and the editor
- `internal/session`: the terminals the agents run in
- `internal/tui/engine.go`: drawing, navigation and forms, the same for every screen
- `internal/tui/*.go`: what each screen shows and does

`go test ./...` runs the tests; they use fake agents and leave your settings alone. Pushing a tag such as `v0.1.0` tests, builds and publishes a release.

## License

[MIT](LICENSE). The Rock Candy name and logo are not covered by it.
