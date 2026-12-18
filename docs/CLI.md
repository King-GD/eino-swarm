# Command line

```
zwai [desktop] [--data-dir DIR] [--mock]
zwai web  [--addr HOST:PORT] [--no-open] [--data-dir DIR] [--mock]
zwai engine [--addr HOST:PORT] [--data-dir DIR] [--mock]
zwai host-supervise --data-dir DIR --addr HOST:PORT --unit NAME.service
zwai tui  [--task "..."] [--goal "..."] [--plan "..."] [--model NAME] [--reasoning LEVEL] [--workspace DIR] [--data-dir DIR] [--mock]
zwai trace <turn-id|conversation-id> [--full] [--data-dir DIR]
zwai config [path|init|show] [--data-dir DIR]
zwai backup --output FILE [--project ID] [--omit-secrets] [--skip-active] [--skip-unreadable] [--data-dir DIR]
zwai restore FILE [--replace | --replace-project] [--data-dir DIR]
zwai version | help
```

`version` also answers to `-v` and `--version`, `help` to `-h` and `--help`.

Run it from a checkout with `go run ./cmd/zwai <subcommand>`, or build once with
`make build` and use `./bin/zwai`. From a checkout, `desktop` and `web` rebuild
`frontend/dist` when the TypeScript sources changed (needs Node on the first
run, or after a UI edit). A copied binary with no checkout serves the bundle
embedded at `go build` time.

Three conveniences worth knowing:

- **No subcommand means `desktop`**, so a launcher entry needs no arguments —
  and a flag on its own counts as no subcommand, so `zwai --mock` and
  `zwai --data-dir /tmp/demo` open the app too.
- **Flags may come after the positional argument.** `zwai trace tn_ab12 --full`
  works, even though Go's flag package normally stops at the first non-flag word.
- **Exit codes**: `0` success, `1` the command failed, `2` you typed it wrong.

## Common flags

| flag | applies to | meaning |
|---|---|---|
| `--data-dir DIR` | all | use another data directory instead of `$ZWAI_HOME` / `~/.zwai-swarm`. Config, database and workspaces all live there, so this gives you a completely separate instance. |
| `--mock` | `desktop`, `web`, `tui` | run on the scripted offline provider: no network, no API key. Spawns two sub-agents, calls tools, writes a file. Use it to try the UI, to reproduce a UI bug, or in tests. |

## `zwai desktop`

Opens the app in a native window (Wails 3). The window loads the data
directory's engine on a **random loopback port** — a fixed port would collide
with whatever else you run, and the window is told the URL anyway
(`?shell=desktop`, so the traffic lights belong to this window). Closing the
window disconnects it. It does not stop the engine, and it does not mark a
turn `cancelled`. The engine exits on its own after a few seconds once no
shell is connected, the phone hub is down, and nothing is running. A turn
that is still going keeps the process up. A user **Stop** is the only path
that records `cancelled`. If the engine process is killed, the next shell
takes the lock and resumes orphaned turns.

From a checkout, the launcher prepares the current frontend before engine
discovery or replacement, while the old engine continues serving. A build
failure or cancellation returns before handoff or a new engine launch. Package
installation/build time precedes the replacement budget; preparation does not
guarantee that the later process cannot encounter another startup failure.

After preparation, a cold start waits up to **two minutes** for the local engine, printing startup
progress every **10s**. Waiting for another process that already holds the
directory lock uses the same readiness limit and checks its published build
before attaching. Phone-hub registration runs in the background; a slow hub
does not block the local window. Local initialization/restoration phases log
`phase` and `duration_ms` in `engine.log`: `database_ready`,
`local_handlers_ready`, then `unfinished_runs_restored`. The listener is published
with `startup=restoring` before recovery; the window can attach and show progress.
The scheduler starts only after recovery. Slow recovery does not consume the
30-second handoff/listen target.

If this launcher's child has published its lease but a metadata probe is
temporarily unanswered, startup keeps waiting within the same total deadline.
The published PID identifies the child; attaching still requires a successful
metadata check. An unreachable competing holder or a mock-mode mismatch remains
an immediate error, and the competing process is preserved.

