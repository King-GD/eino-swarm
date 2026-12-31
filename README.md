# FOFA One

The desktop and web apps use the FOFA One name and artwork. The command-line executable is `zwai`.

[Live calls](docs/USAGE.md#live-calls) let you speak with an authorized model
and optionally show your camera and screen from the desktop or phone.

A desktop co-working app for a **swarm of agents**: you describe a task, a manager
agent plans it, spawns sub-agents in parallel, steers them mid-flight, and reports
back — while you watch every agent, every tool call and every file it produced.

One Go binary. The native window, the browser and the terminal are clients of the
same engine, so uploads, downloads and the live event stream have one implementation.

Choose **New conversation** to start a draft. The desktop and web apps add
it to the sidebar when you send your first message. Use a row’s **More → Pin**
to keep a conversation at the top of **Conversations** or **Projects**.

**Work records** updates the current task's graph and ordered to-dos as
agents record findings and outcomes. Select text in a saved message and choose **Update work records** to
use it as the source for a relationship. A project task can merge its
findings into the project graph. See
[Work graph](docs/GRAPH.md).
Paste or drop an image to send its original bytes with your message to the conversation model.
With an authorized gateway image model, ask chat for separate images in one
message or type `/image` followed by a description for a single image.
Attach up to eight images and enter `/ocr` to copy their text in order.
Add an instruction after the command to have the conversation model work
with the extracted text. You can ask follow-up questions about the saved
text. Only the OCR model receives the images.
Open or save each finished image from the conversation.
In the desktop and Web transcript, scroll up for earlier messages and open
older work folds to read their details. See [Using zwai](docs/USAGE.md).

```
┌───────────────┬─────────────────────────────────┬──────────────────┐
│ Conversations │  Transcript                     │ Agents / Files   │
│               │  ┌───────────────────────────┐  │ /Trace           │
│ ● Working     │  │ thought for 4s            │  │                  │
│   Yesterday   │  │ tool  read notes.md       │  │ researcher  done │
│   Earlier     │  │ Started 2 sub-agents      │  │ writer    active │
│               │  └───────────────────────────┘  │                  │
│ ⚙ settings    │     [ ask anything…     ➤ ]   │ output.md   4 KB │
└───────────────┴─────────────────────────────────┴──────────────────┘
```

## Quick start

Requirements: Go 1.26+ and Node.js when a checkout UI bundle is missing or stale
(`npm install --include=dev` uses the public registry). The desktop window uses
[Wails 3](https://wails.io) and needs a C toolchain (macOS: Xcode Command Line
Tools; Linux: `webkit2gtk` dev packages).

```bash
git clone https://github.com/LubyRuffy/eino-swarm
cd eino-swarm

# first run builds frontend/dist (needs Node), then opens the native window
go run ./cmd/zwai desktop
# macOS may ask to allow local network (LAN model endpoints). Allow it.

# or the same app in your browser
go run ./cmd/zwai web

# Windows amd64 and arm64 zips. Extract and double-click zwai.exe. See docs/CLI.md.
make windows-release VERSION=x.y.z

# Linux amd64 + arm64 Web/CLI archives (no native window)
make linux-release VERSION=x.y.z
# Optional single architecture: LINUX_ARCHES=amd64
```

First launch writes `~/.zwai-swarm/config.yaml`. Until a model can answer, the
welcome dialog offers **Sign in to the official server** or **Use my own model
service**. Either answer is remembered. Signed-in models stay a temporary list
and are not written into `config.yaml`. Any OpenAI-compatible endpoint works,
including a local one; the API key may be empty when the endpoint does not
need one.

```bash
export OPENAI_BASE_URL=https://your-endpoint/v1
export OPENAI_API_KEY=sk-...
export OPENAI_MODEL=your-model
go run ./cmd/zwai desktop
```

`OPENAI_*` only fills blank fields on first run. Settings, themes, search and
the rest of the keys are in [docs/CONFIG.md](docs/CONFIG.md). Configure optional AI
actions from **Settings → Models**, including automatic naming, the work graph,
translation and voice. Open **Optional AI features → Read aloud** to set the
Chinese and English voices, then select text and click **Read aloud** to try them.

### Linux installation without a build toolchain

Download the `zwai-<version>-linux-amd64.tar.gz` (x86_64) or
`zwai-<version>-linux-arm64.tar.gz` archive from [GitHub Releases](https://github.com/LubyRuffy/eino-swarm/releases).
Choose a release containing the matching asset; older releases may contain only
one platform. Extract it and run `./zwai web --no-open`. The archive includes the
Web UI and needs neither Go nor Node on the target. The printed URL is local;
remote access still requires the existing authenticated server configuration.
See [Linux packaging and acceptance](docs/RELEASE.md#linux-amd64arm64-webcli-packages).

On Mac and Windows desktop, select **Check for updates → Update and restart**
to install a compatible release in the app. See the [update guide](docs/USAGE.md#updates).

To update zwai from a paired phone, run a compatible release of `zwai.app`
on Mac or extract and run `zwai.exe` in a writable folder on Windows.
Select that computer on your phone, choose **Menu → Check this host for
updates**, then [review the version and confirm](mobile/README.md#paired-host-updates).
The phone reconnects after zwai restarts on the computer.

For unattended Linux updates, [set up the boot service once](docs/RELEASE.md#unattended-linux-host-updates).
Then choose **Check this host for updates** from the paired phone's menu.
The host stages the package for its architecture and keeps the previous data
and executable available until the initiating phone verifies the trial.

### Try it without a model

```bash
go run ./cmd/zwai web --mock
```

`--mock` runs a scripted offline provider: two sub-agents, tool calls, and one
written file. No network and no API key. The end-to-end tests use the same
provider.

### Phone

Official phone apps sign in to the default Gateway, then connect to an online
PC on the same account. Scanning a QR code, pasting a pairing link and using
your own model service are under **Other ways**. The phone guide is
[mobile/README.md](mobile/README.md).

## Using it

You do not have to ask for sub-agents. The manager delegates when that saves
time or improves quality, and it checks the workers' evidence before reporting
completion. One conversation has one turn. Enter while a turn is running queues
a follow-up; ⌘Enter steers the current turn. **Stop** cancels it.

> Go through the three files I just uploaded, pull out every deadline, and leave me
> a single summary.md with one table.

What you get is a plan, workers in the Agents tab, a workspace in the Files tab,
and a Trace tab with the turn id (`zwai trace <id>`). `/goal` keeps pursuing a
standing objective. Expand the checklist to see the evidence, counts and
remaining work. `/goal --verify "<command>" <objective>` adds a visible
completion check. `/plan` explores and writes a plan before changing files.
Use **Edit project** to review proposed instructions or restore a previous version.
Composer, schedule, projects and memory are in [Using zwai](docs/USAGE.md). Use **Distill** in a project’s Memory panel to update notes and Skills in one run. Open **Note activity** in the same panel to sort notes by date or use.

To send just the final answer, open **Export & share** from the conversation
header or its sidebar menu. Choose **Clear all**, check the answer and uncheck
**Include title**. Save a local PDF or Markdown file, or choose **Share link**
to review the snapshot before creating an expiring link. Anyone with the
link can read it. See [Export and share](docs/USAGE.md#export-and-share).

Keep longer facts under **Memory → Long-term knowledge**. With project memory
enabled, zwai sends matching paragraphs to the conversation model by default.
If graph tools are on, it can also include supported findings from the project
graph. **Settings → Memory** has one switch for memory. To keep memory on
but skip these selections, open **Advanced settings** and turn off
**Relevant project context**.
Give a section in Long-term knowledge a Markdown heading. Ask the agent to
check that topic, including its exceptions. It can read the whole section
and look up the current version of a previously reviewed note.

## Common commands

```bash
zwai                        # same as zwai desktop
zwai web --addr :9000       # serve on another port
zwai web --no-open          # do not open a browser
zwai tui --task "..."       # one task, then this process can exit
zwai trace tn_ab12 --full   # replay one turn
zwai backup --output ~/zwai.zwai-backup
zwai --data-dir /tmp/demo  # a separate data directory
```

Every flag is in [docs/CLI.md](docs/CLI.md). Desktop, web and the terminal share
one engine per data directory. Closing a window does not stop a running turn.

## Where things live

```
~/.zwai-swarm/            $ZWAI_HOME overrides this
├── config.yaml           settings (0600; the API key is in here)
├── data-generation       how many restores have committed; not part of a backup
├── engine.lock           one engine process for this directory
├── engine.json           pid and URL of that process
├── zwai.db               conversations, transcripts, event timeline, model calls
├── remote/               Host Token and device identity; not in yaml
├── workspaces/<thread>/  standalone task files
├── library/skills/       procedures recorded from conversations in no project
└── projects/<project>/   managed working directory and memory
```

New project conversations have their own `.zwai-tasks/<thread>/` under the
project workdir. Open **Files** to see deliverables first, or switch to
**Project folder** for shared files. Open a DuckDB file and select a table
to browse its rows and column types. See [Files and the workspace](docs/USAGE.md#files-and-the-workspace).
The desktop and web project editor saves only the settings you change.

Settings → Backup and `zwai backup` / `zwai restore` write a `.zwai-backup`
file. The page shows progress and reports how many symbolic links and special
files it skipped. See [large backups and compatibility](docs/USAGE.md#backups).
If a conversation is still running, you can cancel or leave it out of this file
(`zwai backup --skip-active`). Restore waits until nothing is running.
Use these commands while the app is running. Copying the directory still works
when the engine is stopped.

Deleting a conversation deletes its workspace when zwai created it. A
conversation in a project shares that project's directory, which may be your
own repository, so those files are left alone. Nothing is sent anywhere except
to the model endpoint you configured — and to whatever the agents fetch when
you ask them to search the web.

## Full access, deliberately

Agents run with the same rights you have: `exec` runs arbitrary commands, and an
absolute path or a `..` reaches outside the workspace. The workspace is where
relative paths resolve, **not** a sandbox, which is why the UI says "Full access".
Run it on tasks and machines where that is acceptable. There is no approval flow.

## Documentation

| document | for |
|---|---|
| [docs/USAGE.md](docs/USAGE.md) | using the app: composer, turns, goals, projects, memory |
| [docs/WORKBENCH_UI.md](docs/WORKBENCH_UI.md) | PC/Web workbench component spec: sizes, states, palette scope and style hooks |
| [mobile/README.md](mobile/README.md) | the iOS and Android apps |
| [docs/CLI.md](docs/CLI.md) | every subcommand and flag |
| [docs/CONFIG.md](docs/CONFIG.md) | every configuration key |
| [docs/API.md](docs/API.md) | the HTTP/SSE API both front ends use |
| [ARCHITECTURE.md](ARCHITECTURE.md) | modules, and how a turn flows through them |
| [docs/DATA_MODEL.md](docs/DATA_MODEL.md) | the SQLite schema |
| [docs/FEATURES.md](docs/FEATURES.md) | the capability map |
| [docs/CONTRACTS.md](docs/CONTRACTS.md) | behavior boundaries |
| [docs/TESTING.md](docs/TESTING.md) | how to run and extend the tests |
| [docs/LIBRARY.md](docs/LIBRARY.md) | the swarm library on its own, for your code |
| [docs/RELEASE.md](docs/RELEASE.md) | issue closure and publishing a batch |
| [docs/GRAPH.md](docs/GRAPH.md) | the work graph and Work records panel |
| [AGENTS.md](AGENTS.md) | rules for anyone (human or AI) changing this repo |
| [CHANGELOG.md](CHANGELOG.md) | what changed |

## Development

```bash
make test        # go test -race -cover ./... + front-end unit tests
make e2e         # Playwright, on the offline provider
make model-check # TLC: lifecycle, event stream, scheduling authorization and consent timeline
make frontend    # rebuild frontend/dist if the TypeScript sources changed
make build       # ./bin/zwai
```

The front end is React + TypeScript + Tailwind + shadcn/ui under `frontend/`.
`frontend/dist` is a build artefact; `go run ./cmd/zwai desktop` (and `web`)
rebuild it when the sources changed. `make build` generates first so the
embed inside the binary is current.

Rules for changing this code are in [AGENTS.md](AGENTS.md). How to run and
extend tests, including native desktop cases, is in [docs/TESTING.md](docs/TESTING.md).
