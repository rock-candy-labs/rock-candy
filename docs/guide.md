# Guide

Everything Rock Candy does, in detail. The [README](../README.md) has the installation and the first steps. In the interface, `?` lists every key of the screen; `rock-candy help` lists every command.

## First steps

1. Press `p` to register projects. A folder with several repositories inside registers them all, and a folder without git works too: see [Projects without git](#projects-without-git). Press `n` to create a workspace.
2. Open the workspace and press `p` to add projects, pressing enter on each one (or `r` there to register a new one straight into it), then `l` for documents and links. A workspace can also start without projects, as a place to write ideas down.
3. Press `/` on any list to search it. Enter opens the selected match. The mouse works too: a click selects, a click on the selected item opens it, and the wheel moves through lists and texts. Hold shift to select text in the terminal, or set `ROCK_CANDY_MOUSE=off`. Press `m` on a task, project, conversation or running agent to move it in its list with the arrows; enter keeps the place and esc puts it back. New ones come first, and the order is synced, except for running agents.
4. Open each project and build its knowledge base, then build the workspace's.
5. Press `n` in the workspace, or `c` on the home screen, to create a task. Add its projects with `p` and choose how to run it.

Press `a` on the home screen or in a workspace to start a named conversation, to ask questions and plan without a task. Conversations stay listed, on this machine, until you remove them with `d`; enter goes back to one while it is open and continues it after it closed, even after Rock Candy did. Claude Code takes the conversation's id from Rock Candy; for Codex, Rock Candy finds it in Codex's own records. Press `?` on any screen to see every key.

## Several agents at once

Agents open inside Rock Candy, each in a terminal of its own, so several stay open at once. Press `ctrl+]` in an agent to come back with it still running, or `ctrl+\` to switch to another: it lists the open agents, numbered, with the one used before selected, so `ctrl+\` then enter goes back and forth between two, and a number goes straight to one. `ctrl+\` works anywhere in Rock Candy too. The home screen lists the running agents, and tasks and workspaces show whether theirs is working or waiting. Opening it again brings back its screen and history. When an agent in the background stops working or closes, Rock Candy plays the system's sound (`afplay`, `pw-play`, `paplay` or `canberra-gtk-play`), or rings the terminal bell when there is none. `ROCK_CANDY_BELL=terminal` always rings the bell, and `ROCK_CANDY_BELL=off` stays silent. Agents close with Rock Candy, which asks before quitting. Linux and macOS only.

## Changing agents

When a subscription ends, or another agent suits the work better, take the conversation along: choose **Continue with another agent** in a task, or press `w` on a named conversation. `rock-candy task continue <workspace> <task> --agent codex` does the same for a task. Rock Candy reads the conversation from the first agent's records on this machine, so it works without a subscription, and even after that agent is uninstalled.

The new agent receives a text with what you both said, the files changed and the commands run, without their output. It checks the current state of the files, tells you where the work stopped and waits. The first conversation stays as it was, and you can still resume it. The text goes to the new agent's provider, including anything private you wrote in it.

Rock Candy also saves this text when an agent closes, since Claude Code deletes old conversations, by default after 30 days. It is `conversation.md` in the task's folder, or a file in `~/.rock-candy/conversations`. It is never synced or exported.

Rock Candy reads only Claude Code's records for now. It asks every other agent to keep short notes as it works, with decisions, progress and what is missing, in `handoff-<agent>.md` in the task's folder. Those notes are what the next agent receives, so they carry less than a whole conversation and depend on the agent writing them.

## Using any agent

Rock Candy knows how to open Claude Code, Codex, Grok Build (`grok`), OpenCode, Antigravity (`agy`) and Gemini CLI: install one and it shows up. Any other program that runs in a terminal works too. Press `b` on the home screen to add it, or run:

```sh
rock-candy agent add "My Agent" --command 'my-agent {prompt}' --resume 'my-agent --continue' --folders '--add-dir {dir}'
```

Only the name and the command are needed:

- **Command:** opens the agent. `{prompt}` is where the request goes. Without it, the request goes into the context, and the agent starts when you send the first message.
- **Resume:** continues the last conversation of the folder where it runs. Without it, tasks do not offer to resume with this agent.
- **Folders:** gives access to one more folder, and is repeated for each one. Without it, the agent may ask before it reads the projects outside a task.

No shell runs these commands, so variables and pipes do not work in them; point to a script for that. The list stays on this machine and is never synced.

Every agent receives the same context, in `AGENTS.md`. Named conversations go back to the agent's own conversation with Claude Code, Codex and Grok Build; the others start again from their notes. Trusting folders, listing the agent's own skills and analyzing an impact work only with Claude Code and Codex.

## Agents asking to trust each folder

Claude Code and Codex ask to trust each folder they open, and Rock Candy opens many: each repository and each new task. The home screen offers to stop this, or run `rock-candy trust on`. Rock Candy then adds its data folder and your projects to `permissions.additionalDirectories` in `~/.claude/settings.json` and marks each folder Claude opens or adds as trusted in `~/.claude.json`, as accepting the question would; it marks as trusted in `~/.codex/config.toml` each folder Codex opens in. Projects and tasks created later are added when an agent opens on them. Trusted folders run their own agent settings and hooks without asking, so leave it off for repositories you do not know. `rock-candy trust off`, or `g` on the home screen, removes only what Rock Candy added.

## Tasks

A task needs only a title. Describe it in your own words, point to a card or document, or both. Then choose what you expect from the agent this time:

- **Plan:** writes `plan.md` in the task's folder and changes no code. You can edit the plan before executing.
- **Plan and execute:** writes the plan and works on it.
- **Execute:** goes straight to work, following `plan.md` if it exists.
- **Just open:** has the same context and waits for you.
- **Resume the last conversation:** appears once the task was opened, and continues where you left off with the same agent, with the context brought up to date.
- **Continue with another agent:** takes the conversation to a different agent. See [Changing agents](#changing-agents).

Press `v` on any of them, or on the home and workspace screens, to see the command, the request and the full context before running. Your instructions still apply to all of them. Leaving the agent returns to Rock Candy, and you can open the task again at any time.

The home screen lists the open tasks of every workspace, the most recently active first, with their state read from git: new, planned, in progress (uncommitted changes), commits not pushed, or pushed. `rock-candy task recent` prints the same list. Projects and global tools have their own screens, so the home screen stays short.

Each project of a task gets a git worktree, except [those without git](#projects-without-git), on the branch `task/<name>`, created from the remote's main branch, so tasks never share a working folder. Ignored files such as `.env` do not come along; set a setup command in the project to copy them:

```sh
rock-candy project setup my-project 'cp "$ROCK_CANDY_SOURCE/.env" . && npm install'
```

Archiving removes clean worktrees only. Branches and unsaved changes stay. Press `h` in the workspace to reopen an archived task, or `d` on a task to delete it. Deleting refuses while there are unsaved changes.

If a task changes a project that another workspace uses, the task shows a possible impact. You choose to analyze it in the background with a read-only agent, signal it to the other workspace, or ignore it.

## Projects without git

To try something out before versioning it, register its folder as any other project. It shows as "not versioned", and Rock Candy offers to start git, which you can also do later, in the project or with `rock-candy project init <project>`. Starting git only creates the repository: you choose what goes in the first commit.

A task changes the project's folder directly, since there is nothing to make a worktree from. It has no branch, diff, impact check or setup command, and nothing can be undone with git. Several tasks on the project change the same files, so the task lists the others, and each agent is told about them. Archiving or deleting a task never touches the folder.

Once the project has git and a first commit, new tasks get worktrees. Those already open stay in the folder until you archive them; an archived one gets a worktree if you reopen it. A repository without commits works like a folder without git. When a project gets a remote, Rock Candy notices and saves its address on the next sync or export.

Without git there is no knowledge base, because a base records the commit it was built from. Documentation in the folder is still pointed to in every session. Without a remote, another machine or person cannot clone the project, and sync and export say so: copy the folder there and register it with the same name.

If the folder is inside a repository, Rock Candy asks whether to register the repository or only the folder. `rock-candy project add` takes the repository, and only the folder with `--folder`. A folder that contains Rock Candy's data, or is inside it, is refused.

## Instructions

Press `e` to write standards and the routine for the start, middle and end of a task, such as creating a card, opening the pull request and moving the card. Workspace instructions add to the global ones. The agent follows them with its own tools and MCP servers.

## Knowledge

Repositories often have their own documentation for agents. Rock Candy looks for `AGENTS.md`, `CLAUDE.md`, `docs` and `knowledge` in each one. Press `o` on the home screen to add names used across your company, or in a workspace to add names used only there, such as `handbook` or `*/knowledge`. The lists add up. What is found is pointed to in every session, and a knowledge base built for the project refers to it instead of repeating it. When that documentation is good, skip the project's base: the workspace's base can be built from the documentation alone.

A base is a short `index.md` plus small files by subject, with size limits that are checked when it is saved. Agents receive the workspace's index and open the rest only when needed. A base records the commit it was built from, shows when it is outdated and is updated from what changed. Press `f` in a project or workspace to fetch the remotes, since the status only knows what was already fetched.

When an agent finds that the code depends on a repository the workspace does not have, it suggests adding it, with where it saw the dependency. Approving clones and registers it if needed, and adds it to the workspace.

A conversation can also lead to a project that does not exist yet. The agent proposes a name and the reason, and nothing is created until you approve it, one at a time, in "Needs you" on the home screen. You can change the name, and you choose the folder to create it in every time: `Payments API` in `~/code` becomes `~/code/payments-api`, and you see that path before confirming. The new folder is empty and [without git](#projects-without-git), and joins the workspace; Rock Candy then offers to start git. A folder that already exists is used only if it is empty, and inside a repository only the new folder is registered. In the terminal, use `rock-candy inbox list` and `rock-candy inbox approve <id> --in <folder>`, with `--name` to change the name.

When you teach something, the agent suggests it as a learning. It waits on the home screen until you approve it for a project, a workspace or everything.

## Tools

A tool is a reusable routine, global or of one workspace:

- **script:** runs in the terminal and receives the parameters in order (`$1`, `$2`...)
- **prompt:** opens the agent on a routine
- **prompt + script:** the agent follows the routine and uses the script

A tool with a prompt is also a skill: each time an agent opens, Rock Candy writes it to `.claude/skills` and `.agents/skills` in the agent's folder, so Claude Code (`/name`) and Codex (`$name`) offer it by name. Edit it in Rock Candy; the written copies are replaced.

The home and workspace screens also list your agents' own skills, from `~/.claude/skills` and `~/.agents/skills`. Enter opens an agent with that screen's context already running the skill, asking first for arguments when the skill takes them. On the home screen, press `r` on a running agent to rename it, and `w` on a skill's to keep it as a conversation, without closing it: it joins the conversations of the workspace it runs in, or the global ones when it came from the home screen, since the agent continues a session only in the folder where it started.

Files are copied into the tool's folder. If a script needs other files, copy them there too. A script runs in that folder, not in a repository: take a repository's path as a parameter. Every parameter is required and arrives as one argument, spaces included; there are no defaults. With a prompt, the values go to the agent as `name: value` lines instead. Do not store credentials in tools; take their path as a parameter.

## Documents

Enter on a link opens it in the default browser (`open` on macOS, `xdg-open` on Linux). Press enter on a document, a knowledge base or a project's docs to read them inside Rock Candy: markdown is formatted, `/` searches the text and `n` goes to the next match, `o` opens the document's mermaid diagrams in the browser, which draws them (only the drawing library comes from the internet), and `e` opens the file in your editor: `ROCK_CANDY_EDITOR`, otherwise `VISUAL` or `EDITOR`, otherwise nano, vim or vi. A graphical editor needs to wait for the file to close, as in `ROCK_CANDY_EDITOR="code --wait"`. Folders open as lists, without going above the folder that was opened. An agent updating a base may rewrite your edits there, so teach rules as learnings instead.

Press `l` in a workspace and choose "A new document" to write one there, even before there is a project. Type a title: Rock Candy creates a Markdown file in the workspace's `docs` folder, with the title as its heading, and opens it in your editor. The file is named after the title, without accents or symbols, and gets a number when the name is taken, so nothing is replaced. Write as many as you want, in any format, and rename them or move them into subfolders of `docs` as you prefer. If the editor does not open, the document stays in the list.

`l` also adds a link, one file, or several at once. Several at once lists a folder: mark documents and repositories with space, or filter with `/` and press `a` to mark every match, move between folders with enter, then press `s`. Documents are added to the workspace and repositories become its projects. A document whose name is taken gets its folder's name in front, as in `sub-README.md`.

Files you add are copied to the workspace's `docs` folder, and the copy is refreshed from the original on sync and export, so edit the original while it exists. Any other file in that folder, including those written in Rock Candy or by an agent, shows up by itself.

## Opening folders in an editor

Press `i` to open a folder in a graphical editor: a project's repository, a workspace's `docs` folder, or a task's folder, with `plan.md` and its worktrees. The first time, Rock Candy asks which editor and remembers it. Press `I` on the same screens to choose another. The editor runs on its own, so Rock Candy does not wait for it and closing one leaves the other open.

Rock Candy finds Cursor, VS Code, Zed, Windsurf, VSCodium and Sublime Text by their commands, in the `PATH` and the usual folders, and on macOS by their apps too. For one it did not find, press enter on it and give its command, or press `n` to add any other. `{dir}` is where the folder goes, as in `my-editor --new-window {dir}`; without it, the folder goes at the end. No shell runs the command. In the list, `e` edits an editor you added and `d` removes it.

The choice stays on this machine and is never synced. It does not change the editor that opens files, which is still `ROCK_CANDY_EDITOR`, `VISUAL` or `EDITOR`. In a workspace, remember that a document copied from another place is replaced by its original on sync and export, so edit the original.

## Another machine

```sh
rock-candy sync init git@github.com:you/state.git     # first time
rock-candy sync                                       # sends, receives and clones what is missing
rock-candy sync clone git@github.com:you/state.git    # on the new machine
```

Use a **private** repository. Task folders, clones and this machine's paths are not sent. To leave out more, add rules in the `.gitignore` format to `~/.rock-candy/ignore`, which is synced too; what was sent before leaves the repository on the next sync and stays on the machine. `rock-candy sync status` shows what the next sync sends and ignores.

## Sharing a workspace

```sh
rock-candy workspace export my-product my-product.zip
rock-candy workspace import my-product.zip
```

The file has everything in that workspace and its projects' registrations and knowledge. Global content, project setup commands and hidden files are left out. Review it for sensitive data before sending, and review instructions and tools before using what you receive. The other person needs access to the repositories.

## Colors

`rock-candy theme` lists the themes (candy, the default, forest, mono and ocean) and the colors they set. `rock-candy theme ocean` chooses one, and `rock-candy theme accent "#7aa2f7"` changes one color of it, as a 256-color code or `#rrggbb`; add `light` or `dark` to change it only for that kind of terminal. Themes leave the logo as it is. The choice stays on this machine. `NO_COLOR` turns colors off.

A color on a state means it needs you, except the green of what is done. The mark and the word always say the same:

| Mark | Meaning |
|---|---|
| `○` `◐` `●` | knowledge not built, outdated, current |
| `»` | an agent is working |
| `?` | an agent waits for you |
| `!` | commits not pushed |
| `✓` | pushed, or an analysis is ready |

The colors `muted`, `waiting`, `warning`, `error` and `done` were `soft`, `yellow`, `orange`, `red` and `green` up to v0.1.0. The old names still work.

## Data

Everything is plain YAML and Markdown in `~/.rock-candy`, or in `$ROCK_CANDY_HOME`. When a later version changes the layout, an older one refuses to open or sync that data instead of damaging it, and asks to be updated: update Rock Candy on every machine that syncs. Temporary checkouts go to `/tmp/rock-candy`.