If this launch fails, the error retains its child's exit status and only log
output appended during this attempt. Historical model errors are not used as
its cause. Explicit cancellation stops and reaps this launcher's child; ordinary cold-start
timeout also does. After handoff ACK and stopping the old engine, the launcher
continues waiting beyond that handoff deadline. If the replacement is still alive
after the cold wait, it reports a pending startup with the child's PID, log path
and `lease ownership unconfirmed`, leaving that child running even if it has
not attempted to acquire the lock yet. This error does not identify the current
lease holder or establish readiness. A child losing its single acquisition
attempt exits and is reaped; a competing holder remains untouched. Cancellation
during a metadata probe remains authoritative over a late success or failure.

Opening a **different build** (another version, or a replacement executable)
automatically hands off and replaces the old engine, with a **30s handoff/listen target**
starting after frontend preparation and covering handoff, old-process exit and
the new listener. No terminal answer
is required. Up to 20s is reserved for saving progress and workers' best-effort
summaries; the remaining time targets process exit and the new listener. Recovery runs
after publishing the listener and does not consume that target. Once the old
engine has acknowledged handoff and is being stopped, deadline expiry cannot
kill the sole replacement. The new engine
continues unfinished tasks under the original turn and worker IDs. Finished
workers stay finished; human questions and iteration-cap pauses still wait
for the human.

The launcher prints handoff/restart progress. A capable engine must acknowledge
its durable checkpoints; storage failures stop replacement and report a
retryable error. Once handoff has frozen execution, failure retains that freeze
and the captured checkpoints; it does not resume unknown external operations.
While storage remains readable, history, Trace and restart status remain
available. Repairing storage permits retrying the same restart request; new work
continues to receive `409 restarting`. An older engine without handoff support gets a bounded quiet
wait followed by automatic stop and event-based recovery. This compatibility
path cannot recover unread in-memory worker messages that the old code never
saved. A tool stopped with an unconfirmed outcome requires checking its actual
effects before repeating it. Provider outages or a failed new-process startup
are reported; a 30s budget is not a promise that a model will finish its task.

A second `zwai desktop` on the same data directory opens another window on
the same engine. Both can type. The app menu (the `…` at the bottom of the icon rail) names the connected shells when more than one is attached.

A checkout with a missing or stale `frontend/dist` prepares it before the
window opens. It checks declared direct dependencies, development dependencies
and their local executable entries; a missing/partial install triggers
`npm install --include=dev` against `registry.npmjs.org` (the project `.npmrc`).
The install is checked again before `npm run build` and the new source stamp.
Preparation serializes across processes using the same checkout; Ctrl-C can
cancel installation, building or waiting for another build. A current bundle
and an installed binary's embed keep working without new Node requirements.

A loopback engine can show a file in the platform file manager and open
http(s) links in the system browser. A non-loopback bind cannot; the UI
hides those controls. On macOS the hidden title bar
drags like a native window; double-click zooms or restores it. The traffic
lights are centred in that bar next to the sidebar toggle. Full-page
Settings keeps the same empty strip so **Back to app** is not under the
lights. The Dock (and the
Windows / Linux taskbar) uses the embedded app icon even under `go run`: a
naked binary has no `.app` bundle, so the PNG has to be set at runtime, inset
to Apple's 824/1024 icon grid, and the corners rounded here — macOS will not
apply its squircle or content margin to a loose executable.
On macOS, `desktop` copies itself into
`~/Library/Caches/zwai/bundles/<executable-sha256>/FOFA One.app` and
re-execs before opening the window. Sequoia+ Local Network privacy keys off a
bundle id; a `go run` binary is `a.out` with no Info.plist, so listing models
on a LAN endpoint fails with `no route to host` while Terminal `curl` works.
The first launch may prompt to allow local network access.

The executable-hash cache is immutable: preparation verifies a complete bundle
under a per-hash lock, then reuses it without overwriting or signing a running
binary. Different source executables get different bundles.

On macOS the native shell checks renderer liveness every five seconds using a
double `requestAnimationFrame` challenge and a native `WKWebView` snapshot.
The same image must carry the current challenge in a low-contrast top edge
and show contrast in the body before the shell can renew health or accept
a successor. When available, a separate
window sample checks for a blank body. A single frozen content layer can
escape detection if the edge continues to update.
After its 30-second startup grace, a 20-second health failure triggers one page
reload and a 15-second wait, then an owned shell replacement with a 30-second
deadline. At most two replacements are allowed until five continuous healthy,
active minutes reset the budget. When a successor fails to take over, the
original window waits at least two seconds and needs a new failed foreground
paint probe before replacing again. Its 20-second health interval starts when
that probe is dispatched, rather than when its timer tick was queued. Inactivity, minimization and sleep pause
health decisions and reset that continuous-health timer. Exhaustion shows a
native error. The original engine and its task identities remain in place.

Conversation/project selection is reported independently of that five-second
paint check. Reload preserves its recovery scope in the native URL; initial
Home state cannot overwrite a still-pending target. The matching selection needs
a fresh liveness and snapshot check and does not extend the deadlines above. This
internal bridge adds no CLI command or option (`C-034`, Issue #110).

Recovery uses the internal `desktop-attach` entry through inherited private
pipes, an immutable private app copy and the original engine lease. It is not a
user command: ordinary arguments or missing pipes fail explicitly, without
starting an engine or falling back to `desktop`. The old shell exits only after
the successor paints and completes the ownership handshake. After sending the
private handoff, the original shell coordinates one focus request for that
successor only while it still owns the foreground. Switching apps,
hiding/minimizing or cancellation prevents it.
That request is not pixel readiness and grants no extra time. Normal Quit and
application updates do not trigger watchdog resurrection. See
[recovery diagnostics](API.md#desktop-recovery-diagnostics) and
[native acceptance](TESTING.md#desktop-renderer-resilience-f-115--c-034).

Focus logs retain bounded native guard and activation results. Preserve
these alongside the journal; a successful request does not prove window focus.

Native QA retains each helper's complete byte streams, process identity and timing
in its private `native-actions/<id>/receipt.json`; a shortened terminal exception
is not the full diagnostic record. QA activation follows the successor's own new
renderer-ready event and cannot establish automatic recovery (`C-031`).

For an unattended white screen, retain the diagnostic journal and the original
turn's Trace. Probe failures distinguish missing callbacks from pending or failed
snapshots; replacement errors identify the lease-validation phase and safe HTTP
failure category. These diagnostics do not establish the original rendering cause.

A released Mac app shows its version at the bottom of the conversation list
(`Version x.y.z`). On startup it asks
[GitHub Releases](https://github.com/LubyRuffy/eino-swarm/releases/latest)
whether a newer public release has `zwai-<version>-darwin-<arch>.zip`; when
the newest Release only has a phone package, it checks earlier Releases for
the newest matching Mac installer
(`arm64` or `amd64`, matching this Mac). The zip's root is `zwai.app`.
**Update** replaces the running app and opens it again. **Not now** hides
that version. **App menu → Check for updates** always asks, including when
this build is already current. A `go run` or `make build` binary stamped
`dev` (or any non `x.y.z` string) does not offer an upgrade. The download
stays on `github.com/LubyRuffy/eino-swarm` and GitHub's release-asset hosts.

```bash
# The qualified batch's version must already be committed and allocated.
make release VERSION=x.y.z
make release-check VERSION=x.y.z
make mobile-ios-release VERSION=x.y.z  # resume only TestFlight, same version/SHA
```

`make release` serially publishes only the batch's still-required platforms
in macOS → Android → Windows → Linux → iOS order. Windows is in that list only when
the batch workset includes it. If both desktop and mobile changed, macOS zip
and sideload APK go to the same GitHub tag; iOS goes to the configured TestFlight
internal/external groups. Each platform has an independent gate: failure or
waiting on one does not suppress the other platforms. Any unfinished platform
makes the final command exit non-zero; uploaded/VALID/waiting-review is not
TestFlight publication. Routine iOS archives reuse the last published TestFlight
marketing version and advance only the package-derived build number. `VERSION`
identifies the source batch; optional `IOS_RELEASE_CONFIG.marketing_version` starts
a new TestFlight version for new candidates. Existing receipts freeze the iOS
version on recovery. Same-version builds may still require Apple review.
Current-build GET-only TestFlight status uses
`python3 -B tools/release.py --version x.y.z --platform ios --ios-status --source-dir /absolute/frozen-checkout`.
It checks live strict availability, never uploads or records delivery, and does not
scan historical build reviews. JSON `available` returns0; other states return1.
The retained release source must match the selected checkout. See
[release setup and recovery](RELEASE.md).

The source must be clean and part of successfully fetched/pushed main. A mobile
publication must also contain the committed mobile package version; a Mac-only
version leaves that package untouched. A new version requires a qualified batch
(more than three main commits since the last published SHA, or an accepted
pending change older than 24 hours); this command
does not increment versions or commit unverified changes. An explicit human-requested
urgent release can pass `--urgent-reason <reason>` to `tools/release.py` to
relax only aggregation waiting and the local TestFlight daily policy. All
source, native and publication checks remain required. A published version
is frozen at its tag SHA. Missing remote assets are appended; same-name assets
require identical SHA-256 and are skipped. No published attachment is replaced.

`make desktop-release` and `make mobile-android-release` remain local builders.
`make windows-release VERSION=x.y.z` is the local Windows builder. It writes
`bin/zwai-<version>-windows-amd64.zip` and `bin/zwai-<version>-windows-arm64.zip`.
Each zip contains a single GUI executable with the desktop icon. Double-click
`zwai.exe` to open the desktop without an extra console. Use `Start-Process`
with `-Wait` and `-RedirectStandardOutput` to collect CLI output from the GUI
executable in a script. The command
cross-compiles from macOS or Linux with CGO disabled; it does not need a
Windows SDK. Upload is still `tools/release.py --platform windows` through
`make release` when the batch lists windows. The running Windows desktop
needs the WebView2 runtime. The in-app checker offers the matching ZIP for
manual download. Quit the desktop before replacing its executable by hand.
A [paired phone](../mobile/README.md#paired-host-updates) can also check and
install updates on a compatible Windows host.
Only the unified release entry uploads. AAB stays on the local Android builder;
the GitHub channel uses APK. The macOS updater installs the package for the
running app’s architecture. `make mobile-ios` continues to open Xcode for development.

## `zwai web`

Serves the same app over HTTP and opens your browser.

| flag | default | meaning |
|---|---|---|
| `--addr HOST:PORT` | the configured `server.addr` (`127.0.0.1:8787`) | listen address. `:0` or `127.0.0.1:0` picks a free port and prints it. |
| `--no-open` | off | do not open a browser; hold the engine while this process runs. Also honoured: `server.open_browser: false`. |

With `--no-open` or `server.open_browser: false`, this process holds a confirmed
`web` presence before printing readiness, so a browser tab is optional. A lost
connection is recovered on the same engine with a bounded budget; exhaustion
returns an error for a supervisor to detect. `SIGTERM`/`Ctrl-C` release that
presence. An otherwise idle engine then exits after its existing idle grace;
active turns and other clients continue. The engine child has its own session:
this wrapper does not forward a stop signal or cancel work.

An official Linux build offers to enable paired phone updates when starting
Web from a terminal on an eligible systemd host. Approve once to install the
boot service with sudo, or use `zwai host-install --data-dir DIR --addr HOST:PORT`
to enable it later. Add `--yes` to confirm setup explicitly from a
noninteractive caller that already has sudo access. The existing configuration
supplies the address when `--addr` is omitted. A fixed port is required.
The [installed supervisor](RELEASE.md#unattended-linux-host-updates) starts the
engine and keeps the listening socket through remote replacement. Web attaches
to the service for the same data directory on later launches.

The URL is printed on startup. `Ctrl-C` stops this waiter. It does not stop
the engine while another shell, the phone, or a turn is still using it.
Unfinished turns are not marked `cancelled`. A user **Stop** in the UI is the
only path that records `cancelled`.

`--mock` attaches only to a mock engine. A live non-mock engine on the same
data directory is an error, not a second process.

```bash
zwai web --addr 0.0.0.0:8787   # reachable from your LAN — see the warning below
```

> An explicit non-loopback bind has no authentication. The API still checks
> browser origins and sends no CORS headers. Clients can omit Origin on ordinary
> API calls. Agents have full access to the machine. Keep the default loopback
> bind for local use. A port with no host binds all interfaces and disables
> the host browser and file-manager actions.

## `zwai engine`

The process that owns one data directory. You do not have to start it:
`desktop`, `web`, and `tui` spawn it when `engine.json` is missing or the
pid is dead, then attach. A second spawn attaches to the URL already
published. The child is in its own session, so the shell that started it
can exit.

| flag | default | meaning |
|---|---|---|
| `--addr HOST:PORT` | `127.0.0.1:0` | listen address. `:0` picks a free port and writes it to `engine.json`. |
| `--mock` | off | this lease is the scripted offline provider. A client with the other setting gets an error instead of a second engine. |

The process exits after a short idle grace when three things are true
together: no shell holds a presence connection, the phone hub socket is
down, and no turn is running. A reserve that never connects does not count.
Killing the process releases the lock. A process that still holds the lock
but does not answer `/api/meta` is reported; it is not killed.

`desktop` confirms a held presence connection before it opens the WebView and
keeps it through page reloads until native shutdown. If idle exit already won,
it waits within the startup bound for that holder to leave or its recorded
process/start/build identity to change, then performs the full lease and
binary-identity checks again. A replacement may reuse the same URL. It does not extend the idle grace
or start another writer while the old engine still owns the directory.
After an acknowledged stream drops, the native owner makes at most three
reserve/acknowledge attempts on that same engine URL. The handshake timeout
does not bound a healthy stream's lifetime. Only a stream held for an idle
grace renews the recovery budget; repeated short acknowledgements exhaust it.
Native shutdown interrupts both requests and backoff. Exhaustion synchronously
records the connection cause through the desktop logger before requesting Quit;
on macOS, native termination may bypass the command's return path. Platforms
that return retain the typed error, and an early failure returns before opening
a window. Normal release does not log a terminal failure. No path starts a new
engine behind the old window.

## `zwai tui`

The terminal is a client of the same engine as the window. It reads and
writes the same conversations. Launch it with no task and it stays open at
a composer on the latest conversation: type a task, Enter sends, the
transcript stays, the next Enter while a turn is running becomes a
follow-up, alt+enter injects into the running turn, and ctrl+x stops
that turn without leaving the screen. An `ask_user` that is waiting still
accepts a typed answer.
The idle composer parks
the real terminal cursor at the insert point so CJK IME preedit follows the
committed text (a painted block caret left the hardware cursor at column 0,
which is where the IME attached). Type `/` for a Codex-style command popup
(`/goal`, `/plan`, `/model`, `/reason`, `/clear`, `/help`, `/exit`; `/quit` appears once you
type it). `/goal`, `/plan` and `/implement` are sent to the engine.
`<objective> /goal` also activates a standing objective; the suffix is a
standalone command, and the preceding text becomes the objective. It can
replace an already completed objective. A bare `/goal` still needs text.
`/model NAME` and `/reason LEVEL` patch that conversation.
`/clear` only clears this screen. `ctrl+c` leaves the terminal; it does
not stop a turn the engine is still running. `ctrl+x` does. `--task` stores a turn and
this process can exit when that turn settles; the row stays in Recents.
`--goal` alone sends `/goal`. `--goal` with a separate task sets the
objective, then sends the task. `--plan` alone sends `/plan`. `--plan`
with a task turns planning on, then sends the task. With `--plan` and
`--goal` together and no explicit task, the terminal records the objective
and sends the planning request. Planning pauses the objective. `--workspace` is a
project working directory, not a scratch folder.

| flag | meaning |
|---|---|
| `--task "..."` | run this task immediately. The process can exit when the turn settles. Words after the flags also count as the task, so quoting is optional: `zwai tui summarise the notes`. Omit it to wait at the composer (`ctrl+c` leaves), unless `--goal` or `--plan` is set. |
| `--goal "..."` | standing objective on the conversation. Omit both `--task` and `--plan` and the terminal sends `/goal` with this text and keeps the composer. Pass `--task` (or leftover words) when the first line should differ from the objective; the objective is patched first. |
| `--plan "..."` | enter planning. Omit `--task` and the text is sent as `/plan`. With `--task`, planning is turned on and the task is the first user line. |
| `--model NAME` | model name patched onto the conversation before the first line. Default: the provider's configured model. |
| `--reasoning LEVEL` | thinking level patched onto the conversation: empty/`default`, `low`, `medium`, or `high`. Empty sends no `reasoning_effort`. |
| `--workspace DIR` | project working directory for this conversation. Omit it and a new conversation uses the engine's usual workspace. An interactive attach with no task reuses the latest conversation and does not create a project. |

## `zwai trace`

Retained workers bill each recorded model request to the turn owning it when the
provider admits the request after shared backoff. A response spanning turns stays
on its starting turn; a parked gap keeps the latest owner. Backoff observations
use the owner at occurrence. Background briefing/review calls retain their
original turn. Worker-collection pauses and automatic completion wakes remain
separate timeline receipts, and are not additional model calls.

Copy the turn ID from the **Trace** tab in the side panel, or use a conversation
ID to look up multiple turns.

Both trace modes print recorded `finish_reason`, `response_status`,
`tool_call_signal` and `request_id` on each model call when available.
Open **Full log → Model calls and finish reasons** in the Trace tab for the
same fields. A function signal alone cannot establish execution. See the
[HTTP Trace reference](API.md) for the possible values.

Use `zwai trace <turn-id> --full` to inspect the full original text of a
`scheduled_tool_prose_rejected` event. The manager printed that call in its
reply. Only a structured tool call can trigger execution.

```bash
zwai trace tn_3c6d0df94ee9e287
```

```
turn tn_3c6d0df94ee9e287  conversation th_cc107f8e87d220b5
  status   done
  model    some-model via default
  thinking high
  started  2026-09-15T11:31:00+08:00
  took     12.48s
  asked    go through the three files and pull out every deadline

  timeline (42 events)
        0s  user_message   manager            go through the three files…
      120ms reasoning      manager            three files, one table…
      480ms tool_call      manager            ls(uploads)
      512ms tool_result    manager            uploads/a.md uploads/b.md…
      1.1s  spawned        researcher-1       ## Environment  ⏎ The tools run on this machine…
      …

  model calls (7)
    manager            some-model             6 msgs  in   4210 ch  out 880 ch   2210ms  90/12 tok  cache 20
    researcher-1       some-model             4 msgs  in   2100 ch  out 640 ch   1980ms  40/8 tok
    …
    total              9.8s
```

| flag | meaning |
|---|---|
| `--full` | print event text in full instead of one line each. Use it for a stack trace or a truncated answer. |

A turn with memory on ends with the review that followed it: a
`memory_review` event saying what was kept, and the reviewer's own model calls
under the agent `memory-reviewer`. A project turn writes that project's notes
and skills. A conversation in no project writes procedures into the shared
skill library and sets `"library": true` on that event. The review is part of
the turn, so the same id explains both what the swarm answered and what it wrote down.
Use `zwai trace <turn-id> --full` for review stopping reason, submitted-proposal
count, bounded attempt metadata and refusal categories/capacity numbers. These
fields distinguish budget exhaustion from an invalid source or a full notes
store, without recording rejected proposal bodies or exact quotes. Old review
events can omit them; the same command still reads those events.
A failed requested tidy retains the full `memory_review` payload together with
its error in `--full`, including actual partial writes and `stale_candidates`.
Completed moves use `promote` / `demote`; a failed move is not completion.

Given a **conversation** id it prints every turn of that conversation in order.
Each turn comes from a separate database snapshot. A failed read stops
before printing that turn. Older model calls with unknown worker generation
omit the field. A recorded worker generation appears as `generation=N`.
Both output modes filter host-marked graph credentials from tool events and
restart checkpoints before formatting text. `--full` removes the display
length limit and keeps that filtering.
Given an unknown id it fails with a message naming the data directory it looked
in — usually the sign that you meant to pass `--data-dir`.

Generation lifecycle rows retain the original output's `message_id` and turn.
`generation_interrupted` explains its recorded cause and recovery state; a later
`generation_recovered` confirms that execution resumed without declaring the
worker successful. Use `--full` to inspect both payloads after a restart or a
worker crossing several manager checks.

A turn that had the work graph on also has `graph_unrecorded` over HTTP only: the
count of tool results the graph was never told about. `zwai trace` shows the
`update_graph` / `read_graph` calls as ordinary tool events but not that count.

The same data is available over HTTP at `GET /api/trace/:turn`. The UI Trace
tab shows that turn's status, error and billed tokens; **Full log** is the
on-screen timeline, folded by default so a long run is not a sidebar syslog.

Model API failures show their HTTP status and concrete rejection or response
decode cause in the public error. Check the same turn's model-call errors and
`model_retry` events for the original failure and retries; an empty HTTP 502
response is not evidence of invalid tool-call arguments. The public line omits
raw response bodies and graph paths, masks credentials, and bounds the cause.

## `zwai backup` and `zwai restore`

```
zwai backup --output FILE [--project ID] [--omit-secrets] [--skip-active] [--skip-unreadable] [--data-dir DIR]
zwai restore FILE [--replace | --replace-project] [--data-dir DIR]
```

`backup` writes every local conversation, project, config, and generated file
into `FILE`. `--project` writes only that project. `--omit-secrets` leaves API
keys and MCP secrets empty and omits `remote/`. `--skip-active` leaves out
conversations that are still running, including their `inputs/`, `plans/` and
`workspaces/` directories, and records them in the manifest. They keep running
on this machine. A later full restore of that file does not bring them back.
A symbolic link inside the copied directories is left out. The command does
not follow the link and does not store it. `skipped_symlinks` in the manifest
is the count. When that count is greater than zero, the command prints it on
stderr. Named pipes, sockets and device nodes inside a copied directory
are counted separately in `skipped_special_files` and reported on stderr.
An existing category root must be a directory.

By default a permission failure stops the backup. With `--skip-unreadable`,
only workspace files that deny access on open may be omitted. The command
reports the count on stderr. The format 2 manifest lists each relative path
in `skipped_unreadable`. This flag cannot bypass directory, database, config,
memory or mid-read failures. For [large backups](USAGE.md#backups) or Unix
names containing a colon or backslash, also use a format 2 reader.

The output has to be an absolute path outside the data directory. The file
mode is `0600`.

`restore` puts that file back. A full backup replaces the data directory and
needs `--replace`; without it the command prints a preview and exits `2`. A
project backup is added. `--replace-project` replaces the project with the same
id and does not delete a directory you chose yourself. Restoring an
omit-secrets backup keeps API keys, MCP secrets, and `remote/` that already
exist on this machine.

When an engine is running, both commands call that engine and do not open
`zwai.db` themselves. When it is stopped, this process takes the lease and uses
the same package. A running task makes `backup` return an error unless
`--skip-active` is set. `restore` still waits until nothing is running.
Copying the data directory is still valid while the engine is stopped; prefer
these commands while it is running, because they take a consistent database
snapshot and can leave a running conversation out of that snapshot.

## `zwai config`

| subcommand | does |
|---|---|
| `path` | print the config file's path, creating a default file if there is none |
| `init` | create the file and say what to do next if no model is configured |
| `show` | print the effective configuration, **with the API key redacted**. The default, so `zwai config` on its own shows it. |

`show` is what to paste into a bug report: a key that is set prints as
`<set, hidden>`, while a key that is genuinely empty prints as `""`, so the
output still tells you which one it is.

```bash
zwai config path                     # ~/.zwai-swarm/config.yaml
zwai config show --data-dir /tmp/x   # a throwaway instance's settings
```

See [CONFIG.md](CONFIG.md) for what the keys mean.

## Environment

| variable | effect |
|---|---|
| `ZWAI_HOME` | data directory, unless `--data-dir` overrides it |
| `ZWAI_MODEL_BASE_URL`, `OPENAI_BASE_URL` | seed the default provider's endpoint on first run |
| `ZWAI_MODEL_API_KEY`, `OPENAI_API_KEY` | seed its API key |
| `ZWAI_MODEL_NAME`, `OPENAI_MODEL` | seed its model name |

The `ZWAI_*` names win over the `OPENAI_*` ones. Seeding only fills fields that
are **blank**, so an environment variable can never silently override what you
configured in Settings.
