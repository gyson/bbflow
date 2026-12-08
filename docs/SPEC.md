# bbflow — Current Specification

bbflow has a separate background server and a browser workspace. The CLI opens the UI,
manages the server, edits settings, runs read-only SQL queries, prints a storage report,
and updates the installed executable.
See [GOAL.md](GOAL.md) for continuation, imports, and richer workspace goals.

Follow these rules when you change this file:

- Describe what is implemented now: the behavior, architecture, rules, and limits that
  later changes must keep. Leave out plans, removed features, and earlier behavior.
- Keep the text at a high level. Write only what a later change must know and cannot
  see quickly in the code.
- Leave out the details of the UI, such as the layout, the sizes, the focus moves, the
  dialog texts, and the element IDs. Name a control only when a rule needs it.
  [GUIDE.md](GUIDE.md) has the steps and the labels of user tasks.
- Leave out details that the code or the tests show, such as error texts, the order of
  checks, and the cases of a test.
- Give each rule in one section. In other sections, link to it.
- Leave out temporary workarounds and investigation results. Explain a temporary
  workaround in a code comment. Add its removal to [PLAN.md](PLAN.md).
- Put the details of a change, its reasons, its alternatives, investigation results,
  and one-time manual checks in the commit message or the pull request description.
  See [Pull requests](DEVELOPMENT.md#pull-requests).
- Start each section with a summary. Put the exact rules in topic sub-sections below
  it. Put the limits of a feature in its "Limits" sub-section.
- In [Validation](#validation), summarize the automated checks of each feature in a few
  sentences. Name what they cover, not each case. Leave out the checks of a temporary
  workaround.
- Add a manual check to Validation only when a later change must repeat it, such as a
  check of a live agent CLI.
- Update the [contents](#contents) table when you add, move, or rename a section.

## Contents

Each section starts with a summary. The sub-sections after the summary give the exact
rules. A "Limits" sub-section gives the limits of one feature.

| Section | Contents |
| --- | --- |
| [Architecture and build](#architecture-and-build) | The server, its clients, the dependencies, and the build. |
| [Commands](#commands) | The scope of the CLI. COMMANDS.md has the reference. |
| [Release installation](#release-installation) | The installer, `bbflow update`, the release check, and the update from the web UI. |
| [Server lifecycle](#server-lifecycle) | Start, stop, and restart, the loopback address and port, remote access, and the macOS menu bar. |
| [Web client](#web-client) | Each feature of the web UI. See the second table. |
| [Terminal runtime](#terminal-runtime) | Launch, recording, signals, exit, and scrollback of a terminal. |
| [Session views](#session-views) | Shared views, the terminal size, frames, and the order of the session list. |
| [Concurrency and recovery](#concurrency-and-recovery) | Shared workspaces, SQLite access, panics, and recovery after a crash. |
| [History and storage](#history-and-storage) | The archive, the row log, compacted terminals, database upgrades, read-only SQL, the storage report, and data handling. |
| [Limitations](#limitations) | The limits that apply to bbflow as a whole. |
| [Validation](#validation) | The checks of each feature, in the order of the feature sections. |

The Web client section has these features:

| Feature | Contents |
| --- | --- |
| [Page and connection](#page-and-connection) | The page URL, the server check, the shared connection, the favicon, and the home screen icon. |
| [Page messages](#page-messages) | The place of each warning and error. |
| [Mobile layout](#mobile-layout) | The layout of a very narrow window: the sidebar drawer, the short toolbar, the message editor, the file list, the on-screen keyboard, and the terminal keys. |
| [Sidebar](#sidebar) | Projects, session groups, width, search, refresh, the open of a session, and stops from the row menu. |
| [Home](#home) | The page at `/`: the New session menu, and the live sessions of all projects in the groups Running and Idle. |
| [Session families](#session-families) | Sub-sessions and their parent. |
| [Pinned sessions](#pinned-sessions) | The Pinned group at the top of the sidebar, and the pin rules. |
| [Archive](#archive) | Archive and restore of drafts and ended sessions. |
| [Projects and launches](#projects-and-launches) | Projects, the project menu, Start session, the shell, the terminal view, and reconnection. |
| [Session preparation, settings, and worktrees](#session-preparation-settings-and-worktrees) | The Settings page, the profiles of the tools, built-in tools, CLI plugins, tool types, model lists, permission modes, launch inputs, the message at the start, the launch preparation of a session, and managed worktrees. |
| [Usage limits](#usage-limits) | The Usage dialog, the check of each agent CLI, and the cache of the server. |
| [Session status](#session-status) | The four statuses, the sidebar icon, the session toolbar, and the More actions menu. |
| [Session titles](#session-titles) | User titles, derived titles, and the title tools. |
| [Message editor](#message-editor) | Send, the ＋ menu, saved prompts and their groups, the shared draft, sent messages, and attachments. |
| [Sent messages in the terminal](#sent-messages-in-the-terminal) | The positions of the sent messages in the terminal: the message bar, the marks, the steps, and the jump to another terminal. |
| [Continue in a new terminal](#continue-in-a-new-terminal) | A new terminal in an ended session, with the handoff folder and prompt. |
| [Session forks](#session-forks) | A new session that inherits the history of another session up to the time of the fork. |
| [Earlier terminals](#earlier-terminals) | The terminal selector and the read-only view of an earlier terminal. |
| [History search](#history-search) | Search of the rows that the terminals showed, and the jump to a result in its terminal. |
| [Workspace pane](#workspace-pane) | The pane that shows Search, Messages, Changes, Files, or Terminal. |
| [Changes pane](#changes-pane) | The Changes and Files views, images, the Markdown preview, and the file menu. |
| [Side terminal](#side-terminal) | An ad hoc shell in the session workspace, without a recording. |

## Architecture and build

bbflow is one self-contained Go executable. A detached server owns the pseudo-terminals
(PTYs) and SQLite. The browser UI and the CLI are clients of that server. The
executable embeds the web UI, so the deployed binary needs no other files.

### Server and clients

- A detached Go server owns pseudo-terminals (PTYs) and SQLite.
- Clients use JSON text messages over WebSocket at `/ws`, on an HTTP server bound to
  loopback. The Go transport uses `github.com/gorilla/websocket`. Byte blobs use base64
  encoding.
- The CLI and browser clients share the same protocol. See [PROTOCOL.md](PROTOCOL.md).
- Every new session starts an interactive shell with `-i`, using the server environment.
  The server resolves `$SHELL` from PATH or an absolute path, falling back to `/bin/sh`
  when unset. Workspaces accept absolute paths, `~`, and `~/path`.
- The server uses the pinned pure-Go `github.com/eugenioenko/xterm-go` headless
  emulator. It owns terminal screens independently of client connections.
- This fork of `github.com/gitpod-io/xterm-go` fixes a panic when a narrower size
  reflows more rows than the scrollback holds (gitpod-io/xterm-go issue 61). The reflow
  drops the oldest rows.
- On macOS, `github.com/gogpu/systray` v0.3.0 implements a menu bar companion. It uses
  Go FFI to load the built-in AppKit frameworks, without CGO.
- The server launches the same executable as a separate menu process. It needs no
  `.app` bundle or additional executable. Other platforms do not load native menu code.

### Go core

- Go 1.27.3+ core with `github.com/creack/pty`, `golang.org/x/sys`, and
  `golang.org/x/term`.
- `bbflow update` uses `golang.org/x/term` to find out if standard input is a terminal
  for its question. Synthetic test agents also use it.
- SQLite through the pure Go `github.com/ncruces/go-sqlite3` driver. No CGO in
  deployment builds.
- These IDs and states have a named Go type:

  | Type | Value |
  | --- | --- |
  | `history.SessionID`, `history.RunID`, `history.ProjectID` | The ID of a session, a run, or a project. |
  | `history.ProfileID` | The ID of a profile of a tool. |
  | `history.RunStatus` | The stored status of a run. |
  | `history.PreparationState`, `history.WorktreeState` | The stored state of a draft and its launch, or of a managed worktree. |
  | `history.EventKind` | The kind of an event. |
  | `protocol.SessionStatus` | The status of a session that the UI shows. |
  | `protocol.UpdateState` | The state of an update offer. |
  | `plugin.ID`, `plugin.Origin` | The identifier (`codex`, `namespace/name`) and origin (`builtin`, `external`, `custom`) of a CLI plugin or tool. |
  | `plugin.ModelSource`, `plugin.EffortStyle`, `plugin.MessageArgStyle` | The model list source, the thinking effort style, and the style of a message argument (`firstMessage`, `title.prompt`) of a CLI plugin. |
  | `plugin.InputID` | The ID of a [launch input](#launch-inputs) of a CLI plugin. |

- The compiler rejects one of these types in the place of another. Their values in
  SQLite and in JSON are plain strings.
- These values are plain Go strings, and the compiler does not tell them apart: a tool
  ID, a prompt ID, a prompt group, a group key of a session list, the state of a file
  side, the `type` and the `status` of a message, and the IDs in the storage report.
- The `status` of a message is a session status in some messages and a run status in
  others.

### Frontend build

- Frontend sources are under `web/`, with strict TypeScript and CSS under `web/src`.
  Source builds require Node.js 22+ and npm. The TypeScript compiler checks types.
- esbuild bundles the application and its npm dependencies into one ES2022 JavaScript
  file and one CSS file. The dependencies are xterm.js 6.0.0, CodeMirror 6 with
  `@codemirror/merge` 6.12.3, a fixed set of language modes, and markdown-it 15.0.3.
- The build also includes HTML and the licenses of every bundled npm package, which it
  reads from the esbuild metafile.
- The JavaScript file is about 1.2 MB. CodeMirror adds about 290 KB, its language modes
  about 400 KB, and markdown-it about 100 KB.
- Generated assets are in `internal/webui/dist`, which Go embeds. Git ignores this
  directory, test compiler output in `web/dist`, and npm dependencies.
- The deployed binary needs neither Node.js nor external frontend files.

### Licenses

- The build collects bbflow's license, the Go license, npm runtime licenses, and
  license/notice files from the Go modules required by `go.mod`.
- It includes the Apache-2.0 text referenced by goffi's attribution notice.
- These are embedded at `/assets/licenses.txt`, so the installed standalone executable
  retains them.

### Developer tools

- `cmd/bbflow-demo` is a developer tool for the demo-instance project skill. It adds
  simulated data to a new instance through the same Go client and protocol types as the
  CLI, and removes that instance. It starts and restarts the server with the regular
  `bbflow server` commands. It leaves out the variables that mark an agent session,
  such as `CLAUDECODE`, `CODEX_THREAD_ID`, and `BBFLOW_DIR`, so that the demo sessions
  do not inherit them. It keeps the other variables. It restarts only an instance that
  it seeded. Releases do not include it.
- The lint tools of `make check` have fixed versions in `tools/go.mod`, a module of its
  own. Thus `go.mod` and the license notices do not include them.
- [DEVELOPMENT.md](DEVELOPMENT.md) gives the build, check, and release commands.

### Storage and history package

The SQLite driver exposes query authorization and cancellation through supported APIs.
This keeps read-only query enforcement in SQLite and avoids a custom SQL parser.

Storage has projects, sessions, session parents, runs, events, the blocks of compacted
terminals, settings, preparations, worktree metadata, archive flags, and run indexes. Embedded SQL migrations upgrade older
formats at server startup. See [database upgrades](#database-upgrades) for the format
numbers. Commands and APIs may still change during early development. Database upgrades
preserve durable data.

The history package separates schema and models, session/run operations, event capture,
replay, and read-only SQL. Database access stays inside that package. Server handlers
call its methods. Ordinary client commands do not open the live database.

## Commands

The CLI opens the UI, manages the server, edits tools, plugins, and settings, runs
read-only SQL queries, prints a storage report and the agent guide, and updates the
executable. It
has no session operations, terminal attachment, or `history` command group.
[COMMANDS.md](COMMANDS.md) is the reference for each command, its options, its output,
and its effects.

`bbflow skill` prints `cmd/bbflow/skill.md`, which the executable embeds. Fixtures
compare its tables and columns with the migrated schema. They also run each example
through a shell against a test server.

## Release installation

GitHub Releases provide versioned macOS archives, checksums, and `install.sh`. One
POSIX shell installer does the first installation and each `bbflow update`. The server
of a release build also checks for a newer release, and the web UI can start the
update.

### Installer

Each archive contains `bbflow`, `LICENSE`, and `THIRD_PARTY_NOTICES.txt`. The installer
extracts only the executable. That binary also embeds all notices. The installer uses
curl and macOS plutil, with no GitHub CLI dependency. Downloads need no credentials.

An optional `GITHUB_TOKEN` environment variable authenticates GitHub API requests. The
installer passes the token to curl through stdin. It does not put the token in process
arguments or a file.

#### Version and location

The POSIX shell installer supports macOS `arm64` and `x86_64`. It resolves the latest
published full release once, then downloads the architecture archive and checksum file
from that fixed tag. `--version X.Y.Z` selects a specific release. Other version formats
are rejected. It installs into `~/.local/bin` by default.

`BBFLOW_INSTALL_DIR` overrides this default. Installer `--dir` overrides both. Each
override must be an absolute path.

#### Replacement rules

For latest-release installs, an existing equal or newer release is left in place,
without downloading binary assets. Explicit version selection can reinstall or
downgrade. The installer verifies SHA-256 before it reads the executable from the
archive. It checks the version before replacement through a rename in the same
directory. Failures before replacement preserve an existing executable.

Existing destination symlinks are rejected. Downloads and staging directories are
removed on exit. The installer does not edit PATH, require sudo, alter history, or
restart a server. `bbflow update` restarts a server, as described below.

Installer `--check` compares the installed executable at the selected installation path
with the requested or latest version, including numeric version ordering. It changes no
installed files and downloads no binaries. Development versions cannot be compared.

#### Release workflow

The tag-triggered Release workflow tests Apple Silicon and Intel macOS runners before
publishing assets. Release notes are stored in `docs/releases/`. Linux and Windows
packages, Homebrew packaging, and Apple Developer ID signing/notarization are absent.
The installer and release smoke checks use temporary directories. Installer fixtures use
synthetic binaries and GitHub API responses. They do not access real credentials.

### Update

`bbflow update` installs the latest release over the invoked executable. When a server
of the selected instance runs, the command asks first, and then restarts that server.
The restart stops all live sessions. See [COMMANDS.md](COMMANDS.md#update-bbflow) for
its usage, prompt, and options.

#### Installer and version check

`bbflow update` runs the embedded copy of `internal/install/install.sh` with the invoked
executable's directory. It uses the same curl download, verification, and atomic
replacement as initial installation. It never downloads or executes a remote installer
script. Unsupported platforms and development builds are rejected. Failed downloads or
verification preserve the installed executable.

The command first runs the installer with `--check` and reads the installed and
available versions. If the installed executable is current or newer, the command stops.
It does not contact the server, ask a question, or change files.

#### Server states

Then the command looks for a live server in the selected instance directory. A live
server holds the archive lock and passes identity verification for any protocol
version. The server does not report its release version. The command does not compare
it with the new version.

The command behaves differently in these cases:

| State of the instance | Question | Executable | Server |
| --- | --- | --- | --- |
| A live server runs. | It asks once. The question says that the server restarts and that all live sessions stop. | Replaced after `y` or `yes`. Unchanged after any other answer. | Stopped and started with the new version after `y` or `yes`. Unchanged after any other answer. |
| No server runs. | None. | Replaced. | None started. The command prints the new version, that no server runs, and the hint `bbflow server start`. |
| A server is shutting down. | None. The command waits up to 15 seconds for the shutdown to finish. If it does not finish, the command stops with an error. | Replaced after the shutdown finishes. | Handled as "no server runs". |
| A server holds the lock but fails verification. | None. | Unchanged. | Unchanged. The command stops with an error. |

`--yes` answers the question in advance. Without a terminal on standard input and
without `--yes`, the command stops with an error before the download. When no server
runs, the command does not create the instance directory.

#### Lock of the executable

After the question, the command locks the directory of the executable with `flock`. The
lock creates no file. Updates that share the executable run one at a time, even for
different instance directories. A second update waits and says so. Under the lock, the
command runs the executable with `--version` again. If the version is no longer the
version from the check, another command changed the executable. Then the command stops
with an error and changes nothing.

The command passes its open directory to the updater as file 3. The lock belongs to that
open directory, so it continues until both processes close it. The updater holds it
until it ends, even when the command ends early, for example after Ctrl+C or when its
terminal closes. The updater marks file 3 close-on-exec at once, so the new server, its
menu companion, and its sessions never inherit the lock. An updater without that file
stops with an error.

#### Hints and environment

Hints and recovery commands always name the selected instance, for example
`bbflow --dir '/path/to/instance' server start`. The directory is quoted for a POSIX
shell. A hint without `--dir` could select the default instance and stop its sessions.

The updater environment does not contain `GITHUB_TOKEN`. The new server passes its
environment to each session, and the token is only for release requests. All other
variables of the update command reach the new server, as with `server restart`.

#### Steps after the question

The question comes before the download. After `y` or `yes`, the command does these steps
in order:

1. Download and verify the release while the server continues.
2. Rename the new executable over the old one. Installation uses exactly the version
   from the check, with `--no-next-steps`. Then the command runs the installed
   executable with `--version`. If it reports a different version, the command stops
   with an error.
3. Start the new executable as an updater. The updater runs in a new session (`Setsid`)
   and ignores SIGHUP and SIGINT. Its output goes to `update.log` in the instance
   directory. The command copies that log to the terminal until the updater exits.
4. The updater takes the lifecycle lock of the instance. It stops the server only if
   its verified instance ID matches the ID that the command recorded before the
   question. It uses the same identity check on the shutdown connection as the menu
   Quit action.
5. The updater waits for the archive lock release. Then it starts the server with the
   new version and its macOS menu. It does not open the UI.
6. The command requires a new verified server instance. It does not trust the updater
   exit status alone. Then it prints the old version, the version that the installed
   executable reported, and the `bbflow ui` command for the instance.

#### Failures

If another server runs at step 4, the updater does not stop it and reports an error.
If the start fails at step 5, the new executable stays in place and no server runs.
Then `bbflow server start` is the recovery. Other instances that use the same
executable continue on the previous version until they restart.

#### Interface between versions

The updater is a newer version than the command that starts it. The environment
variables `BBFLOW_UPDATE_CHILD` and `BBFLOW_UPDATE_INSTANCE`, and the locked directory
as file 3, are the interface between the two versions. Keep their names and meaning
stable.

The web UI can start the same update after a release check. See
[Update from the web UI](#update-from-the-web-ui). There is no automatic update.

### Release check

The server of a release build on macOS checks for a newer release by itself, at start
and then once a day. **Check now** in Settings starts a check at once. The server offers
a newer version to the web UI. A setting turns off the daily check.

#### Schedule and setting

- Development builds, other platforms, and a renamed executable do not check. For a
  renamed executable, `server.log` tells why.
- A check runs the embedded installer with `--check`, as `bbflow update` does. The
  check downloads no binaries.
- While the **Check for a new version every day** setting is on, the first check runs
  when the server starts. The next check runs 24 hours after the previous check. Each
  server start checks again.
- `update-check` starts a check at once, also while the setting is off. **Check now**
  sends it. A running check answers the request. The next daily check runs 24 hours
  after it.
- The result stays only in server memory.
- A settings save applies at once, even while a check runs.
- While the setting is off, the server sends no request by itself. The result of the
  last check stays, and a view can start its update.
- When the setting changes to on after a check is due, the check runs at once.
- A check that ends during an update applies only if the update fails, because the
  server then continues. Until then, the views show the update in progress and the
  earlier check. The checks then apply in order. Thus a failed check keeps the offer
  of a successful check before it.
- The reason of a failed update stays with the release of that update until the next
  update starts. A check that changes the offer or removes it keeps the reason.
- A failed check keeps the offer of the last successful check. It writes its reason to
  `server.log`. The status watch sends the reason, and the **Updates** card shows it.
  The reason is the last message of the installer, as for a failed update.

#### Offered version

The check compares the running version, the version of the executable on disk, and the
latest release. Another instance can install a release into the same executable. Then
this server runs an earlier version than the executable. The server takes the newer of
the latest release and the executable on disk. It offers that version when it is newer
than the running version. When the executable on disk has that version, the offer only
restarts the server.

#### Process group

The installer of a check or a server update runs in its own process group. Server
shutdown stops that group and its curl requests at once. The installer then removes its
temporary files. The update command keeps the installer in the process group of its
terminal, so Ctrl+C in that terminal stops the installer.

### Update from the web UI

The **Updates** card of Settings shows the release check state of the server. A dot on
**Settings** in the sidebar tells of a newer version or a failed update. **Update…**, or
**Restart…** for an installed version, opens a confirmation dialog. After confirmation, the server installs the release and restarts itself. The
restart stops all live sessions.

#### Updates card

The [status watch](PROTOCOL.md#release-check-state) sends the release check state to
every view. The **Updates** card shows it:

- The running version, for example **bbflow 0.0.14**.
- A status line. It is one of these:

  | State | Status line |
  | --- | --- |
  | Build that cannot check | **This build cannot check for a new version.** It also says that only a release build on macOS can check and update. |
  | No check since the server started | **No check since the server started.** |
  | Check running, no offer | **Checking for a new version…** |
  | No newer version | **This is the newest version.** and the time of the last check. |
  | Offer of a download | **bbflow 0.0.15 is available.** and the time of the last check. |
  | Offer of a restart | **bbflow 0.0.15 is installed. A restart starts it.** and the time of the last check. |
  | Update in progress | **Updating to 0.0.15…** |

- The reason of a failed check, with its time, and the reason of a failed update.
- **Update…**, or **Restart…** for an offer that only restarts the server. The button
  opens the dialog. It shows only for an offer that can start.
- **Check now**. It shows **Checking…** and is off while a check runs. It is also off
  during an update. A build that cannot check does not show it.
- **Release notes ↗** for an offer. The link opens the release on GitHub.
- The **Check for a new version every day** setting. See
  [Updates setting](#updates-setting).

The time of the last check names the day for a check on an earlier day. A failed
`update-check` request shows **Could not check:** and the reason. A later check removes
it.

#### Dot on Settings

- The **Settings** button of the sidebar shows a dot for an offer that can start, and
  for a failed update. The dot is red for a failed update, also without an offer.
- The tooltip and the accessible name of the button name the failed update, if there is
  one. Otherwise they name the offer.
- A click on **Settings** with the dot opens Settings at the **Updates** card of
  **General**.
- An update in progress shows in the page bar instead of the dot.

#### Dialog

- The dialog shows the two versions and the steps. It also links to the release notes
  on GitHub. **Cancel** changes nothing.
- The dialog names up to five live sessions that the restart stops and counts the
  others. It takes the live sessions from the same status message as the offer. Their
  titles come from the current session list, even after a rename.
- While the status watch has no connection, the view does not know the release check
  state or the live sessions. Then the card shows **Waiting for the server.**, and the
  dialog closes until the watch sends the state again.
- An update in progress stays in the card.

#### Confirmation

- Each offer has a revision. A check that finds another release or another action
  gives a new revision, and an open dialog then closes.
- A confirmation applies only to the offer that the dialog showed.
- After confirmation, the view saves its message draft and its project draft form. Then
  it sends `update-start` with the version and the revision of that offer.
- The server rejects another version, an earlier revision, and a second update.
- The offer can change, or the status watch can lose its connection, while the drafts
  save. Then the dialog stays open but does not change.
- If the start fails, the dialog shows the error and allows no other attempt. The user
  must open the update again with current data.

#### Server steps

All views then show **Updating to 0.0.15…** in the **Updates** card and in the page
bar. The server does these steps in the background:

1. Lock the directory of the executable, as the update command does. If another update
   holds the lock, stop with an error. Do not wait.
2. Read the version of the executable on disk. If it is the offered version, skip the
   download. The executable can disagree with the confirmed offer: the offer only
   restarts, or the executable has a newer version. Then stop and change nothing. The
   card shows the failure, and the server checks again at once, also while the setting
   is off. The views then show
   the new offer, which the user must confirm again. A late confirmation of the earlier
   offer from another view fails, because its revision is earlier.
3. Download, verify, and install the offered release while the server continues. The
   installer appends its output to `update.log`.
4. Start the new executable as the updater, with the same interface as the update
   command. The updater gets the server environment without `GITHUB_TOKEN`. It stops
   this server and starts the new version in the same directory, as described above.

Open tabs then reconnect to the same port and reload, as after `bbflow update`. A tab
with an edit that was not saved keeps the edit and asks the user to reload.

#### Failures of the server update

A failure before step 4 leaves the server running. A failure before the rename in step
3 also leaves the executable unchanged. The card then shows
**The update to 0.0.15 failed:** and the reason. The dialog of the same release shows
the reason too, and the user can try again.
If the updater ends while the server still runs, the card shows that the restart failed
and names `update.log`. A server that stops during the download stops the installer and
does not start again. If it stops after the rename, the next server start uses the new
executable.

## Server lifecycle

One detached server owns each instance directory. `bbflow server start`, `stop`, and
`restart` control it. An archive lock and a verified connection make sure that a
command never starts a second server or stops another process.

See [COMMANDS.md](COMMANDS.md#start-the-server) for the effects of `server start`,
`server stop`, and `server restart`, and for the selection of the instance directory.
See [PROTOCOL.md](PROTOCOL.md#connections-and-requests) for the greeting and its
verification, and for the shutdown request. See [Transport](PROTOCOL.md#transport) for
the protocol version and the message limits.

### Lifecycle commands

`start` uses the invoked executable to launch a new detached process, with standard
input disconnected and output appended to `server.log`. It waits up to two minutes for a
successful protocol handshake, including database upgrades. A second start leaves the
matching server unchanged. `stop` requests shutdown through the protocol and waits for
the archive lock to be released. `restart` completes stop before launching the invoked
executable again.

A server closes its listener before it releases the archive lock. When the lock is held
and the published port refuses connections, the server is shutting down. Then `start`,
`stop`, and `restart` wait up to 15 seconds for the lock release. They do not report an
unverified server.

#### Lock and verification

Lifecycle commands serialize within an instance directory. An archive lock prevents
multiple servers from owning it. When the lock is free, lifecycle commands can discard
stale `server.json` information. They never use a saved PID or port to stop another
process.

If the lock is held, lifecycle commands require a verified server connection. Missing,
malformed, or mismatched connection information causes an error instead of starting a
duplicate or stopping an unrelated server. A failed stop does not start a replacement.

#### Connection information

The server binds its loopback port and atomically publishes its connection information
in `server.json`, with private permissions. The file is disposable. The server removes
it as the last shutdown step, after handlers, agents, SQLite, and the menu companion
stop, immediately before it releases the archive lock. Until then, a lifecycle command
finds a server that refuses connections and waits for it. A held lock with a missing
`server.json` occurs only while a server starts. Shutdown leaves the file intact if it
belongs to another server instance.

#### HTTP and shutdown

HTTP serves the WebSocket upgrade, the embedded UI, its static files, and the browser
connection information. All session operations and history reads use WebSocket. There
is no separate UI API. See [browser access](PROTOCOL.md#browser-access) for the routes
and the Host and Origin policy.

Shutdown closes HTTP connections and waits for upgraded handlers and agent cleanup
before releasing the archive. An upgraded peer that sends no request can delay shutdown
until its five-second request timeout. A shared connection closes at shutdown after its
running calls end.

### Loopback address

The server listens only on the loopback addresses `127.0.0.1` and `::1`. Another device
reaches it only through [remote access](#remote-access), which is off by default. The
UI URL uses `localhost`, and a browser can resolve
`localhost` to either address. Thus the server holds its port at both addresses, and no
other program can take the requests for `localhost` while bbflow runs. A system without
IPv6 loopback uses `127.0.0.1` only. The CLI connects to `127.0.0.1`.

### Port selection

At start, the server tries the `port` from Settings, then the last port in the `server`
table. Port `0` in Settings skips the first step. A port is usable only when it is free
at both addresses. When other programs hold both ports, the server uses a free port from
the operating system. It saves the port that it uses in the `server` table. Settings
keeps its port, so the next start tries that port again.

A save of a new port in Settings fails when another program holds that port at that
time. Settings also rejects the ports from 1024 that browsers refuse to open, such as
6000 and 10080. These are the bad ports of the Fetch Standard. A saved port does not
move the running server.

A local program that takes the port while bbflow is stopped gets the requests of
open tabs. The greeting check cannot authenticate that program. The directory in a
greeting is only what the program claims. A program that gives another directory, or
an incomplete greeting, fails the check, and the tab does not reload.

### Remote access

Remote access lets a browser on another device, such as a phone, use the web UI. A
reverse proxy on the computer of the server forwards the requests to the loopback port.
The supported proxy is [Tailscale Serve](https://tailscale.com/kb/1312/serve). Remote
access is off by default, and the server still listens only on loopback.

See [Remote host](PROTOCOL.md#remote-host) for the exact request checks. See
[Remote access in Settings](#remote-access-in-settings) for the page, and
[COMMANDS.md](COMMANDS.md#manage-settings) for the `remote`, `remote-host`, and
`remote-login` keys.

#### Remote access settings

Settings hold a switch, `remoteOn`, and two values, `remoteHost` and `remoteLogin`.
Remote access is on only while the switch is on and both values are set. The switch and
the values are independent.

| Setting | Rules |
| --- | --- |
| `remoteOn` | The switch of remote access. A new database starts with `false`. |
| `remoteHost` | The Host of the remote requests, such as `my-mac.example.ts.net`. It is a DNS name with at least two labels and an optional port. The server saves it in lower case. The server rejects an IP address and a name that ends in `localhost`. |
| `remoteLogin` | The Tailscale login that can use remote access, such as `user@example.com`. It has at most 254 printable ASCII characters, without spaces. |

- A save of the values never turns the switch on. Only a save of the switch does.
- The switch saves without the values. While the values are incomplete, remote access
  stays off.
- When the switch turns off, the settings keep both values. Thus the switch turns remote
  access on again without a new entry.
- A save of one value alone succeeds.
- An upgrade turns the switch on only when both values are saved, because remote access
  was on there before. See [Formats](#formats).
- A change applies without a server restart. It is in effect before the server
  replies to the save. Thus a request after a successful save gets the new rules.
- A change of the switch or of either value closes each open WebSocket connection of a
  remote request. The connections of local views stay open. Thus a remote view that
  turns the switch off loses its connection, and it cannot turn the switch on again.
- The server applies the saved values in the order of the settings revisions. When two
  saves complete in the other order, the values of the later revision stay.
- A save of another setting keeps the remote connections.

#### Remote requests

A request is local only when its Host is a loopback host name of the server and it has
no header of a reverse proxy, such as `X-Forwarded-Host`. See
[Host and Origin](PROTOCOL.md#host-and-origin) for the headers. Each other request is
remote, and the server answers it only when all of these conditions are true:

- The Host is exactly the saved `remoteHost`.
- The switch is on.
- The request has exactly one `Tailscale-User-Login` header, and its value is the saved
  `remoteLogin`. The comparison ignores letter case.

The server answers each other remote request with status 403. The body names the first
check in the list that failed:

| Failed check | Body |
| --- | --- |
| The Host, or no saved `remoteHost` | `invalid host` |
| The switch | `remote access is off` |
| The login, or no saved `remoteLogin` | `remote access needs the Tailscale login of Settings` |

Thus a request for another host gets `invalid host`, whatever the switch is.

A remote WebSocket upgrade also needs the Origin `https://` with the Host of the same
request. Thus an HTTP page of the same host cannot connect. The content security policy
of a remote page also takes its WebSocket origin from the Host of its request. A change
of the settings during a request thus cannot admit the origin of another host.

Tailscale Serve selects its backend by the TLS server name, and it keeps the Host that
the client sent. A client in the tailnet can thus send a loopback Host through the
proxy. Tailscale Serve sets `X-Forwarded-Host` on each request that it forwards, so the
server does not handle such a request as local. This applies also while remote access
is off.

Tailscale Serve removes each `Tailscale-User-Login` header that the client sent, and it
sets its own header for a user device of the tailnet. A request that comes through the
HTTP proxy of Tailscale Funnel from the internet has no login, so the server rejects
it.

A remote page uses the same UI and the same operations as a local page. On an HTTPS
page, the UI connects with `wss://`. The content security policy of a remote page names
the secure WebSocket origin of the remote host instead of the loopback addresses.

#### Setup with Tailscale Serve

bbflow does not start, change, or stop Tailscale Serve. The user runs
`tailscale serve` for the port of the server. See [REMOTE.md](REMOTE.md) for the setup
procedure, the Tailscale commands, and the solutions to problems.

#### Limits

- Remote access admits one host name and one Tailscale login.
- The server has no password and no TLS of its own. Tailscale supplies the encryption
  and the user identity.
- Each device where that Tailscale user is signed in can run commands as the user of
  the server. A lost device needs removal from the tailnet.
- The checks do not authenticate local programs. A local program can send the same Host
  and header to the loopback port. Such a program can already use the loopback host.
- A device with a Tailscale tag has no login, so the server rejects its requests.
- A login with characters outside printable ASCII cannot be saved.
- **Open in browser** and **Show in Finder** act on the computer of the server, not on
  the remote device.
- `bbflow ui`, the menu bar, and the server start message use the `localhost` URL only.
- The web UI loads its files and its WebSocket connection from the root of the host.
  Thus it does not work below a path of the proxy.
- Another application at a path of the same HTTPS host and port has the browser origin
  of bbflow. Its scripts can use bbflow as the signed-in user. The remote host needs an
  HTTPS port that serves only bbflow.
- Tailscale Serve forwards to a port number. When the server
  [selects another port](#port-selection), the address reaches the program that holds
  the earlier port.
- A reverse proxy that sets none of the proxy headers makes its requests with a loopback
  Host local. The HTTP proxy of Tailscale Serve sets them.
- A TCP forwarder, such as `tailscale serve --tcp` or `tailscale funnel` with
  `--tls-terminated-tcp`, adds no headers. The server cannot tell its requests from
  local requests, also while remote access is off. The remote access settings give no
  protection for a port that such a forwarder exposes.
- The checks with a real Tailscale Serve proxy used one Mac with Tailscale 1.104.7 and
  one iPhone. No check used a real Funnel request, a device with a tag, or another
  reverse proxy. No check of the switch used a real Tailscale Serve proxy. See
  [Checks of the server and the menu bar](#checks-of-the-server-and-the-menu-bar).

### macOS menu bar

On macOS, each server has a menu bar icon. Its menu has **Open UI** and **Quit
bbflow**. A separate companion process shows the menu, so a menu failure does not stop
the server or its sessions.

#### Companion start

Each new server launches a menu companion on macOS. No command option turns it off.
Builds that set the link-time variable `main.menuBar` to `off` launch no companion.
Only automated tests use that setting. A repeated start keeps the existing server and
its menu. Restart replaces both processes.

#### Menu items and labels

The menu contains **Open UI**, a separator, and **Quit bbflow**. The Quit bbflow label
shows the running version, such as **Quit bbflow (0.0.5)** or **Quit bbflow (dev)**.
Preview builds can set a version label at build time, such as **Quit bbflow (0.0.5
dev-1af9)**. Open UI calls the same verified home-page opener as the CLI.

For an instance directory that is not the default of the build, the label shows an
instance tag in place of the version, such as **Quit bbflow (demo-1a2b3)**. The tag is
the folder name without a leading `.` and `bbflow-`, then the first 5 hexadecimal digits
of the SHA-256 hash of the canonical path. Thus folders with the same name in different
checkouts get different tags. The tooltip of the icon also shows the tag.

#### Icon

The build renders the menu icon from `web/src/bbflow.svg` and embeds it in the
executable. The icon shows the `b>` prompt monogram and uses macOS template coloring,
so it ignores the logo colors. The 44-pixel PNG adds a 4-unit margin around the 32-unit
viewBox. It renders an anti-aliased mark of about 15.5 by 13 points inside the 22-point
status item.

#### Quit

Quit retains the connection information verified when the companion starts. It
reconnects to that endpoint and verifies the original server identity on the shutdown
connection, without rereading `server.json`. It requests graceful shutdown and waits for
the server's lifetime pipe to close. Missing or replaced connection files do not prevent
Quit. A replacement instance, including one reusing the original port, cannot be stopped
by an old menu.

bbflow accepts one menu action at a time. During shutdown, the menu shows
**Quitting bbflow…**. If an action fails, the menu shows a retry label and writes
diagnostics to the server log. Actions run outside the native UI thread.

#### Companion process

The server owns an inherited pipe to its menu. On normal shutdown it finishes session
cleanup and closes SQLite, closes the pipe, waits for the companion, then releases the
archive lock. A companion that does not exit within three seconds is killed through its
original process handle. Server crashes also close the pipe and remove the icon. This
does not prove that agent processes from the crashed server stopped.

The companion verifies its parent before entering the AppKit event loop. It requires a
logged-in macOS desktop. A failed or killed companion does not stop the server or its
sessions.

#### Limits

- The server does not automatically relaunch the companion. To restore it, restart the
  server.
- There are no native notifications, login items, settings, or global shortcuts.
- No protocol or storage format change was needed.

## Web client

The web UI is one page in a browser tab. A sidebar lists the projects and their
sessions. The main area shows one session: its terminal, its message editor, and an
optional workspace pane. Each tab has its own selected session, and tabs can share a
session. A window of 700 pixels or less uses the [mobile layout](#mobile-layout).

### Page and connection

The UI renders titles, errors, and recorded output as text. It never treats them as
HTML. Each tab has its own selected session. Tabs can share a session. Every tab can
type and send messages. A session terminal keeps its size. See
[Terminal size](#terminal-size).

The browser favicon uses the same `b>` prompt monogram as the macOS menu bar. The
letter uses dark slate in light appearance and off-white in dark appearance, beside a
green prompt chevron. iOS ignores SVG icons for a web app on the home screen. For it,
the page links `/assets/apple-touch-icon.png`. The build renders this 180-pixel PNG
from the same logo with a 4-unit margin. It has an opaque mid-gray tile, so that it
stays visible on light and dark wallpapers. It uses the dark-appearance logo colors. iOS
saves the icon when the user adds the page, so an earlier home screen icon stays until
the user adds the page again. The visible product name is bbflow. The sidebar shows it
as text at the top left, without the logo.

Server start and repeated start print a clickable `http://localhost:PORT/` URL without
opening a browser. `bbflow ui` and the **Open UI** menu item open the home page of the
verified server at the same URL. See
[COMMANDS.md](COMMANDS.md#open-the-web-ui).

The UI checks every WebSocket greeting against `/client-config`. A changed server
requires a reload using its current URL. A content security policy restricts scripts
and network access to the origin of the page and blocks framing. Terminal libraries are
served locally. See [browser access](PROTOCOL.md#browser-access) for the Host, Origin,
and caching rules.

The calls of a tab share one WebSocket connection. See
[Shared connection](PROTOCOL.md#shared-connection). A browser delays each new
connection while other connections to the same server open. One connection avoids this
delay for a burst of calls, such as the reads of Home.

- The tab opens the shared connection at its first call. After a loss, the next call
  opens a new one.
- A lost connection fails each call that waits for a reply. The tab does not send a
  call again.
- While calls wait, the tab sends a ping every 5 seconds. After a call or a ping, a
  connection without a message for 10 seconds counts as lost. This limit is below the
  response limit of a call, so a silent connection ends before its calls time out one
  by one. A canceled call expects no reply, but a ping always expects one.
- A call without a reply fails at its response limit, which is 12 seconds for most
  operations. The tab then sends a cancel for it. A canceled search sends a cancel too.
- A terminal, a side terminal, the status watch, and a draft watch each keep a
  connection of their own. A file view and an upload also use a connection of their
  own, because their messages can be large.

### Page messages

The page has no general message banner. Each message shows next to the item that it is
about:

- A start warning from the server, such as a base fetch that failed, shows as
  **⚠ Start warning** at the end of the subtitle line. Its tooltip gives the text. A
  click also shows the text. The page keeps the warning of each session until the page
  reloads. bbflow does not record it.
- A lost connection, an end with an error, and a stop without effect show in the hint
  below the terminal. An error hint is red. **Reconnect** shows next to the hint. A
  screen reader announces these hints from a status region, because the focus can stay
  in the terminal.
- When the session changes while the Continue dialog is open, the dialog stays open. It
  tells why it cannot start a terminal and disables its start button. When continuation
  is available again for the same latest run, the reason goes and the button comes back.
  After a server restart, the dialog shows the restart message in place of the reason,
  and the button stays off until the page reloads.
- A handoff folder that is not available shows in the status line of the message editor.
- A failed list refresh shows above the session list, because the list can then be out
  of date. A failed connection at page load shows there too. [Home](#home) shows the
  same text at its top, because Home can show while the sidebar does not. After a
  server restart, the restart bar replaces the text in both places.
- An update in progress and a server restart show in a bar at the top of the main area.
  The update bar follows the update state of the status watch in each view. Thus a
  failed update removes it, and the **Updates** card of Settings shows the failure. A
  restart replaces the update bar. The restart bar has **Reload page**.
- After **Copy session ID** or **Copy workspace path**, the More actions button or the ⋯
  button of the session row shows **Session ID copied** or **Workspace path copied** as
  its tooltip for a short time. A list refresh keeps the tooltip on the new ⋯ button.
- After **Copy folder path**, the ⋯ button of the project shows **Folder path copied**
  as its tooltip for a short time. A list refresh keeps it on the new button. See
  [the project menu](#project-menu).
- The ⋯ button of the file header shows the result of a file menu item as its tooltip.
  See [the file menu](#file-menu).

A failed action that has no such place shows an error toast at the right, below the
toolbar. The toast names the action and the session, for example
`Could not archive “Fix links”.`, and gives the reason. It stays until the user closes
it. The page keeps the three newest toasts.

Archive, restore, stop, and worktree removal show no confirmation. The list, the status,
and the subtitle line show the result. Project removal asks first. See
[the project menu](#project-menu). A stop from the sidebar asks first while a session to
stop is running or a family member creates its worktree. See
[Stop from the sidebar](#stop-from-the-sidebar).

### Mobile layout

A window width of 700 pixels or less selects the mobile layout. The width selects it,
not the device. Thus a narrow window on a desktop computer uses it too. The page keeps
the height of the window and shows one part at a time:

- The sidebar is a drawer above the main area.
- The [view switch](#view-switch) below the toolbar shows the session or one view of
  the workspace pane. A wider window with a main area narrower than 1187 pixels has the
  same switch. See [Pane width](#pane-width).
- The toolbar has one row.
- On a phone, the message editor is a pop-up. See
  [message editor in the mobile layout](#message-editor-in-the-mobile-layout).
- Each text field has a font size of 16 pixels, also the search field of Changes and
  Files. iOS zooms the page when a text field with a smaller font gets the focus, and
  it keeps that zoom.
- In Changes and Files, the rows of the file list are higher. A view narrower than 560
  pixels shows the list and the file view one at a time. See
  [file list in a narrow pane](#file-list-in-a-narrow-pane).

A wider window uses the regular layout. A change of the width changes the layout at
once and keeps the selected session and the shown view.

#### Sidebar drawer

- The toolbar button at the left of the session title opens the drawer. The open
  drawer covers this button.
- A click outside the drawer or Escape closes the drawer. An open row menu or dialog
  takes Escape first.
- Command-B opens and closes the drawer on macOS.
- The open drawer takes the keyboard focus. The row of the selected session gets it, or
  else the drawer. The main area under the drawer takes no focus and no input.
- When the drawer closes, the focus goes back to the control that had it before. If that
  control is gone, the toolbar button gets the focus.
- The drawer closes when a session, Settings, or [Home](#home) opens.
- The drawer is closed after a page load and after a change to the mobile layout.
- The drawer has a width of 86% of the window, at most 330 pixels. The sidebar divider
  is not available.
- The state of the drawer is separate from the visibility of the sidebar in the regular
  layout.

#### Toolbar in the mobile layout

The toolbar has one row: the sidebar button, the title with its status and subtitle
line, the search icon, and **More actions**. **Continue in new terminal** moves to the
top of the [More actions menu](#more-actions-menu). When a new terminal cannot start,
the menu shows the reason below the disabled item.

The toolbar stays at the top of the main area when the main area scrolls. It has an
opaque background. A Home Screen web app on iOS blurs the page content below the status
bar. It does not blur a bar that stays at the top and has an opaque background. Thus
the session title stays sharp.

A control that gets the focus scrolls to a position below the toolbar. A More actions
menu that is higher than the space below the toolbar scrolls.

#### Message editor in the mobile layout

- The [message editor](#message-editor) has the [layout and size](#layout-and-size) of
  a wider window.
- The session keeps a minimum height of 340 pixels for its terminal and its editor. In
  a lower window, the main area scrolls.

On a phone, the editor is a pop-up. A phone is a device whose main pointer is a finger,
in the mobile layout. These rules apply there to a session with a terminal:

- The editor is hidden, and the terminal gets its height.
- The **✎** button at the end of the [terminal keys](#terminal-keys) opens the editor.
  The editor then covers the terminal and the terminal keys, and its text has the
  focus. The text field uses the height of the pop-up. With the on-screen keyboard,
  the pop-up ends above the keyboard.
- While the pop-up is open, the terminal pane below it is inert. Its controls, such as
  the terminal and the terminal keys, get no focus and send no input.
- The **✕** button of the pop-up closes it. The draft stays. The focus leaves the
  editor, so the on-screen keyboard goes away.
- After a send that reached the terminal, the pop-up closes. After a send with a
  problem, it stays open and shows the problem.
- The pop-up closes when an action shows a terminal or leaves the session view. These
  actions are an open of a session, also of the session that the view shows,
  **Continue in new terminal**, a change of the shown terminal, **Show in terminal**
  of the Messages view and of the Search view, and an open of Settings.
- The **＋** menu of the pop-up can be higher than a low pop-up. It then shows above
  the top of the pop-up and above the toolbar. The attached files scroll in a box of
  30% of the height of the pop-up.
- The **✎** button has a mark while the editor holds text, a file, or a draft that
  waits for a check of the terminal.
- A draft session has no terminal. Its editor stays below the form.
- A start of a draft can keep its message in the editor. See
  [Message at the start](#message-at-the-start). The terminal then shows, and the
  editor is hidden with that message. The mark on **✎** shows that the message waits.

#### On-screen keyboard

The on-screen keyboard of a phone covers the lower part of the window. The browser
keeps the height of the page. Without a change, it scrolls the page to show the control
with the focus, and the toolbar leaves the window. Thus the page follows the keyboard:

- While the keyboard shows, the page has the position and the height of the visual
  viewport. That is the part of the window above the keyboard. The toolbar stays at
  the top.
- The page hides the [view switch](#view-switch) and the bar above the session
  terminal while the keyboard shows. Their space goes to the shown view.
- The session has no minimum height while the keyboard shows.
- A touch device is a device whose main pointer is a finger. On a touch device that is
  not a phone, the page hides the message editor while the session terminal has the
  focus. Its space goes to the terminal, so the user sees more rows while the user
  types there. A tap on one of the [terminal keys](#terminal-keys) keeps the focus, so
  the editor stays hidden.
- There, the editor shows again when the terminal loses the focus, for example when
  the user closes the keyboard. The **✎** button of the terminal keys shows the editor
  and keeps the keyboard. A phone has the
  [pop-up editor](#message-editor-in-the-mobile-layout) instead.
- The sidebar drawer also ends above the keyboard.
- When the keyboard goes away, the page uses the full window again.

The page finds the keyboard from the visual viewport of the browser. A keyboard shows
when the visual viewport is 150 pixels or more lower than the layout viewport, and the
page has no pinch zoom. This rule applies at each window width, not only in the mobile
layout.

A terminal keeps its PTY size while the keyboard shows. The view sends no resize
request. A new size at each change of the keyboard would make the terminal application
draw its screen again, and the recording keeps that output. The session terminal always
keeps its size, see [Terminal size](#terminal-size). The rules below apply to the
session terminal whenever its area is smaller than the terminal, and to the
[side terminal](#side-terminal) while the keyboard shows.

- The view is lower than the terminal and shows a part of its rows.
- The view shows the last rows of the terminal. When the cursor is above them, the
  cursor row is the last shown row.
- The shown part follows the cursor after each frame and each cursor movement.
- A [finger drag](#touch-scroll-in-a-terminal) moves the shown part to other rows.
  Then the shown part stays after a frame and a cursor movement, because many
  terminal applications write output and move the cursor all the time.
- Typed input in the terminal shows the cursor row again. A change of the keyboard
  does this too, and a new PTY size from another view. A drag back to the position of
  the cursor row also starts to follow the cursor again.
- When the view gets higher and its shown part moves to the last rows, the view
  follows the cursor again.
- A jump to a sent message or to a result of Search history shows the row of the jump
  first. When that row is in the last rows, the view shows the last rows. Then the
  shown part stays, as after a drag. **Latest output** shows the cursor row again.
- When the keyboard goes away, the side terminal shows all rows. Then it asks for the
  size that fits, as before.

An open of a session terminal makes the keyboard go away before its first fit. See
[Size of a session view](#size-of-a-session-view).

#### Terminal keys

The on-screen keyboard of a phone has no Esc, Tab, Ctrl, or arrow keys. A terminal
application needs them, for example to move in a list of choices. Thus a row of keys
shows below the session terminal and below the [side terminal](#side-terminal). The row
shows when the main pointer of the device is a finger, at each window width. A
computer with a mouse or a trackpad does not show it.

| Key | Input |
| --- | --- |
| **Esc** | Escape |
| **Tab** | Tab |
| **⇧Tab** | Shift+Tab |
| **Ctrl** | Control with the next typed character |
| **←** **↑** **↓** **→** | The arrow keys |
| **⏎** | Enter |

- A key sends the same bytes as that key of a keyboard. The arrow keys follow the
  cursor key mode of the terminal application.
- The keys of a row go to the terminal above the row. They are user input.
- A tap sends its key when the finger goes up. A tap does not move the focus. Thus the
  on-screen keyboard stays shown or hidden, and the focus can stay in the message
  editor. With the keyboard hidden, the terminal keeps its full height while the user
  answers a list of choices.
- A held arrow key repeats. The first repeat comes after 400 milliseconds, and each
  next repeat after 80 milliseconds. The release then sends no other key. A hold that
  ends without a release on the key has no effect on the next tap.
- **Ctrl** applies to the next typed character: **Ctrl**, then `c`, sends Ctrl+C. It
  works for the letters from `a` to `z` and for `@`, `[`, `\`, `]`, `^`, `_`, `?`, and
  a space. Other typed data stays as it is, also a letter outside ASCII. **Ctrl** shows as pressed until that character, a second
  tap on **Ctrl**, or a tap on another key of the row.
- A tap on **Ctrl** gives the focus to the terminal, so that the on-screen keyboard
  shows and the character goes to the terminal.
- The keys are off while the terminal takes no input, for example for an ended
  terminal. The row keeps its place, so the terminal keeps its size.
- The row of the session terminal has one more button at its end, **✎**. It gives the
  focus to the [message editor](#message-editor), so the on-screen keyboard shows or
  stays, and the typed text goes to the editor. It is not a key of the terminal, so
  it sends no input and stays on for an ended terminal. On a phone, it opens the
  [pop-up editor](#message-editor-in-the-mobile-layout).
- On a touch device that is not a phone, the **✎** button takes the focus from the
  terminal while the text of the editor is off. Then the editor shows with its other
  controls, and the keyboard goes away.
- As with typed input, a key shows the cursor row again after a
  [finger drag](#touch-scroll-in-a-terminal).

#### Limits

- The boxes of a draft scroll in the space above the message editor when that space is
  too low for them. The editor stays at the bottom of the view.
- A window wider than 700 pixels keeps the higher toolbar and the font size of 14
  pixels of the regular layout. On a phone in landscape orientation, the part above
  the keyboard can be lower than the toolbar and the editor together. Then the main
  area scrolls. iOS also zooms such a page when a text field gets the focus.
- The mobile layout does not change the sizes of the buttons. Some buttons are smaller
  than a finger, for example the buttons of the bar above the terminal.
- The editor grows with its text only in a browser with the CSS property
  `field-sizing`. In another browser, it has a fixed height of 3 lines.
- The [terminal keys](#terminal-keys) have a fixed set. The row has no Alt key, no
  function keys, and no Page Up or Page Down. **Ctrl** does not apply to a digit or to
  a key of the row.
- The terminal keys take the height of one row from each terminal on a touch device,
  also for an ended terminal.
- A touch screen of a computer whose main pointer is a mouse gets no terminal keys.
  Its message editor stays shown with the on-screen keyboard.
- The terminal keys were checked only in Safari on an iPhone simulator, and only with
  the on-screen keyboard hidden.
- The rule that hides the message editor, the **✎** button, and the pop-up editor of a
  phone were checked only in Chrome with a simulated keyboard state. No check used a
  real on-screen keyboard.
- On a phone, a pending draft from another view shows only as the mark on **✎**. The
  pop-up does not open by itself for it.
- On a phone, the status of a start that keeps the message in the editor shows only
  in the pop-up.
- The **＋** menu of the pop-up was not checked with a viewport lower than 260 pixels.
  The close of the pop-up for **Show in terminal** of the Search view was not checked in
  a browser. It uses the function of **Show in terminal** of the Messages view.
- A pinch zoom while the keyboard shows gives the page the full window height again.
- The keyboard rules were checked only in Safari on an iPhone simulator. See
  [Checks of the side terminal and the workspace pane](#checks-of-the-side-terminal-and-the-workspace-pane).
- A phone in landscape orientation is usually wider than 700 pixels and uses the
  regular layout.
- A phone reaches the server only through [remote access](#remote-access), which is
  off by default.

### Sidebar

The sidebar lists the saved projects. Under each project, it shows the most recent
sessions in groups. [Pinned](#pinned-sessions) comes first, above the projects. The
sidebar also has a search box, and a bottom row with **＋ Project**, **Archived**,
**Usage**, and **Settings**.

#### Projects and groups

- The sidebar lists saved projects and groups sessions, including drafts, through
  `project-list` and `session-list`.
- **Pinned** comes first when it has families. Projects then appear in name order. The
  order ignores the case of ASCII letters only. For example, **alpha** comes before
  **Beta**, but **Étoile** comes before **éclair**. Groups can be collapsed in each view.
- With no projects and no sessions, the sidebar shows **No projects yet. Click ＋
  Project to add a folder.**
- A group lists [session families](#session-families): a top-level session and its
  sub-sessions count as one family.
- Each group shows its 5 most recent families. **Show more** below a group shows 5 more
  of its families. It has no upper limit.
- A reply holds at most 100 families, plus the family of the selected session. See
  [`session-list`](PROTOCOL.md#session-list) for the exact rule. Thus the
  list reads the 5 most recent families of 20 groups in each request.
- It reads the families after the first 5 of a group in separate windows of at most 100
  families.
- When the group then shows all of its families, the keyboard focus moves from **Show
  more** to its last session.
- The list and Archived keep separate group sizes until reload.
- The family of the selected session stays in its group, even when it is older than the
  other families that the group shows.

#### Sidebar width

A vertical divider on the right edge of the sidebar changes its width. Drag it with a
mouse or touch. Or focus it and use Left/Right to resize. Use Home/End to reach the
limits. A double-click restores the default width. The width stays from 240 to 480
pixels, and the main area keeps at least 400 pixels.

The default width grows with the window, so a large monitor shows more of each session
title:

| Window width | Default sidebar width |
| --- | --- |
| 701 to 950 pixels | 240 pixels |
| 951 to 1390 pixels | 278 pixels |
| 1391 to 1799 pixels | 20 percent of the window width |
| 1800 pixels or more | 360 pixels |

The toolbar button at the left of the session title hides or shows the sidebar.
Command-B does the same on macOS. Ctrl+B stays available to terminal programs. Width
and visibility stay with the browser view across session switches and reset on reload.
In the [mobile layout](#mobile-layout), the sidebar is a drawer and the divider is not
available.

#### Sidebar search

Server-side search matches project names and paths, or session titles, workspaces, and
IDs, before the group limits. A match of a sub-session also shows its top-level session
as context. It uses SQLite's case-insensitive ASCII matching and treats wildcard
characters literally. This UI does not search message or terminal
contents. Each refresh reads the most recent sessions again, so a change of
[recency](#recency) can move a session into or out of the shown part of a group.

#### Refresh and selection

- The list refreshes every five seconds while visible. It also refreshes when the
  status watch reports a terminal start or end, or a title change. There is no manual
  refresh control.
- Project names are plain text. The small arrow expands or collapses a group.
- Each project's **＋** creates and selects a new draft entry. A click on an existing
  entry reopens it by session ID. The URL keeps that ID as `/sessions/<id>` through
  reload and launch.
- The bbflow name in the sidebar opens [Home](#home), the page at `/`. Home also opens
  when no session is selected, for example after the archive of the selected session.

The browser tab title shows the session or draft name. Settings shows `Settings`, and
the home page shows `bbflow`.

#### Open of a session

An open shows a session in the view. It is an action, so the buttons of the page are off
while it runs. See [Editor during an action](#editor-during-an-action). The session rows
are the exception:

- The session rows of the sidebar and of [Home](#home) stay on during an open that only
  reads the session. Such an open comes from a session row, from the address of the
  page, from **Reconnect**, or from the choice of another terminal of the session.
- A click on a session row during such an open replaces the open. The earlier open stops
  and shows no error. The view shows the session of the last click.
- A replaced open of a draft does not show its form, and it reads no workspace.
- When the view selects a session, the form of another draft hides at once. The form
  and **Start session** thus always belong to the selected session, also when the open
  of that session fails or is replaced.
- When the open of the page address is replaced, Home does not show while the later
  open runs. Home shows if that open ends without a session. It does not wait for the
  reply to the replaced open.
- A click on the row of the session whose live terminal the view shows starts no open.
  The drawer closes, and the terminal gets the focus. The other parts of the view
  continue to load.
- The session rows are off during each other action. This applies also to **Start
  session**, to a new terminal, and to a jump from the Messages view or from Search
  history.
- The action of an open ends when the terminal of the view connects, or when the form
  of a draft shows. The terminal list, the draft of the message editor, and **Handoff
  prompt** load after that. The buttons of the page are on while these parts load.
- The check of the workspace of a draft also continues after the action. **Start
  session** is off until the check ends. A save of an edit waits for the check. A draft
  without an unsaved edit does not, so the view can leave it during the check.

#### Stop from the sidebar

The row menu of a session can stop that session. The row menu of a top-level session
can also stop the whole family. A dialog asks first only while a session to stop is
running, or while a member of the family creates its worktree. The stop items are the
last items of the row menu, below a line. The line shows only while an item shows above
it and a stop item shows below it. Archived has no stop items, because archived sessions
have no live terminal.

- **Stop session** shows while the session of the row has a live terminal. Top-level
  sessions and sub-sessions have it. It stops that session only. The other sessions of
  its family continue.
- **Stop family** shows on a top-level session while one of its sub-sessions has a live
  terminal. It stops the members with a live terminal together, also the top-level
  session. See [session families](#session-families).
- While only the top-level session of a family is live, **Stop family** does not show.
  It would then stop only what **Stop session** stops.
- Each item first reads the session or the family from the server. The read also finds
  a family that another view pinned or unpinned, and a family that moved to Standalone
  after a project removal. When no session to stop has a live terminal then, the list
  refreshes and nothing stops. A session that another view archived has nothing to
  stop.
- A family stop includes the members that are live at the time of the read. If the
  sub-sessions ended after the menu opened, it includes only the top-level session.
- A dialog asks first when the read finds a running session to stop. A running session
  had a screen change in the last 10 seconds, so its agent can still work. The view may
  not show that session.
- When each session to stop is idle, the stop runs at once, without a dialog. An error
  then shows in an error toast.
- **Stop this session?** names the running session. **Stop this family?** lists each
  member with a live terminal. The line of a running member ends with **Running**.
- A member that creates its worktree has no terminal yet, and it shows as running. Thus
  its family stop asks first. The dialog names it below the list, and it does not stop.
- **Stop family** stops only the members of the read, which the dialog lists. A member
  that starts a terminal later continues.
- Each stop is the same as **Stop session** in the toolbar. Side terminals continue. The
  history of each session stays.
- After the stop, the dialog closes, and the list shows the ended statuses. An error
  shows in the dialog, and the dialog stays open.
- While the stop runs, the dialog stays open. Its ✕ button is disabled, and Escape does
  not close it. The server can wait up to 10 seconds for the terminals to end.
- A browser can still close the dialog while the stop runs, for example after a second
  Escape. An error then shows in an error toast. The focus of a keyboard user returns
  to the ⋯ button after the stop.
- After a choice with the keyboard, the focus returns to the ⋯ button of the row. This
  applies after the stop, after a cancel of the dialog, and when no dialog opens. If the
  row has no ⋯ button then, the focus goes to the search box.

#### Bottom row

Below the list, a row holds **＋ Project**, **Archived**, **Usage**, and **Settings**.
In a narrow sidebar, **Usage** and **Settings** go to a second line together. **Usage**
opens the [Usage dialog](#usage-dialog), and it shows only when a tool with a
[usage check](#usage-limits) is on. A newer release or a failed update shows as a
[dot on Settings](#dot-on-settings). The instance directory shows below the row. The
sidebar shows the server connection only while the server is unavailable.

#### Limits of the sidebar

- [Stop from the sidebar](#stop-from-the-sidebar) asks first only for a session that
  shows as running. An idle session can still work, for example in a command that does
  not change the screen. It can also wait for an answer. A stop from the sidebar ends
  such a session without a dialog. See [Session status](#session-status).

### Home

Home is the page at `/`. Its toolbar title is **Home**. Home shows the **＋ New
session** menu and the sessions of all projects that have a live terminal. These
sessions are in the groups **Running** and **Idle**. A row shows the latest sent message
of its session, and a mark when the session has an unsent message.

#### New session menu

- **＋ New session** opens a menu with one item for each saved project, in the order of
  the sidebar. A long menu scrolls.
- An item creates a draft in its project and opens the draft, as **＋** beside the
  project does. See [Refresh and selection](#refresh-and-selection).
- Without a project, a **＋ Project** button takes the place of **＋ New session**. It
  opens the Add project dialog.
- Without a project and without a live session, Home shows **No projects yet.** in
  place of the groups. A session of a removed project stays live, so Home can show rows
  without a project.
- The buttons of Home are off while an action runs, as the buttons of the sidebar are.
  This applies to **＋ New session**, **＋ Project**, and each row. The rows stay on
  during an open of a session. See [Open of a session](#open-of-a-session).

#### Groups of Home

- **Running** lists the sessions with the status `running`. **Idle** lists the sessions
  with the status `idle`. See [Session status](#session-status). Home does not list a
  draft or an ended session.
- Each group heading shows the number of its sessions. A group without a session shows
  only its heading, with **0**. Thus Home shows both headings when no session has a
  live terminal.
- Home shows no text on the meaning of a status. The tooltip of a status icon gives it,
  as in the sidebar, and `docs/GUIDE.md` explains it.
- The status watch supplies the status, as for the sidebar. A status change moves a row
  to the other group at once.
- **Running** sorts its rows by title. **Idle** shows the session with the latest
  [recency](#recency) first. Thus a row keeps its place while its session writes output.
- A change of the rows keeps the button of each session. Home moves as few buttons as
  possible. Thus the main area keeps its scroll position.
- A click on a row opens the session.

#### Rows of Home

A row has these parts:

| Part | Contents |
| --- | --- |
| Status icon | The [sidebar icon](#status-in-the-sidebar) of `running` or `idle`, with the status text of the sidebar as its tooltip. |
| Title | The session title, or **Untitled session**. |
| Time | For an idle session, the time since the update time of the session list, such as **12 min**. The tooltip shows **Last used** and that date and time. A running session shows no time. |
| Place | The project name, the tool of the latest terminal, and **worktree** for a managed worktree. A sub-session adds **↳** and the title of its top-level session. A session without a saved project shows its workspace in place of the project name. |
| Latest message | The text of the latest sent message on one line, and its age, such as **5 min ago**. A message without text shows the number of its attachments. A session without a sent message has no such line. |
| **Unsent message** | A mark for a saved draft that has text or attachments and is not pending. |

A time shows in one unit: **<1 min**, minutes below 1 hour, hours below 1 day, and then
days. The times change while Home shows.

In a main area of 560 pixels or less, the latest message takes at most two lines, with
its age below.

#### Data of Home

- The session list supplies the title, the project, the worktree, and the update time
  of each row. The update time is the [recency](#recency) of the session.
- The sidebar list holds only the most recent families of each group. For a live
  session outside that list, Home reads `session-config`.
- A live session that leaves the sidebar list keeps its row. The row shows the data of
  that list, without the update time.
- A row of a sub-session shows the title of its top-level session. When that session
  has no live terminal and the list does not hold it, Home reads `session-config` for
  it. That session does not become a row.
- For each row, Home reads `composer-sent` for the latest sent message and
  `composer-draft` for the saved draft. A row also reads `session-terminals` for the
  tool, until one reply gives the terminals. Before that reply, the row shows the tool
  of the launch.
- Home reads this data when Home opens, and for a row when its status changes. A hidden
  Home reads nothing, also when a reply arrives after Home hides.
- Home shows a message only as plain text.

#### Unavailable server on Home

- When the page cannot read the session list, Home shows the text of the
  [failed list refresh](#page-messages) above **＋ New session**. The rows can then be
  out of date, so Home shows the groups dimmed. The next list read that succeeds
  removes the text.
- After a failed connection at page load, Home shows only the text of that failure.
  The page shows Home for each address then, because no session and no Settings can
  open.

#### Limits of Home

- A message that another view sends shows on Home at the next status change of its
  session, or when Home opens again. A draft that another view saves shows at the same
  times.
- A live session outside the sidebar list shows no idle time.
- Without the status watch, Home lists only the live sessions of the sidebar list.
- When a read of the row data fails, the row keeps its earlier data. Home shows no
  error for it.
- Home has no actions for a row. Stop, pin, and archive stay in the sidebar and in the
  session.
- Home does not show drafts, ended sessions, or usage limits.

### Session families

A session can have sub-sessions. A parent and its sub-sessions form a family, and the
sidebar shows the family together. The link only organizes the list. A sub-session
inherits no history, draft, or settings from its parent.

#### Family rules

- A sub-session belongs to one top-level session, its parent.
- A family has one level: a sub-session cannot have sub-sessions.
- `sessions.parent_id` keeps the parent, or NULL for a top-level session.
- The parent is set when the sub-session draft is created, and it does not change, so
  families form only through **New sub-session**.
- Sessions from before families stay top-level sessions.
- Each session keeps its own terminal, status, and lifecycle. **Stop session** stops
  one session only. **Stop family** in the row menu of the top-level session stops the
  live members of a family together. See [Stop from the sidebar](#stop-from-the-sidebar).
- The sidebar is the only place that shows the family of a session. The toolbar of a
  sub-session is the same as the toolbar of a top-level session.

#### Family rows in the sidebar

- The sidebar shows a family as the row of the top-level session, then the rows of its
  sub-sessions in creation order. A family is always open.
- A guide line goes from the parent to each sub-session and ends at the last one.
- A family shows its first 5 sub-sessions. Then **Show N more** ends the guide line. It
  shows the other sub-sessions in this view until reload, and the keyboard focus moves
  to the first of them.
- A search shows every matching sub-session, and a selected sub-session always shows.
- The latest [recency](#recency) of any member in the list gives the position of the
  family.
- The tooltip of the status icon of a sub-session tells where it works: **parent
  workspace**, **own worktree**, **own folder**, or, for a draft, **new worktree**.
- A ⑂ mark after the title shows an own worktree or a draft for a new worktree.
- A context row shows a top-level session that is not in the list itself, at reduced
  contrast. It is the parent of a match, or a session from the other collection, such
  as a parent that is not archived in Archived.

#### New sub-session

**New sub-session** in the row menu of a top-level session, or in the More actions menu,
creates a sub-session draft. The draft takes the project of its parent. On a
sub-session, the menu item is **New sub-session in this family**: it adds a draft to the
same parent. A session without a saved project cannot get a sub-session. The draft
offers two workspaces:

- **Parent workspace** starts the sub-session in the current workspace of its parent.
  Both sessions then change the same files. This choice needs a parent whose first
  terminal started. Before that, the parent has no launch workspace, even after a launch
  that stopped early. The sub-session gets no worktree record.
- **New worktree** creates a managed worktree from the project folder. The default base
  is the current branch of the managed worktree of the parent, or its commit when that
  checkout is detached. Thus the base has the commits of the parent, even after it
  switched branches. Without a parent worktree, the default is the default Git base.
  Uncommitted changes of the parent are not copied.

In a Git project, the Settings worktree default selects **New worktree**. Otherwise the
draft selects **Parent workspace**. The form says that, in the parent workspace, both
sessions change the same files. For example, a review-loop reviewer runs
`gh pr checkout --detach`. In the parent workspace, that command would change the
checkout of the implementer, so such a reviewer needs **New worktree**.

#### Request and storage rule

A request for a sub-session draft names a session. For a top-level session, that session
becomes the parent. For a sub-session, the parent of that sub-session becomes the
parent, so the new draft is a sibling. The draft takes the project of the family. The
request fails for a missing session, for a family without a saved project, and for an
archived parent. The store also keeps the storage rule: the parent of a sub-session is a
top-level session of the same project that is not archived. Removal of a project moves
the whole family to Standalone.

#### Archive and restore of a family

Archive and restore follow the family:

- Archive of a top-level session with sub-sessions first shows the members in a dialog.
  It then archives the whole family. Every member must be stopped first. The view sends
  the sub-sessions that it listed. If the family has other sub-sessions at that time,
  bbflow archives nothing, and the dialog shows the new members. An archive without the
  dialog confirms no sub-sessions, so a new sub-session also stops it. The view then
  shows the dialog with the current members.
- Archive of a sub-session archives only that session. Archived then shows it under its
  parent as a context row.
- Restore of a top-level session also restores all of its archived sub-sessions, also a
  sub-session that was archived alone before.
- Restore of a sub-session also restores its archived parent.

### Pinned sessions

A pin keeps a top-level session and its sub-sessions at the top of the sidebar.
**Pinned** lists the pinned families of all projects, above the project groups. A
pinned family shows only there. The pins are in SQLite, so every view shows the same
pins.

#### Pin action

- **Pin** is in the row menu of each top-level session outside Archived. It is also in
  the More actions menu of the toolbar. For a pinned session, **Unpin** replaces it.
- A pin moves the family to the top of **Pinned** and expands that group.
- An unpin returns the family to its project group, at the position of its latest
  [recency](#recency), and expands that group. A family that is older than the shown families of
  the group is then behind **Show more**.
- After a pin or an unpin with the keyboard from a row menu, the focus moves to the ⋯
  button of the row in its new place. When the row is behind **Show more**, the focus
  moves to the nearest later session row that shows, or else the nearest earlier one.
  Without such a row, the focus moves to the search box. The list then scrolls to show
  the focused control.
- **New sub-session** and the restore of the selected session expand the group that
  shows the family: **Pinned** for a pinned family, or else the group of the project.
- Other views show the change at their next list refresh.

#### Pinned group

- **Pinned** comes first in the list. It shows only when it has families.
- The newest pin comes first. Recency does not change the order.
- Each top-level row shows the name of its project below the title. A session without a
  saved project shows its workspace there.
- **Pinned** has no ＋ button, no ⋯ button, and no **Show more**. Its arrow collapses
  it like a project group.
- Search filters **Pinned** like a project group. A match of the project name or folder
  lists the pinned families of that project.
- Archived ignores pins. It lists each family in the group of its project.
- `session-list` gives the families of **Pinned** in the group `pinned`. See
  [`session-list`](PROTOCOL.md#session-list).

#### Pin rules

- Only a top-level session that is not archived can have a pin. A draft can have a pin.
  A sub-session moves with its family.
- Archive removes the pin. Restore does not pin the session again.
- A pin stays after the removal of its project.
- A pin of a pinned session and an unpin of a session without a pin change nothing.
- `sessions.pinned_at` keeps the time of the pin, or NULL without a pin. A check of the
  table rejects a pin of a sub-session or of an archived session.
- The time is in UTC with nine digits of fractional seconds, so its text order is its
  time order. A new pin gets a time after the latest pin, also when the clock moved
  back. Thus two pins in one millisecond keep their order.

#### Limits

- At most 20 sessions can have a pin. A pin beyond that fails, and the error tells the
  user to unpin a session first. Thus one `session-list` request reads all of
  **Pinned**.

### Archive

**Archive** hides a draft or a finished session from the normal list. **Archived**
shows the hidden sessions, and **Restore** returns one to its project. Archive keeps
all recorded data. There is no permanent delete action.

#### Archive action

- **Archive** hides a draft or finished session from the normal list. It is in the More
  actions menu of the toolbar. It is also in the row menu of each draft and ended
  session in the list.
- The ⋯ button of a row opens its row menu, so one click never archives a session. The
  button shows on pointer hover and on keyboard focus. On devices without hover, it
  always shows.
- The row menu lists the actions that apply in this order: **Pin** or **Unpin** for a
  top-level session outside Archived, **New sub-session** for a top-level session,
  [**Fork session**](#session-forks) for a session with a terminal and a saved project
  outside Archived, **Copy session ID** for a started session, **Copy workspace path**
  for a started session, and **Archive**, or **Restore** in Archived. **Copy workspace
  path** does not show while a worktree is creating or after the managed worktree of
  that session is removed. Below a line, a live session also has **Stop session**, and a
  top-level session has **Stop family** while one of its sub-sessions is live. See
  [Stop from the sidebar](#stop-from-the-sidebar). A row without such an item has no ⋯
  button.
- While a row menu is open, a list refresh keeps the buttons of the list. The list then
  changes after the menu closes.
- Escape, a choice, or a click outside the menu closes it. The Up and Down arrow keys
  move between the items.
- A move of the focus to a control outside the menu also closes it. A press on an item
  does not close it. Safari does not focus a pressed button, and it moves the focus to
  the sidebar.
- Archive of a top-level session with sub-sessions archives the whole family. See
  [session families](#session-families).
- Archive removes the [pin](#pinned-sessions) of a session.
- Archive of the selected session first saves the launch choices and message editor.
  Then Home opens. A family archive does the same when the selected session
  is in the family. Archive of another session keeps the current view.

#### Archived list

**Archived** shows the archived sessions in place of the normal list, with the same
search and groups. **Back** above the list, or a second click on **Archived**, returns
to the normal list. A new project also returns to the normal list and clears the
search. **Restore** in the More actions menu or in a row menu returns an item to its
project, or Standalone if that project was removed, without launching it. A restore of
the selected session opens it in the normal list. A restore of another session keeps
the archived list.

While Settings is open, an archive or restore from a row menu keeps Settings open. When
the row is the session behind Settings, **Done** then opens Home
after an archive, or the restored session. After an archive or restore with the
keyboard, focus moves to the nearest later session row that shows, or else the nearest
earlier one. Rows of a collapsed group do not count. Without such a row, focus moves to
the search box, or to **Back** in the archived list.

#### Archive rules

The archive flag is separate from draft/run status. Archiving preserves all SQLite
records, draft revisions, attachments, workspace files, and worktree metadata. bbflow
rejects archive requests for active sessions and unfinished launch claims. Stop the
session first. Archive changes and launches share the server launch lock.

Archived drafts can be edited and finished output can be read. Start requires restoring
the draft first. Other open views retain their selection and see archive changes on
refresh. The server also checks archive state at Start. Read-only SQL includes archived
data unless filtered explicitly. There is no permanent delete action.

### Projects and launches

A project is a saved folder with a name. Each session starts from a project, in an
interactive shell of the server. This section also gives the rules of the terminal
view: its reconnection, its frames, and the display of an ended session.

#### Projects

**＋ Project** at the bottom of the sidebar opens the Add project dialog for a folder and
an optional name. `project-add` saves an existing canonical directory and a name,
defaulting to the folder basename. Git is not required. Canonical paths are unique
across saved projects. Parent and child folders remain allowed. Project IDs are
independent of their names and paths.

Names contain 1–200 characters without control characters. Projects can be renamed and
removed in the [project menu](#project-menu). The folder of a saved project cannot
change. Removal sets their sessions' `project_id` to NULL. The UI shows these sessions
under Standalone. Removal preserves recorded workspace paths, runs, recordings, drafts,
and files. `session-rename` changes the user title of a session without changing its ID
or recorded activity. See [session titles](#session-titles).

A new instance has no projects. Project metadata is authoritative in SQLite. Files in a
project folder are ordinary files outside the database.

#### Project menu

The ⋯ button beside the **＋** button of a project opens its project menu. The menu has
these items:

| Item | Effect |
| --- | --- |
| **Edit** | Opens the Edit project dialog. The dialog changes only the name. It shows the folder as text. |
| **Copy folder path** | Copies the saved canonical folder of the project to the clipboard. |
| **Search this project** | Shows the Search view of [Search history](#history-search) with the scope of this project. The scope option shows the project name. |
| **Remove project** | Opens a dialog that asks before the removal. The dialog names the project and its folder. |

- **Remove project** is the last item, below a line. Its text has the danger color.
- The menu has the keys and the focus rules of a row menu. See
  [archive action](#archive-action). A list refresh does not close it.
- The groups of Pinned, Standalone, and Archived have no project menu.
- After a rename, the focus is on the ⋯ button of the project. The list shows the
  project at its place in name order and scrolls to show the button.
- A removal keeps the current view. Settings, the selected session, and the sidebar
  drawer stay open. A selected session of the project becomes standalone.
- After a removal with the keyboard, the focus moves to the search box. The sessions of
  the project then show under Standalone. A pinned family stays in Pinned.
- A failed copy shows an error toast. A failed rename or removal shows its error in the
  dialog.

#### Drafts and Start session

Clicking **＋** beside a project opens its saved preparation without launching a process.
There is no global New session button. A draft has the layout of a live session without
its terminal:

- The message editor is at the bottom, with the place and the size that it has in a
  live session. Its button is **Start session**. Command+Enter or Ctrl+Enter in the
  editor also starts the session, and the description of the text for a screen reader
  says so.
- The tool box and the workspace box are directly above the editor. See
  [Preparation](#preparation). The space above the boxes is empty.
- The name of the draft is a field in the toolbar, in the place of the session title.
  Its placeholder is **Untitled draft**. Enter in the field completes the edit. The
  field shows only with the boxes of the draft. Settings and Home show their own
  heading.

**Start session** replaces the boxes with the terminal and adds the session to the
project's list. The editor does not move, and its button becomes **Send**. The start
passes a message of the editor to the agent, or it keeps the message in the editor. See
[Message at the start](#message-at-the-start). The button also starts a draft whose
editor is empty. An archived draft shows **Restore before starting**, and the button is
off.

The message and attachments remain in that session. Clicking **＋** again creates its
next draft. Launch settings and message drafts save separately. Project removal
preserves unfinished drafts and sessions under Standalone. It does not associate them
with another project.

#### Shell and startup command

The server resolves its `$SHELL` and starts it with `-i`, using `/bin/sh` when unset.
The server rejects a nonempty relative shell path. It accepts names on PATH and absolute
paths. Requests cannot override the shell or environment.

A selected tool supplies an optional startup command to submit through that shell. For
a tool with a type other than Custom, the launch adds the options of the chosen model,
effort, and permission mode, and of its [launch inputs](#launch-inputs), to the end of
the command. In a managed worktree, an Antigravity launch also adds an option that
trusts the workspace. A start can also add the first message of the user. See
[Tool types and models](#tool-types-and-models),
[Permission modes](#permission-modes), and
[Message at the start](#message-at-the-start). The
server inherits its startup environment and sets `TERM=xterm-256color`. The launch
stores the tool name and workspace basename as the derived title, even when the user set
a title.

Workspaces accept absolute paths, `~`, and `~/path`. Home expansion uses the server's
`HOME` from startup, before canonicalization. Other relative paths, `~user`, and
environment-variable expansion are unsupported. The directory must exist. History stores
its canonical absolute path. Multiple sessions may share it.

The shell reads its normal startup files. Agents retain their arguments, authentication,
and permissions. The one exception is the folder trust of Antigravity in a managed
worktree. bbflow submits only the configured startup command. When the tool takes the
first message in its startup command, that command passes the message of the editor to
the agent. Otherwise bbflow does not submit the message draft. See
[Message at the start](#message-at-the-start). After an agent exits, the shell remains
available.
After the shell exits, the session ends.

#### Terminal view

xterm.js displays server-rendered frames and forwards keyboard input, paste and resize
requests through the shared stream. The server submits the saved tool command with only
the options that its type adds. See [Tool types and models](#tool-types-and-models). It
adds no prompts of its own. Source terminal queries are answered by the server,
including while detached. Generated frames exclude hyperlinks, clipboard requests and
other non-display source escape sequences.

Selecting another session closes the old view before opening the selected one. Closing
or refreshing the tab leaves work and recording running. Refresh reopens the project
draft or session identified in the URL path, or Settings at `/settings`. Transport
failures trigger automatic reconnect with increasing delays from 0.5 to 5 seconds. The
last screen stays visible and input is disabled until a fresh frame is rendered.

#### Touch scroll in a terminal

xterm.js scrolls on a mouse wheel and on a drag of its scroll bar. It does not scroll on
a finger drag. Thus the page handles a finger drag in the session terminal and in the
[side terminal](#side-terminal):

- A vertical drag with one finger scrolls the terminal by the rows that the finger
  passes. A finger that moves down shows earlier rows.
- A drag gets its direction when the finger has moved 8 pixels. A drag that is then
  more vertical than horizontal is a vertical drag. Each other drag is horizontal. A
  drag keeps its direction until the finger leaves the screen.
- A horizontal drag does not scroll the terminal and sends no report, also when it
  drifts up or down.
- After a fast release, the scroll continues and gets slower. This is a glide. A touch
  stops it. Typed input in the terminal also stops it, because typed input shows the
  cursor row.
- A vertical drag is not a tap. A touch that stops a glide is not a tap either, also
  when it then moves to the side. The page cancels the end of such a touch, so that
  the browser does not send a click. A click makes xterm.js give the focus to the
  terminal input, and a phone then shows its keyboard.
- Each other touch keeps its browser behavior. That includes a touch that moves less
  than 8 pixels. It also includes a touch after the last frame of a glide, and a touch
  after a drag with mouse reports.
- The browser does not pan the page for a vertical drag that starts in a terminal. A
  horizontal drag and a pinch keep their browser behavior.
- A drag on the scroll bar of the terminal moves the scroll bar, as before.
- A view can be lower than its terminal and show a part of the rows, for example with
  an [on-screen keyboard](#on-screen-keyboard). There, a drag first moves the shown
  part, to the first or the last row of the terminal. When the shown part is at that
  end, the drag continues with the history or the reports below. A movement across
  that end uses its other distance for the history or the reports.
- A drag scrolls the history rows of the view, as the mouse wheel does. It sends no
  input. That includes a view of an alternate screen, because the frames draw an
  alternate screen below the history rows.
- When the terminal application asked for mouse reports, a drag has the effect of a
  mouse wheel in xterm.js. xterm.js sends one wheel report for each row to the
  application. Such a drag does not continue after the release.

#### Reconnection after a server restart

- A session connection owns its peer, rendered-frame state, and retry timer. Closing
  that view cancels retries and ignores late callbacks from the old connection.
- A server restart or update keeps the port, so open tabs reconnect at the same
  address. The new server has a new instance ID and can have a new protocol.
- A tab can get a complete greeting with a new instance ID, the same directory, and the
  same port. Then it reloads once and keeps its path. The reload loads the UI of the
  new server.
- An incomplete greeting, or a greeting with another directory or port, needs manual
  recovery.
- A tab with an edit that the old server did not save does not reload. The page bar
  tells the user to copy the edit and reload. The old page cannot save edits to the new
  server.
- The message editor, the project draft form, Settings, and the open Add project, Edit
  project, Rename, and Continue dialogs have this check.
- A dialog has an edit when a field differs from its value when the dialog opened. That
  dialog also shows the message, because it covers the page.
- A tab that reloaded automatically in the last 10 seconds shows the same message.
- Other protocol and instance mismatches require explicit recovery. A changed server
  port requires reopening the UI.
- Input and session creation are never retried automatically.

#### Frames

The server sends a full current screen and the normal-buffer scrollback rows that the
view keeps, then generated row changes. [Terminal scrollback](#terminal-scrollback)
gives the row limit. Each frame is acknowledged after xterm finishes parsing it. Each
view has at most one outstanding frame, so slow rendering coalesces intermediate redraws
while capture continues. Partial source escape sequences and UTF-8 remain inside the
server's emulator. Clients receive complete render operations.

A view keeps at most 8 MiB of rendered scrollback rows, so rows with many styles lower
the row count. A frame carries at most 11 MiB of rendered data. A full frame always
includes the visible screen and omits the oldest rows that do not fit.

Each `View` shares a capped sub-slice of the rendered history cache instead of copying
every row on each frame. Appends to a `View` allocate a new slice, and `historyCache.dropTo`
never clears elements in place, so earlier snapshots stay unchanged. When a full drop
empties the cache, it releases the backing array immediately. On a partial drop, the
cache compacts into a new slice when the discarded prefix reaches 1 MiB or
`max(len, 512)` rows.

Each cache reset assigns a new generation number. When two views share the same
non-zero generation, delta rendering skips the comparison of overlapping history rows.
Views that clip top screen rows into history clear the generation and compare those rows
directly, because clipped screen rows can change in place.

Between the old screen and a full frame, the browser paints no other state. It paints
no empty view, and no old screen at the new size. xterm.js parses each write in a later
task, and a reset empties the rows of the view at once. Thus a full frame is one write:
an erase of the history rows, a reset (RIS), and the frame data. A parser handler of the
reset sets the row limit of the frame width and the frame size. Then xterm.js does its
reset at the new size. xterm.js parses one write in one task, so the browser paints the
rows of the frame next.

The erase leaves no history rows for the resize to reflow. A delta frame has the size of
the frame before it, so it has no erase, no reset, and no resize. A frame that the
browser received always reaches the view, also when the connection fails before xterm.js
parses the frame. Thus the view keeps a complete frame while it reconnects.

Frames preserve visible cells, colors, cursor position, bracketed paste, application
cursor/keypad, mouse, and focus reporting modes. Advanced terminal graphics and extended
keyboard protocols are not forwarded. Rendered rows visually preserve recorded wrapping.
A rendered row writes a style only where the style changes, so cells with the same
colors and styles give the same row. Client rows do not preserve soft wraps during copy
or reflow. Normal scrollback remains
available while an alternate screen is visible. Erased output and exited alternate
screens remain in the original recording.

A full frame sets each of these modes. A later frame sets only the modes that changed,
and it turns a mode off before it turns another mode on. xterm.js stops the reports of a
mouse gesture when it parses the reset of a mouse tracking mode, also when the next
sequence sets the mode again. Thus a redraw during a drag keeps the gesture of the view.

xterm.js reports the focus state each time it parses the sequence that turns focus
reporting on. A view does not send that report as input. A view sends a focus report
only when the focus of its terminal changes. Thus a frame never causes input. An
application gets no focus report at the
time that it turns focus reporting on. The same rule applies to the side terminal.

#### Display of an ended session

Ended sessions display the saved final view of their latest terminal. A normal exit or
stop writes a derived `terminal-screen` event for that run to SQLite. Its data is the
JSON of the view, compressed with zlib. Interrupted
recordings without a final screen are reconstructed on the server from the events of
that run only, in pages of 64 rows or one block. See
[Reading compacted terminals](#reading-compacted-terminals). Historical queries are discarded
and recorded input is never sent to a process.

The saved view has the size of the terminal when its process ended. The browser keeps
that width, because the server rendered the rows at that width. The browser sets the
number of rows to fill the terminal area, and again after each size change.

The last row with text becomes the last row of the view, also at the saved number of
rows. When the cursor row is lower, the cursor row becomes the last row, and the blank
rows above it stay. A row with a background color counts as a row with text, because the
server renders its cells as spaces. A taller view shows history rows above the last row.
Blank rows fill the bottom when the history has too few rows. A lower view moves the top
rows into the scrollback and keeps all history rows.

The cursor returns to its recorded row when that row is on the screen again. A live view
applies these rules when its process ends.

Large interrupted recordings can take longer to reconstruct. This restores a display,
not a process or native agent context. Terminal dimensions are limited to 2–512 columns
and 1–256 rows to bound emulator memory. When a lower view moves the cursor row into the
scrollback, the cursor shows on the first row.

#### Contents of a session view

Session views show the server-rendered terminal and message editor. The UI also provides
sent messages, recorded-output search, a read-only Changes pane, and a side terminal.
There is no browser SQL client. The `bbflow query` command reads archived events. There
is no semantic chat transcript.

### Session preparation, settings, and worktrees

This section has three related parts:

- **Settings** is one page for the instance, in four categories. It has the appearance,
  the updates, the session defaults, the tools with their startup commands and types,
  the profiles of the tools, the saved prompts, the server port, and remote access.
- A **preparation** holds the launch choices of a session that did not start: the
  project, the tool with its model, thinking effort, permission mode, and
  [launch inputs](#launch-inputs), and the worktree choices. The message draft saves
  separately. A start passes it to the agent or keeps it in the editor. See
  [Message at the start](#message-at-the-start).
- A **managed worktree** gives a session its own checkout and branch. bbflow creates it
  at Start from a base commit.

#### Settings page

Settings is an instance-wide page at `/settings`. Its URL has no session ID. A list of
categories is at the left of the cards. Each category shows its own cards:

| Category | Cards |
| --- | --- |
| **General** | **Appearance** and **Updates**. See [Updates setting](#updates-setting). |
| **Sessions** | **Session defaults**, **Tools**, and **Profiles**. See [Session defaults and tool commands](#session-defaults-and-tool-commands), [Tools](#tools), and [Profiles](#profiles). |
| **Prompts** | One card of the saved prompts, without a visible heading. See [Saved prompts](#saved-prompts). |
| **Server** | The **Port** card, without a visible heading, and **Remote access**. See [Server port](#server-port) and [Remote access in Settings](#remote-access-in-settings). |

- After a page load, Settings opens at **General**, the first category. Later it opens
  at the category that it showed last. **Manage prompts…** in the ＋ menu of the
  message editor opens **Prompts**. **Manage…** in the [Profile row](#profile-row) opens
  **Sessions**. The dot on **Settings** opens **General**. See
  [Dot on Settings](#dot-on-settings).
- A click on a category shows its cards from the top. Entries of the other categories
  stay as they are. The save status names them too.
- When the main area is at most 640 pixels wide, the categories are in a row above the
  cards.

**Appearance** offers **System**, **Light**, and **Dark**. System is the default and
follows the device appearance. A selection applies to the current view at once. Other
views read the saved appearance on reload or when they open Settings. The server
includes the appearance in each page so it applies before the first render. If the
server cannot read the settings, the page uses System.

The toolbar title of Settings is **Settings**. A bar above the categories and the cards
holds the save status and **Done**. Only the cards scroll, so the bar stays in view.
**Done** leaves Settings.

#### Saves in Settings

Settings has no save action for the whole page. Each control saves to SQLite in its own
way:

| Control | Save |
| --- | --- |
| Appearance, default tool, worktree default, update check | At once, on selection. **Set default** in the tool table saves the default tool at once too. |
| Starting branch or commit, Port, Tailscale host name, Tailscale login | On Enter, or when the field loses focus. Escape restores the saved value. |
| Tools | **Add tool** and **Save** in the tool editor. A switch and the move buttons save at once. **Remove** asks first. |
| CLI plugins | **Install plugin** or **Update plugin** in the manifest editor. **Remove** and **Remove plugin** ask first. See [CLI plugins in Settings](#cli-plugins-in-settings). |
| Profiles | **Add profile** and **Save** in the profile editor. **Default profile** and the move buttons save at once. **Remove** asks first. |
| Prompts | **Add prompt** and **Save** in the prompt editor. **Add group** and **Rename** in the group dialog. The move buttons save at once. **Remove** asks first. |
| Automatic titles | After a passed test. See [Title controls in Settings](#title-controls-in-settings). |
| Remote access switch | At once, on a click. See [Remote access in Settings](#remote-access-in-settings). |

The status shows **Saving…** during a save. It shows **All settings saved** when each
entry is saved. Otherwise it names each entry that is not saved, for example
**Not saved: Port, New tool**. The names are **Starting branch or commit**, **Port**,
**Tailscale host name**, **Tailscale login**, **Automatic titles**, **Title model**,
**Custom title command**, **New tool**, **New plugin**, **New prompt**, **New group**,
**New profile for** with the tool name, **Edit of** with the tool, prompt, or profile
name, **Manifest of** with the plugin name,
**Rename of** with the group name, and the name of a default that failed to save.

- When the user leaves Settings, the page discards the entries that are not saved. The
  fields then show the saved values. A default that the server rejected is such an
  entry. It does not join a later save.
- A running save or title tool change continues after the user leaves.
- A hidden Settings page shows no error, so an error toast tells about an entry that
  did not save:
  - The Port text was not a valid port, or the page showed the error of a rejected port,
    remote access value, or default. The click on **Done** first saves a text field, so
    the server can reject the value before the page closes.
  - The server rejected a port, a default, a title tool, or remote access after the user
    left. The page then also discards that entry.
  - A save of a new tool or prompt, an edit, a move, or a removal failed after the user
    left. The toast names the action and the tool or prompt, for example **The new tool
    “Codex” did not save.**
- A reply that comes after the user opened Settings again also goes to a toast, because
  the close discarded the entry of that request.
- Escape in **Starting branch or commit** also discards a value that the server
  rejected.
- While Settings shows an entry that is not saved, the browser can warn when the user
  reloads or closes the tab. The page also does not reload after a server restart. See
  [Reconnection after a server restart](#reconnection-after-a-server-restart).

#### Server port

- In **Server**, **Port** sets the port of the next server start. An empty field
  selects the automatic port.
- The field saves when it loses focus or on Enter. Escape restores the saved port and
  hides the error.
- The card shows the port that the server uses now and when a saved port applies.
- Text that is not a whole number, and a port outside 1024 to 65535, send no save. The
  page shows its range message below the field.
- New text in the field hides the error, because the error is about the earlier text.
- A new port that another program holds fails to save. A port that browsers refuse to
  open also fails. The server error shows below the field.
- A failed port save does not join a later save of another setting.
- An edit made during a port save stays in the field after the reply, with its own
  error.
- Open tabs do not move to a new port.

#### Remote access in Settings

- In **Remote access**, a switch next to the title holds the switch of
  [remote access](#remote-access). **Tailscale host name** and **Tailscale login** hold
  the two values. The card tells that a person who can use remote access can run
  commands on the computer.
- The switch saves at once. It shows and works also while the values are not saved. A
  click saves only the switch, with the saved values. The switch takes no click during
  its save.
- Each field saves alone, as **Port** does: on Enter, or when the field loses focus.
  Escape restores the saved value and hides the error of the field. A save of a field
  does not change the switch or the other field.
- The fields take input during a save. A save clears the edit of its field only when no
  input came after the save started. Then the field shows the saved value, with the host
  name in lower case. Enter and the blur after it save the text once. An input or Escape
  during a save makes the next Enter or blur save again.
- While the switch is on, the status below the fields tells for which host name and
  login remote access is on. When the switch is on without both values, the status tells
  that remote access needs both. While the switch is off, the status is empty.
- To turn remote access off, the user clicks the switch. The fields keep their values.
- A value that the server rejects stays in its field, with the server error below that
  field. Each field has its own error. New text in a field hides only its error, and a
  save of the other field keeps it. The error of the switch shows below the card text.
- A save of a field applies to the latest settings after a revision conflict. Thus a
  view with an earlier login cannot restore a login that another view removed.
- A press on the switch keeps the focus in a field, as Safari does for each button. Thus
  a field with an edit gets no blur before the click, and its save cannot come first.
- A click that turns the switch off saves at once, before an edit of a field. Thus no
  change of a value comes before Off. From a remote view, such a change could close the
  connection of the view and keep access on.
- A click that turns the switch on uses the values that the card shows at the click: the
  text of a field with an edit, as the server saves it, or else the saved value. The
  click first saves each field with an edit, and it waits for a running save of a field.
- When a field keeps an edit that did not save, the switch stays off. The error of the
  field stays in view, or an error tells that a field did not save.
- When the saved values then differ from the values at the click, the switch stays off
  too. A save of a field can take a new value of the other field from another view. The
  fields show the new values, and the error names them. A second click turns remote
  access on for those values.
- Thus the switch never turns remote access on for a host name or a login that the card
  did not show at the click.
- A failed save of the switch or a field after the user left Settings shows the toast
  **Remote access did not save.**
- A text that is not saved shows in the save status with the name of its field. The page
  discards it when the user leaves Settings.
- A save of remote access does not join a save of another setting.

#### Tools

**Tools** shows all tools in one table. Its columns are **On**, **Name**, and
**Command**, followed by the row actions. The rows come in three groups:

| Group | Rows | Row actions |
| --- | --- | --- |
| First, without a name | The built-in and external plugin tools and Shell, sorted by name, as in the tool menus. | **Edit**. An external plugin tool also has **Remove**. Shell has no Edit. |
| **Custom tools** | The tools that the user added, in their saved order. | **Edit**, **↑**, **↓**, **Remove** |
| **Title only** | The plugins that make only automatic titles, such as Apple, sorted by name. | An external plugin has **Edit** and **Remove**. |

- A row with the name of a group comes before the rows of that group. A group without
  rows has no such row.
- Each tool row starts with a switch. The switch has no text. `aria-checked` holds its
  state, and forced colors draw its track and knob with system colors. A tool that is
  off stays saved, and its row is dimmed. See [Built-in tools](#built-in-tools) for the
  effect.
- A title-only plugin has no switch, because **Automatic titles** selects it. Its row
  shows **—** for **On**, its program for **Command**, and its name in **Automatic
  titles**.
- Marks follow a name. **DEFAULT** marks the default tool, and **TITLES** marks the
  plugin of the saved title tool. **PLUGIN** marks an external plugin, which also shows
  its namespaced ID (`namespace/name`) below its name.
- For Shell, **Command** shows **—**.
- A built-in plugin tool keeps its place and cannot be removed. A custom tool moves only
  among the custom tools.
- When Settings opens, the page asks the server which CLIs it finds. A plugin without
  its CLI gets a **NOT FOUND** mark. See [Tool program](#tool-program).
- A narrow window scrolls the table sideways.
- The settings hold at most 100 custom tools. Built-in and external plugin tools do not
  count.

Two quick actions in the rows link the tools to **Session defaults**. A device with a
mouse shows them only for the row under the pointer or with the keyboard focus. Other
devices show them at all times:

- **Set default** is on each tool that is on and is not the default tool. It saves the
  default tool at once.
- **Use for titles** is on each plugin that makes titles, unless **Automatic titles**
  shows it. It selects the plugin in **Automatic titles**, as a selection in the list
  does. Then it shows the title controls and moves the focus to them. See
  [Title controls in Settings](#title-controls-in-settings).

**＋ Add tool** at the top of the card and **Edit** in a row open the tool editor as a
dialog, so a long tool list needs no scroll to reach it:

- **＋ Add tool** opens it with the title **Add tool** and the tabs **Custom tool** and
  **CLI plugin**. **Custom tool** shows first. **CLI plugin** shows the manifest editor.
  See [CLI plugins in Settings](#cli-plugins-in-settings).
- **Edit** opens it with the values of a saved tool and without the tabs. Its title is
  **Edit of** with the tool name.
- Each tool that the user adds in **Custom tool** is a Custom tool. Its editor has
  **Name** and **Startup command**. bbflow submits the command unchanged, so it holds
  all options of the tool.
- For a built-in or external plugin tool, the editor has **CLI path** and, when its
  plugin descriptor declares it, **First message of a session**, with a note that bbflow
  keeps its name and command. The model, the thinking effort, and the permission mode
  are in the [profiles](#profiles) of the tool. The editor of an external plugin tool
  also has **Update manifest…** and **Remove plugin**. See [CLI plugins](#cli-plugins),
  [Tool program](#tool-program), and [Message at the start](#message-at-the-start).
- **New sessions submit** shows the exact command built by the server through
  `tool-preview`. For a plugin tool, it has the choices of the default profile.
- **Add tool** or **Save** saves the tool and closes the dialog. **Cancel**, **✕**, and
  Escape discard the entry. An error keeps the dialog and its values. The dialog stays
  open while a save runs.
- Focus goes to the first field when the dialog opens. While the dialog is open or a
  change saves, the buttons of the rows and **＋ Add tool** wait. The row of the edited
  tool is marked.

The page does not add a tool with the name of another tool. It also does not rename a
tool to such a name. The error shows in the row. The CLI selects a tool by its name, so
two tools with one name stop `tool add` and `tool remove`. An edit that keeps its name
saves, also when an earlier save made two tools with one name. The page checks the name
again after a revision conflict, against the latest settings. Thus a name that another
view or the CLI added meanwhile also stops the save.

**Remove** of a custom tool opens a dialog that names the tool. The dialog tells that
drafts and sessions keep their own copy of the command, and that a removal has no undo.
For the default tool, it also names the tool that becomes the default tool. See
[Built-in tools](#built-in-tools). **Remove tool** saves the removal. The move buttons
save at once.

Another view or the CLI can make the tool the default tool while the dialog is open.
Then **Remove tool** saves nothing. The dialog opens again with the warning about the
default tool, and the user confirms again.

A move returns keyboard focus to its button if another move in that direction is
available. Otherwise focus goes to **Edit** on the moved row. After a removal, focus
goes to **Edit** on the nearest row. If no custom tool is left, focus goes to **＋ Add
tool**. After a save or **Cancel**, focus goes to **Edit** of the tool, or to **＋ Add
tool**.

The page sends one settings save at a time. If another view or the CLI saved first,
the page applies the requested change to the latest settings. An edit keeps the latest
value of each tool field that the user did not change, and the latest profiles.

#### Profiles

A profile is a named choice of the model, the thinking effort, and the permission mode
of one plugin tool. The **Profiles** card in **Sessions** is the only place that adds,
edits, orders, and removes profiles. A draft and **Continue in new terminal** only
select one in their [Profile row](#profile-row).

- The card has a group for each plugin tool whose plugin has models or permission
  modes. A tool that is off keeps its group. A tool whose plugin lost these options
  keeps its group while it has profiles, so that the user can remove them.
- A tool can have one default profile. New drafts, a newly selected tool, and
  **Continue in new terminal** get its choices. Without a default profile, bbflow adds
  no option, and the CLI uses its own defaults.
- Names are unique in a tool, without regard to case. The server checks the choices of
  each profile with the plugin of the tool, as for a draft.
- A draft and a session store their own choices, not a profile. A later change or
  removal of a profile does not change them.
- A profile edit keeps the latest value of each field that the user did not change. The
  model and the effort count as one field, because the effort belongs to the model.

##### Limits of profiles

- A tool has at most 50 profiles.
- Shell and custom tools have no profiles. A custom tool has its options in its command.
- A profile holds only the model, the thinking effort, and the permission mode.

#### CLI plugins in Settings

The manifest editor installs and updates an external [CLI plugin](#cli-plugins), as
`bbflow plugin add` does:

- **CLI plugin** in **Add tool** shows an empty **Manifest** field. **Open a file…** puts
  the text of a JSON file of at most 128 KiB in the field.
- **Update manifest…** in the editor of an external plugin tool, and **Edit** in the row
  of a title-only external plugin, show its saved manifest. The title of the dialog is
  **Manifest of** with the plugin name.
- After a pause of 300 milliseconds in the typing, the page parses the text of the field.
  Text that is not JSON shows its error. The page sends valid JSON to the server with
  `plugin-check`. The server parses it as `plugin-add` does, so an unknown field is an
  error. An error shows below the field.
- For a valid manifest, a list shows the plugin, what it supports, and the commands of
  the plugin: **Session command** without options, **Title command** with the default
  model and effort, **Model list command**, and **Usage command**. The server builds
  the first two. bbflow runs the last two as they are.
- **Install plugin** adds a new plugin. For a plugin with sessions, **Turn on for new
  sessions** shows, and it is on at first. **Update plugin** replaces the manifest of
  the installed plugin with the same ID. It keeps the switch of its tool.
- When an update makes saved settings invalid, the reasons show with **Reset invalid
  defaults**. **Update plugin** waits until the user selects it. A check with other
  reasons clears the selection. See
  [Plugin install, update, and removal](#plugin-install-update-and-removal) for the
  cases.
- After an install or an update, the dialog closes, and focus goes to **Edit** in the row
  of the plugin. The page reads the plugin descriptors and the title tools again at
  once. Other views read them when the status watch tells them about the change.
- **Remove** in the row of an external plugin, and **Remove plugin** in the editor of its
  tool, open the dialog **Remove this plugin?**. It names the plugin with its ID, and it
  tells that a removal has no undo. For a plugin with sessions, it tells that a
  draft that uses the plugin cannot start until the user chooses another tool or adds
  the plugin again. It names the next default tool when the plugin is the default tool.
  It tells that automatic titles turn off when the plugin makes them. **Remove plugin**
  sends `plugin-remove`.
- An error of an install or an update shows below the field. An error of a removal shows
  below the table. A failure after the user left Settings shows a toast.

#### Theme

The theme covers the workspace, dialogs, terminal, and Changes pane. Dark uses charcoal
surfaces, a near-black terminal, and blue for primary actions and focus. The terminal
renders the colors supplied by each program. Light also uses a dark terminal. A browser
without CSS `light-dark()` support uses the Light palette.

A text field, a text area, or a drop-down shows its focus with the accent color of its
border. It has no focus outline. Checkboxes and radio buttons keep their focus outline.
In forced colors mode, a field shows its focus with the system highlight color.

#### Updates setting

**Updates** shows the running version and the result of the last release check. It has
**Check now** and the **Check for a new version every day** setting. The setting saves
at once and controls only the daily check. New installations and upgrades start with
the setting on. See [Release check](#release-check) and
[Updates card](#updates-card).

#### Session defaults and tool commands

Settings also has a default tool, a title tool, a default worktree choice, a default Git
base, and an ordered list of named commands. **Session defaults** comes before
**Tools** in **Sessions**. Its labels are **Default tool**, **Automatic titles**,
**Start new Git sessions in a new worktree**, and **Starting branch or commit**.
**Default tool** and **Automatic titles** share a row. The controls of the title tool
are in a panel below the row. See [Title controls in Settings](#title-controls-in-settings).
Shell is a [built-in tool](#built-in-tools) that sends no startup command.
Users can add, edit, reorder, and remove other presets. A command is one line of shell
syntax, at most 1,000 UTF-8 bytes, without control characters. bbflow does not install
tools or check the other arguments of a command. Commands may contain secrets
and are stored locally in the same unencrypted archive as terminal input.

#### Built-in tools

Each instance has **Shell** and one built-in session tool for each built-in coding agent
CLI:

| Name | Command without a CLI path | Type |
| --- | --- | --- |
| **Shell** | None. It starts the shell of the session. | None |
| **Codex** | `codex --no-alt-screen` | `codex` |
| **Claude Code** | `claude` | `claude` |
| **Antigravity** | `agy` | `agy` |

**Apple** (`/usr/bin/fm`) is a built-in **title-only** plugin. It has no session tool.
It appears in the **Title only** group of **Tools**, in **Automatic titles**, and in
`bbflow plugin list`.

Each tool is on or off, also a tool that the user added. A tool that is off stays
saved. It is not a choice in the **Tool** menu of a draft, the **Continue in new
terminal** dialog, or **Default tool**. A draft that chose the tool before keeps it, as
for a removed tool. A tool that is off cannot be the default tool. A custom tool that
the user adds starts on.

When the default tool turns off or leaves the list, Shell becomes the default tool. If
Shell is off too, the first other tool that is on becomes the default tool. The last
tool that is on cannot turn off or leave the list while it is the default tool.

Shell has the empty ID, as before. Its row in **Tools** has no Edit, because Shell has
no command, profiles, or path. The settings save Shell as
`shellOff`. A draft that chose Shell before Shell turned off keeps it, and its menu shows
**Shell (off)**.

Each saved tool carries `origin`: `builtin` for a built-in plugin, `external` for an
installed external plugin, or `custom` for a custom tool. bbflow keeps the name, the
type, the origin, and the command of every built-in and external plugin tool. The user
sets only its [CLI path](#tool-program), its supported defaults, and whether it is on. A
settings save cannot remove a built-in or external plugin tool, change its type or
origin, or rename it. A settings save without a plugin tool keeps it. Only the server
sets `origin` to `builtin` or `external`. The saved list puts built-in and external
plugin tools first, then custom tools.

The tool menus of a draft, of **Continue in new terminal**, and of **Default tool** show
the built-in and external plugin tools that are on, Shell among them, sorted by name. A
line follows, then the custom tools that are on, in their saved order. The **Tools**
table in Settings sorts the plugin tools by name too. The custom tools keep the order of
**↑** and **↓**.

At its first start, the server checks which built-in CLIs it finds, with `command -v` in
`/bin/sh`. See [Tool program](#tool-program). It turns on each built-in plugin tool
whose CLI it finds. It runs this check once, before it takes requests, and it keeps the
settings revision. Later starts do not turn a tool on or off. A failed check turns on no
tool. The check finds only the CLI. It does not tell if the user is signed in. The
database migrations add the tools of the built-in plugins with sessions. See [Database
migrations](DEVELOPMENT.md#database-migrations).

#### CLI plugins

Each built-in agent CLI (`codex`, `claude`, `agy`, and title-only `apple`) and each
external CLI plugin is a JSON manifest in the same format. The bbflow binary includes the
built-in manifests [codex.json](../internal/plugin/builtin/codex.json),
[claude.json](../internal/plugin/builtin/claude.json),
[agy.json](../internal/plugin/builtin/agy.json), and
[apple.json](../internal/plugin/builtin/apple.json). They are examples of external
manifests. External manifests are stored in SQLite in `settings.plugins`.
[`bbflow plugin`](COMMANDS.md#manage-plugins) and the manifest editor of Settings manage
them while the server runs.

A plugin has sessions, automatic titles, or both. Built-in and external plugins have the
same capabilities, except one: only the built-in `agy` plugin gets the managed-worktree
folder trust option. A manifest cannot declare a trust option.

#### Plugin manifests

An external manifest is one JSON object of at most 128 KiB, with no unknown fields. It
must declare `session`, `title`, or both:

| Field | Rule |
| --- | --- |
| `apiVersion` | Must be `1`. |
| `id` | `<namespace>/<name>`. The namespace has 1 to 32 characters and the name 1 to 60, of `a` to `z`, `0` to `9`, and `-`. Each starts with a letter or a digit. So `plugin-<id>` fits the 100-byte tool ID limit. The namespaces `bbflow` and `builtin` are reserved. |
| `name` | A display name of 1 to 200 characters, without control characters, and without a space at the start or the end. The other names of a manifest have the same rule. |
| `program` | The default program: a name on the PATH, or a path that starts with `/` or `~/`. It follows the [CLI path](#tool-program) rules. |
| `session` | Optional `{ presetArgs, permissions, firstMessage, inputs }`. It gives the plugin sessions and a plugin tool in `settings.tools`. `presetArgs` is an argument list. `permissions` is a list of `{ value, label, args }`. `value` is a lowercase ASCII slug of 1 to 50 bytes, `label` follows the rules of `name`, and `args` is an argument list. `firstMessage` is `{ style, flag }`. Its `style` is `positional-after-dash`, without `flag`, or `flag-equals`, with a `flag` such as `--prompt-interactive`. `inputs` is a list of at most 8 [launch inputs](#launch-inputs), `{ id, label, flag }`. `id` has the rules of a permission `value` and is unique in the list, `label` follows the rules of `name`, and `flag` is an argument list with `{value}` once. |
| `title` | Optional `{ name, argsPrefix, argsSuffix, prompt, defaultModel, defaultEffort }`. It gives the plugin automatic titles. The server sends the request on standard input and reads a line that starts with `bbflow-title:`. `argsPrefix` and `argsSuffix` are argument lists, and the options of `models` go between them. `prompt` has the form and the styles of `firstMessage`. With `prompt`, the command ends with `FLAG="$(cat)"` or `-- "$(cat)"`, so the CLI gets the request as an argument. Use it for a CLI that reads a headless prompt only from an argument. `defaultModel` and `defaultEffort` need `models`. |
| `models` | Optional `{ source, command, format, flag, items, effort }`, for sessions and automatic titles. `source` is `static` or `command`. A `static` list needs `items`, a list of `{ id, name, efforts, default }` with the fields of the [model list format](#output-of-plugin-commands). Unlike a list command, each item needs a `name`, and a second item with the same `id` is an error. A repeated effort in an item or in `defaultChoices` is an error too. A `command` list needs `command`, and it can name the output `format` of the command. `flag` is an argument list with `{model}` once. `effort` is `{ style, flag, defaultChoices }`. Its `style` is `separate`, with a `flag` that has `{effort}` once, or `model-suffix`, without `flag`, which adds `-<effort>` to the model ID. |
| `usage` | Optional `{ command, format }`, with `session` only. `command` prints the usage report, and `format` can name its output format. |

- An argument list is a list of tokens. A token is valid UTF-8 without control
  characters, single quotes (`'`), or backslashes (`\`).
- `models.command`, `usage.command`, the startup command, and the title command are each
  one line of at most 1,000 bytes. The limit also applies after bbflow adds the CLI
  path, the model, and the effort. A title tool with a model that makes its command
  longer fails in the preview, in the test, and in each run.
- A model name has at most 200 letters, digits, and the characters `. _ : / @ + -`, and
  it starts with a letter or a digit. An effort name is one lowercase word.

#### Output of plugin commands

Without `format`, `models.command` prints a model list as JSON, `{ models, efforts }`:

- `models` is a list of at least one `{ id, name, efforts, default }`. `id` is a model
  name. `name` is the display name, and it defaults to `id`. `efforts` lists the efforts
  of the model. `default` is the effort of the CLI without an effort option, and it is
  one of `efforts`. A second model with the same `id` is ignored.
- `efforts` lists the efforts of any model. Without it, the server uses
  `models.effort.defaultChoices`.

Without `format`, `usage.command` prints a usage report as JSON,
`{ plan, groups: [{ name, windows: [{ label, model, used, resets }] }] }`. `used` is a
required finite percentage from 0 to 100, and bbflow rounds it to one decimal. A missing
`used`, `null`, or a value outside that range is an error. `resets` is an optional time in RFC 3339 format.

A `format` names the output of a built-in CLI, and the server reads it. The built-in
manifests use these formats, and an external manifest can use them too:

| `format` | Field | Output |
| --- | --- | --- |
| `codex-models` | `models` | `codex debug models`. See [Model lists](#model-lists). |
| `agy-models` | `models` | `agy models`. See [Model lists](#model-lists). |
| `codex-usage` | `usage` | A JSON-RPC session with `codex app-server`. See [Checks of each CLI](#checks-of-each-cli). |
| `claude-usage` | `usage` | `claude -p /usage --no-session-persistence`. See [Checks of each CLI](#checks-of-each-cli). |
| `agy-usage` | `usage` | `agy -p /usage --output-format json`. See [Checks of each CLI](#checks-of-each-cli). |

The server runs `models.command` and `usage.command` with `/bin/sh -c`, also when
`$SHELL` is another shell. Thus a manifest uses the syntax of `/bin/sh` for each user.
The commands run in the server environment, in an empty temporary folder. They get these
variables:

| Variable | Value |
| --- | --- |
| `BBFLOW_PLUGIN_API` | `1`. |
| `BBFLOW_PLUGIN_ID` | The ID of the plugin. |
| `BBFLOW_PROGRAM` | The [program](#tool-program) of the plugin, with a leading `~/` expanded. |
| `BBFLOW_NOW` | For `usage.command` only: the time of the check, in UTC RFC 3339 format. |

A model list command has 30 seconds and 4 MiB of output. A usage command has 20 seconds
and 1 MiB. A command that ends with an error fails, also after it printed a valid
output.

#### Plugin install, update, and removal

- `bbflow plugin add` and the manifest editor of Settings install or update an external
  plugin while the server runs. See [CLI plugins in Settings](#cli-plugins-in-settings).
- The plugin tool of a new plugin with sessions starts off, unless `--enable` is passed
  or **Turn on for new sessions** is on. A title-only plugin rejects `--enable`. It has
  no plugin tool, and it always runs its `program`.
- The plugin tool gets the ID `plugin-<id>` and the name of the manifest. If another
  tool has that ID, the tool gets a random ID. If another tool has that name, the name
  gets ` (plugin)`, or ` (plugin 2)` and so on. The name is first shortened, so that it
  has at most 200 characters.
- The server parses the `plugin` field of `plugin-check` and `plugin-add` with the rules
  of a manifest file. Thus a client cannot send an unknown field. `bbflow plugin add`
  sends the bytes of the file without new escapes, so `bbflow plugin validate` and
  `plugin add` apply the same size limit. A saved manifest has no field that its file
  left out, so the manifest editor can send it again.
- `plugin-check` runs the checks of `plugin-add`, and it saves nothing. It runs no
  command of the manifest. Its session and title commands use the CLI path that an
  update keeps.
- An update keeps the CLI path, the profiles, and the switch of the plugin tool. It
  fails when it makes a saved setting invalid, unless `--reset-invalid-defaults` is
  passed or **Reset invalid defaults** is selected. The error and the `reset` field of
  `plugin-check` name each invalid setting:

  | Saved setting | Invalid when the update | The reset |
  | --- | --- | --- |
  | The model, effort, or permission mode of a profile of the plugin tool | does not accept it | Clears it, and keeps the profile. |
  | The plugin tool, when it is on, is the default tool, or has profiles or a CLI path | removes `session` | Removes the tool and its profiles. Shell or the first other tool that is on becomes the default tool. |
  | The title tool | removes `title` | Turns automatic titles off. |
  | The title model and effort | does not accept them, or makes the title command with them and the CLI path longer than 1,000 bytes | Sets the defaults of `title`. |

  An update that removes `session` from a plugin tool without such settings removes the
  tool. An update that removes `session` from the default tool fails, also with the
  reset, when no other tool is on and Shell is off. An update also fails, also with the
  reset, when the title command of the title tool with the defaults of `title` and the CLI
  path has more than 1,000 bytes.
- An install or an update fails when the startup command of the plugin tool, with its
  saved CLI path, has more than 1,000 bytes.
- A removal deletes the manifest and the plugin tool. If the tool was the default tool,
  Shell or the first other tool that is on becomes the default tool. If the plugin was
  the title tool, automatic titles turn off. A draft of the plugin stays editable. It
  cannot start until the user chooses another tool or adds the plugin again.
- `settings-save` keeps `settings.plugins`. Only `plugin-add` and `plugin-remove` change
  it.
- After each install, update, or removal, the server increments `pluginsRevision` and
  sends it on `status-watch`. The server builds the plugin registry from the saved
  manifests for each request. It does not use a model list or a usage report of an
  earlier revision, for any plugin. Open views read `plugin-list` and `title-tools`
  again, and they drop the model lists of earlier revisions and their late replies. An
  open **Continue in new terminal** dialog reads the tools again. It keeps the selected
  tool and its pending choices, and it shows the current command. If the tool is gone,
  the dialog selects the default tool. An open **Usage** dialog checks the tools of the
  new settings, and the replies of earlier requests change nothing. A settings reply that
  is older than one that the tab used already changes neither dialog.

#### Plugin commands and Start

- One Go command builder (`internal/plugin/command.go`) builds every startup and title
  command. Clients call `tool-preview` and build no shell line. The builder puts single
  quotes around a token with whitespace, a shell metacharacter, `~`, or a leading `=`.
  Tokens reject `'` and `\`. So `sh`, `bash`, `zsh`, and `fish` parse the same
  arguments.
- At Start, the server checks that the plugin of a draft is installed, has sessions, and
  accepts the choices of the draft. Start builds the options from the manifest at that
  time. A draft that fails the check stays editable.

#### Limits of CLI plugins

- An instance holds at most 50 external plugins.
- External plugins have no managed-worktree trust option.
- `usage` requires `session`, because usage checks run only for plugin tools that are on.
- One saved external manifest that fails the rules stops the plugin features of the
  instance. A release that makes the manifest rules stricter must migrate
  `settings.plugins`. See [Database migrations](DEVELOPMENT.md#database-migrations).
- The commands of a manifest run with the environment of the server. bbflow cannot check
  that the `title` command of an external plugin turns off the tools of its CLI or its
  file access. Install manifests only from sources that you trust. Check them with
  `bbflow plugin validate`, or in the manifest editor of Settings.

#### Tool program

A built-in or external plugin tool has an optional **CLI path**. The
program of a plugin is this path (when the plugin supports sessions), or its manifest
program when the path is empty or the plugin is title-only (`codex`, `claude`, `agy`,
`/usr/bin/fm`, or the external plugin's `program`). bbflow runs the program in up to five
places, depending on the plugin's capabilities:

- The sessions of a plugin tool. Its base command is the program followed
  by its `session.presetArgs` (for example `--no-alt-screen` for Codex). The launch adds
  any model, effort, and permission options. In a managed worktree, it also adds the
  trust option of Antigravity. See [Tool types and models](#tool-types-and-models).

- The [model list](#model-lists) of plugins with a dynamic list command. The command gets
  the program as `BBFLOW_PROGRAM`, for example `/opt/homebrew/bin/codex` in
  `"$BBFLOW_PROGRAM" debug models`. Static lists such as Claude Code run no command.
- The check for the CLI: at the first start, for the **NOT FOUND** mark in **Tools**, and
  for **(not found)** in **Automatic titles**. The check runs `command -v` with
  `/bin/sh`. A plain name must be on the PATH of the server. A path must name an
  executable file.
- The [title tool](#title-models) of plugins that declare `title`. For plugins with both
  `session` and `title` (such as Codex, Claude Code, and session+title external plugins),
  the CLI path also applies to automatic titles. Title-only plugins (such as Apple
  `/usr/bin/fm`) have no session row in Settings and always run `manifest.program`.
- The [usage check](#checks-of-each-cli) of plugins that support usage limits.

A session runs in the shell of the session, which reads the startup files of the user.
The other uses do not read the interactive startup files. The model list, the usage
check, and the check for the CLI run with `/bin/sh`, and the title tool runs with
`$SHELL -c`. So a plain name can work in a session and fail in a check. A CLI path
serves all of them for plugins with sessions.

A CLI path has at most 500 characters: letters, digits, and `_ . / ~ + @ -`, without
spaces. So the shell does not interpret it, except a `~` at its start. A path with a
folder starts with `/` or `~/`. Sessions, the model lists, the check, the title tools,
and the usage checks run in different folders, so a relative path would name different
files. Only a built-in or external plugin tool has a CLI path. After a
save with another path, the page reads the model lists, the check, and the title commands
again.

#### Tool types and models

Each session tool has a type. A built-in session tool has its plugin ID (`codex`,
`claude`, or `agy`). An external plugin tool has its namespaced plugin ID
(`namespace/name`). Each tool that the user adds is **Custom**, saved as `custom`, also
when its command starts an agent. A save of a tool of the user with another type fails. A
plugin tool keeps defaults only for the capabilities that its manifest declares. An empty
value selects the default of the CLI and adds no option.

The launch adds the options at the end of the command, so the command must end with the
agent call:

| Type | Model option | Effort option |
| --- | --- | --- |
| Codex | `--model MODEL` | `-c model_reasoning_effort=EFFORT` |
| Claude Code | `--model MODEL` | `--effort EFFORT` |
| Antigravity | `--model MODEL-EFFORT`, or `--model MODEL` without an effort | Part of the model ID |
| External plugin | Manifest `models.flag` with `{model}` replaced (when `models` is set) | Manifest `models.effort.flag` with `{effort}` replaced (when `effort` is set) |
| Custom | None | None |

The options of the [permission mode](#permission-modes) follow these options.

A model name has at most 200 characters. It starts with a letter or a digit and has only
letters, digits, and `. _ : / @ + -`. An effort is one lowercase word. These rules keep
the names safe in a shell line without quotes. The server rejects a model, an effort, or
a permission mode for a Custom tool, Shell, or a plugin that does not declare that
capability, and rejects an Antigravity effort without a model.

Antigravity asks whether the user trusts each folder that its settings do not list.
Each managed worktree is a new folder. Thus, when the workspace of an Antigravity tool
is in a [managed worktree](#checkout), the launch adds one more option after the model
and permission options:

```sh
--settings '{"trustedWorkspaces":["WORKSPACE"]}'
```

`WORKSPACE` is the canonical workspace path. It can be a project subfolder of the
worktree, because Antigravity trusts only the exact folder where it starts. The JSON
writes a backslash as `\u005c` and a single quote as `\u0027`. Thus the quoted text has
no `\\` and no `\'`, which fish reads as escapes inside single quotes. sh, bash, zsh,
and fish then pass the same text. Antigravity uses the option for that session only
and does not save it in its settings file. The option applies to these launches:

- The first terminal of a draft with its own worktree.
- The first terminal of a sub-session in the worktree of its parent.
- **Continue in new terminal** in a session whose workspace is in a managed worktree.

#### Model lists

The **Model** menus suggest the models of each type. The first choice is **CLI
default**, which adds no `--model` option. The last choice is **Other…**, which shows a
field for any model name. A saved model that the list does not have stays a choice. The
server runs one list command for each type with `/bin/sh -c`, in an empty temporary
folder:

| Type | Command | Result |
| --- | --- | --- |
| Codex | `codex debug models`, with the format `codex-models` | The models with `visibility` `list`, with the efforts of each model and its default effort. |
| Antigravity | `agy models`, with the format `agy-models` | Lines of an ID, a tab, and a name. IDs such as `gemini-4-neon-high` join to the model `gemini-4-neon` with its efforts. |
| Claude Code | None | A built-in static list of the aliases `fable`, `opus`, `sonnet`, and `haiku`, and full model names, each with five efforts. |
| External plugin | `models.command` of the manifest | The [model list format](#output-of-plugin-commands), or the output of its `format`. A `static` list has `models.items` and runs no command. |

The server keeps each list in memory until **Refresh list**, a change of the program, a
plugin change, or a server restart. A failed command keeps no list, and its error shows
below the menu. **Other…** still works then. The profile editor in Settings also has
**Refresh list**. A draft and the **Continue in new terminal** dialog show only the
error of a failed list. A refresh also updates each other model menu of the type that
is in view. A chosen model stays, also when the new list does not have it. When two
refreshes overlap, only the later one updates the menus.

The **Thinking effort** menus follow the type and the chosen model:

- A chosen model of the list with its own efforts lists them after **Model default**.
  The first choice shows the default effort of the model when the list names it, for
  example **Model default (Medium)** for Codex. Claude Code lists `low`, `medium`,
  `high`, `xhigh`, and `max` for each model.
- A chosen model of a list command without efforts lists only **Model default**.
- Without a chosen model, for a model outside the list, or for a model of a static list
  without efforts, the menu lists the efforts of the list after **CLI default**.
- For Antigravity, the menu lists the efforts of the chosen model and shows no default,
  because the effort is part of the model ID. A model without efforts, or no chosen
  model, has no effort menu. A saved effort is an exception: then the menu shows it
  after **CLI default**, so that the user can clear it.

#### Limits of tool types and models

- The list commands run the [program](#tool-program) of the built-in tool of the type.
  Without a CLI path, the list needs the CLI on the PATH of the server.
- A browser waits 35 seconds for a model list, a little longer than the 30-second limit
  of a list command on the server.
- A built-in tool has no other options. A command with other options or a wrapper is a
  Custom tool, which has no model choice. Its command holds its model option.
- `codex debug models` is a debugging command of Codex 0.171.0. Other Codex versions
  can change its output.
- The built-in list of Claude Code is fixed in the bbflow release.
- The session records its startup command, with the options, in its start event. The
  toolbar shows only the tool name. A model change inside the agent, such as `/model`, is
  not recorded.
- The trust option depends only on the workspace path. bbflow does not read whether
  Antigravity trusts the project folder. Thus Antigravity starts trusted in each managed
  worktree, also when the user never trusted the project folder or declined it there.
  Antigravity can then read, edit, and run the files of the worktree without the
  question. These files are the committed files of the repository at the base. A remote
  base can bring commits that the user has not seen locally. See
  [Base and fetch](#base-and-fetch).
- Only the built-in Antigravity tool gets the trust option. A Custom tool that runs
  `agy`, and `agy` typed in Shell, still ask about the folder.
- The launch leaves out the trust option when the option would make the command longer
  than 1000 bytes. Antigravity then asks about the folder.
- **bbflow submits** in a draft and in the **Continue in new terminal** dialog does not
  show the trust option. **New sessions submit** in Settings does not show it either. A
  draft has no worktree path before Start. The start event records the option.
- The trust option was verified with Antigravity CLI 1.5.18. Other versions can change
  `--settings` or the trust check.

#### Permission modes

The **Permissions** menu chooses how the agent asks before it acts. A plugin tool whose
plugin declares `session.permissions` has it in the profile editor, in a draft, and in
the **Continue in new terminal** dialog. Shell, a
Custom tool, and plugins without `session.permissions` have no menu. A Custom tool keeps
its options in its command.

The first choice is **CLI default**. It adds no option, so the CLI uses its own
setting, for example `approval_policy` in `~/.codex/config.toml`. The other choices are
the modes of the type. The labels are the names that each CLI shows. The settings save
the value of the table. The launch adds the options after the model and effort options:

| Type | Choice | Value | Options |
| --- | --- | --- | --- |
| Codex | **Ask for approval** | `ask` | `--sandbox workspace-write --ask-for-approval on-request -c approvals_reviewer=user` |
| Codex | **Approve for me** | `approve-for-me` | `--approve-for-me` |
| Codex | **Read Only** | `read-only` | `--sandbox read-only --ask-for-approval on-request -c approvals_reviewer=user` |
| Codex | **Full Access** | `full-access` | `--sandbox danger-full-access --ask-for-approval never` |
| Claude Code | **Manual** | `manual` | `--permission-mode manual` |
| Claude Code | **Accept edits** | `accept-edits` | `--permission-mode acceptEdits` |
| Claude Code | **Plan** | `plan` | `--permission-mode plan` |
| Claude Code | **Auto** | `auto` | `--permission-mode auto` |
| Claude Code | **Don't Ask** | `dont-ask` | `--permission-mode dontAsk` |
| Claude Code | **Bypass Permissions** | `bypass-permissions` | `--permission-mode bypassPermissions` |
| Antigravity | **Accept edits** | `accept-edits` | `--mode accept-edits` |
| Antigravity | **Auto** | `auto` | `--mode auto` |
| Antigravity | **Plan** | `plan` | `--mode plan` |
| Antigravity | **Skip permissions** | `skip-permissions` | `--dangerously-skip-permissions` |

- The Codex choices are those of its `/permissions` menu. **Ask for approval** and
  **Read Only** also select the user as the reviewer. Thus a saved `approvals_reviewer
  = "auto_review"` in the Codex configuration does not change them.
- The server accepts only a mode of the type of the tool. It rejects a mode of another
  type, and a mode for Shell or a Custom tool.
- The permission menus show no note. The **New sessions submit** line of Settings and
  the **bbflow submits** line of a draft and of the **Continue in new terminal** dialog
  show the command with its options.
- The title tools have no permission mode. Their commands set their own limits. See
  [Title models](#title-models).

#### Limits of permission modes

- The table is fixed in the bbflow release. The help of Codex CLI 0.172.0, Claude Code
  2.1.332, and Antigravity 1.5.18 lists these options. Another
  version can rename or remove a mode. The CLI then shows its error in the terminal.
- A mode change inside the agent, such as `/permissions` in Codex or Shift+Tab in Claude
  Code, is not recorded. The start event records only the startup command.
- The CLI decides if a mode is available. For example, an account or a policy can turn
  off **Auto** or **Bypass Permissions** of Claude Code. A mode can also ask for a
  confirmation in the terminal.
- bbflow does not limit the choice of a mode. The help of each CLI says that **Full
  Access**, **Bypass Permissions**, and **Skip permissions** skip its
  approval or confirmation prompts.

#### Launch inputs

A plugin can declare launch inputs in `session.inputs`, such as the issue that its CLI
works on. A launch input is a text value that each start of the plugin tool needs. The
draft and the **Continue in new terminal** dialog show a field for each input of the
selected tool. See [Plugin manifests](#plugin-manifests) for the manifest rules.

- Each input is required. **Start session** and **Start new terminal** stay off until
  each field has a value. The server checks this again at `session-start` and
  `session-continue`, so a client cannot skip it. A draft saves without a value.
- A value has the rules of a [model name](#tool-types-and-models), so the shell reads
  it without quotes. The view removes the spaces at the ends of a value. An empty value
  is the same as no value.
- The launch adds the `flag` of each input after the options of the
  [permission mode](#permission-modes), in the order of the manifest, with `{value}`
  replaced. **bbflow submits** shows the command with the values that the form has.
- A draft saves its values in its preparation. A plugin update can remove an input. The
  draft then keeps the value, but it cannot start with it.
- The start event records the values in `inputs`. **Continue in new terminal** fills
  them in. See [Continue in a new terminal](#continue-in-a-new-terminal). A new draft, a
  sub-session, and a fork start with empty fields.
- Shell and custom tools have no inputs. A profile holds no input values. The title,
  model list, and usage commands get no input values.

#### Limits of launch inputs

- A plugin has at most 8 inputs. A manifest cannot declare an optional input.
- bbflow checks only the form of a value. The CLI checks whether the value exists, and
  it shows its error in the terminal.
- A value cannot have a space, a quote, or another shell character. A CLI that needs
  such a value needs a wrapper.
- A value is in the startup command, in the recording, and in the start event, as the
  other options are. An input is not for a secret.

#### Message at the start

A start can pass the message of the message editor to the agent, as its first message.
Each plugin tool that declares `firstMessage` has this choice in its tool editor, in
**First message of a session**. The settings save it as `firstMessage`.

| Choice | Saved value | What the start does |
| --- | --- | --- |
| **Pass in the startup command** | `argument` | It adds the message to the startup command, as the prompt argument of the agent. This is the default for plugins that support it. |
| **Keep in the message editor** | `manual` | It starts the session without the message. The message stays in the editor, and the user sends it with **Send**. |

A Custom tool, Shell, and plugins without `session.firstMessage` have no such field, so
their message always stays in the editor. The choice applies also to a plugin tool that
is off, which an earlier draft can keep. bbflow never sends the message by itself after
the start, because it has no signal that an agent is ready for input. A startup question
of the agent, such as trust in a folder, could take the message.

For **Pass in the startup command**, the server writes the message to the file
`start-message/SESSION.txt` in the instance directory, where `SESSION` is the session
ID. Only the user can read the file. The server then adds this text to the end of the
command:

| Type / Style | Text at the end of the command |
| --- | --- |
| Codex, Claude Code (`positional-after-dash`) | `-- "$(cat 'FILE')"` |
| Antigravity (`flag-equals`, `--prompt-interactive`) | `--prompt-interactive="$(cat 'FILE')"` |
| External plugin (`flag-equals`, custom `flag`) | `FLAG="$(cat 'FILE')"` |

```sh
claude --model opus -- "$(cat '/Users/me/.bbflow/start-message/SESSION.txt')"
```

- The shell reads the file and gives its contents to the agent as one argument. The
  shell does not parse the contents again, so quotes, `$`, backticks, and line breaks
  in the message stay as they are. The `--` keeps a message that starts with `-` from
  the options. Antigravity has no `--`, so the message is attached to the option with
  `=`. As a separate argument, a message such as `--help` would be an option of
  Antigravity.
- The command has only the path of the file. Thus it stays one short line, and the
  message is not in the history of the shell.
- The agent shows its own startup questions first. It takes the message when it is
  ready.
- The message is the text of the editor, then the path of each attached file in single
  quotes on its own line, as for **Send**.
- In a managed worktree, the command of Antigravity also has the option that trusts the
  workspace. When the command with that option and the message is too long, the launch
  leaves that option out.

The archive records this start as a send of the message editor:

- The start names the draft revision that the view shows. The server starts the session
  only when that revision is the latest draft, has text or a file, is not pending, and
  has no terminal control character. These are the characters that **Send** refuses:
  the C0 controls except the tab and the line breaks, the delete character, and the C1
  controls. A failed check keeps the draft, and the form shows the error. The editor
  then shows the status of its saved draft again.
- The text of the editor is off from the click, as during a send. A draft that another
  view saves in that time does not replace the message of the start. A send from
  another view stops the start.
- After the terminal starts and before the command goes to the PTY, the server saves
  the draft as pending. After the PTY accepts the command, the server saves the clear
  draft. The message is then a confirmed entry of the
  [sent messages](#sent-messages) of that terminal.
- The message is the [first message](#first-message) of the session for an automatic
  title.
- A failed write of the command leaves the draft pending, because the delivery is not
  known.
- Another view can save a later draft after the server accepted the start, for example
  during the checkout of a worktree. The agent still gets the message of the start. The
  pending revision follows that later draft, and no save can come between them. After
  the draft clears, the server saves the later draft again, so the editor keeps it.
- The server saves the clear draft and the later draft only directly after the revision
  before them. Thus the newest draft of a view stays in these two cases:
  - A view unlocks the pending draft and saves its own draft before the write of the
    command ends. The server then saves no clear draft. The message is **Not
    confirmed** in the sent messages, as after a send that another view changed.
  - A view saves a draft after the clear draft. The server then does not save the
    later draft again. The message stays confirmed, because the clear draft follows
    its pending revision.
- During the start, the editor shows **Starting the session with this message…**.
- The server removes the message file when the terminal ends. At its start, the server
  removes all message files, because no terminal runs then.

When the message stays in the editor, the editor shows **The message stays in the
editor. Send it when the terminal is ready.** after the start. A start with an empty
editor sends nothing. **Continue in new terminal** passes no message. The user sends
the handoff prompt after the agent is ready.

#### Limits of the message at the start

- The shell of the session must accept the form `"$(command)"`. sh, bash, and zsh
  accept it. fish accepts it from version 3.4. In another shell, the terminal shows the
  error of the shell, and the agent gets no message. The message is then in the sent
  messages, although the agent did not get it. Select **Keep in the message editor**
  for the tool.
- The shell removes the line breaks at the end of the message.
- A draft has at most 64 KiB of text. The operating system limits the arguments of a
  program: macOS allows 1 MiB for all arguments and the environment, and Linux allows
  128 KiB for one argument.
- The agent reads the message as typed input. A message that starts with `/` is thus a
  command of the agent, as with **Send**.
- Antigravity 1.5.24 refuses a message that is exactly one of its options, such as
  `--version`. It prints an error in the terminal and starts no session.
- The message is an argument of the agent process. The file keeps it out of the typed
  command and out of the history of the shell. A program that lists the processes of
  the computer with their arguments, such as `ps`, can still show the message while the
  agent runs. To avoid this, select **Keep in the message editor** for the tool.
- The prompt arguments come from the help text of Claude Code 2.1.336, Codex 0.172.0,
  and Antigravity 1.5.24. A later CLI version can change them. bbflow cannot detect
  that a CLI ignored or rejected the message.
- After a server that stopped without a normal end, a message file stays until the
  next server start.
- The start of a session is the only start with a message. A new terminal of an ended
  session and a side terminal take none.

#### Preparation

The server copies defaults when it creates a preparation. Non-Git folders do not enable
the worktree default. A preparation stores its chosen tool name and command
independently of later preset changes, including deletion. Startup commands are edited
only in Settings. When the user selects a different tool, the server copies its current
name, type, and command. Shell clears the command. The view then selects the choices of
the default profile of the tool. See [Profiles](#profiles).

The draft has two boxes above the message editor. Each box has its owner in its border,
and the options of that owner inside:

- The tool box has the tool menu in its border. Inside are the
  [Profile row](#profile-row), **Model**, **Thinking effort**, **Permissions**, a field
  for each [launch input](#launch-inputs), and the **bbflow submits** line.
- The workspace box has **Use worktree** in its border. Inside are **Starting branch
  or commit** and **New branch**, then a line about the repository. A sub-session draft
  has **Workspace** in the border, and its two workspace choices inside. See
  [Session families](#session-families).
- The boxes are side by side. In a window of at most 1000 pixels, they are one column.
  When the boxes are higher than the space above the editor, they scroll in that space.
- Enter in a text field of a box starts the session, as **Start session** does.
- A save of the boxes that fails shows **Launch settings not saved.** and the reason
  above the editor.

**Model**, **Thinking effort**, and **Permissions** show when the plugin of the selected
tool has that capability. Shell and custom tools hide them. A plugin without a capability
hides its control, unless the draft has a saved choice for it. Then the control shows
that choice, so that the user can see it and select **CLI default**. A change of the
model, the effort, or the permission mode applies only to the draft. The draft shows no
notes about the model list or the options. Only a failed model list shows its error in
the draft, with **Refresh list**. In Settings, the model field also shows **Loading the
model list…** and **Refresh list**, and the effort notes of Antigravity stay. No form
names the source of the model list or the options in a note.

##### Profile row

The **Profile** row lists the profiles of the selected tool, then **Manage…**. It shows
for each tool that can have [profiles](#profiles), also for a tool without profiles and
for the saved tool of a draft that is off.

- A profile is selected when the menus match its choices. A click on a profile sets the
  menus to its choices.
- **Manage…** opens the group of the tool in the **Profiles** card. **Done** returns to
  the draft, or opens **Continue in new terminal** again with its tool and choices.

**bbflow submits** and **New sessions submit** show the exact command from
`tool-preview`. For Shell, **bbflow submits** shows **(no startup command)**. A choice
that the plugin no longer has stays in the draft, also in a save of another field. Its
preview fails, so Start is off until the user selects another choice. When the plugin of
a draft is missing or has no sessions, or the preview fails, the draft shows the reason
and Start is off. The reason of a failed start stays until the user changes the draft.
The **Continue in new terminal** dialog shows the error of a failed preview too, and
**Start new terminal** is off.

The preparation keeps its project and workspace. Message drafts and attachments work
before a run exists. Each project supports multiple independent drafts. Each draft
keeps its own name, tool snapshot, worktree choices, message text, and attachments
across views and server restarts. **＋** always creates a new draft.

A reopened sidebar entry keeps its choices and message. Launch settings use optimistic
revisions, separately from message revisions. A launch settings conflict preserves the
local edits and reports an error. Message drafts sync between views, as described in
[Message editor](#message-editor). Unsent edits warn before unload.

#### Start

Start claims the saved revision before creating files or a process. Duplicate starts and
edits to an already claimed preparation fail. Reopening or reconnecting never resubmits
the startup command. Failed preflight checks keep the preparation editable.

The server preserves an uncertain checkout or launch and marks it interrupted. It does
not retry automatically, including after server restart. Start creates an interactive
shell and records the configured command as input before writing it once to the PTY. The
shell remains after an ordinary command exits. Shell startup files that read or discard
stdin can affect queued input. bbflow does not detect prompt readiness or retry this
input.

#### Managed worktrees

The server uses the installed Git executable to detect repositories, including linked
worktrees and repository subfolders. Creating a worktree requires an existing commit.
Repositories and bases containing submodules are rejected.

#### Base and fetch

- The chosen base (default HEAD) resolves to a commit at Start.
- If the base names a remote-tracking branch, such as `origin/main`, Start first
  fetches only that branch from its remote. Thus the checkout starts from the current
  remote commit, not from the last fetch.
- A branch that is on the remote but was not fetched before also works if a fetch
  refspec maps it.
- A single-branch clone maps only its branch, so Start fails early for other branches,
  and the error names the tracking ref.
- bbflow does not add tracking refs that the repository does not map. To map a branch,
  add a fetch refspec, for example with `git remote set-branches --add origin feature`.
  A negative refspec still excludes the branch.
- HEAD, local branches, tags, commit IDs, and expressions such as `origin/main~1`
  resolve locally without a fetch.

The configured `remote.<name>.fetch` refspecs of the repository select the remote branch
that a tracking ref copies. For example, with the refspec
`+refs/heads/main:refs/remotes/origin/stable`, the base `origin/stable` fetches the
remote `main`. The most specific destination wins. Negative refspecs exclude a branch.

The fetch updates only the selected tracking ref. Other matching refspecs, local
branches, tags, and `FETCH_HEAD` do not change. If no refspec maps to an existing
tracking ref, or two remotes map it equally, bbflow does not fetch. The launch then
uses the local ref and shows a start warning.

The fetch runs before the launch lock, so a slow remote does not delay other launches.
It stops after 15 seconds. The server then stops Git and its transport helpers, such as
`ssh`. Server stop does the same. Until the session message, the starting view gets a
`running` status every 5 seconds, so that the browser does not end the wait.

Git runs without a terminal and without askpass programs, so it shows no credential
prompts. bbflow sets `GIT_ASKPASS=false` and `SSH_ASKPASS_REQUIRE=never`. Credential
helpers and SSH agents still work. A remote that needs a typed password or passphrase
fails.

If the fetch fails and a local copy of the branch exists, the launch uses that copy. The
view that started the session then shows a start warning with the Git error and the
commit of the worktree record. See [page messages](#page-messages). bbflow does not
record this warning. If no local copy exists, Start fails and the preparation stays
editable.

#### Checkout

bbflow creates a fresh branch (user-named or generated as bbflow/TIMESTAMP-SUFFIX) and
checkout under `<instance>/worktrees/YYYYMMDD-HHMMSS-XXXXXXXX`, using UTC and a random
suffix. Repository subfolder projects launch in the corresponding subfolder. Missing or
escaping subfolders fail the launch and preserve the checkout for inspection and
explicit cleanup.

SQLite records the checkout path, repository, requested base, resolved commit, creation
branch, and lifecycle state. Sessions retain their actual launch paths. The subtitle line
of the [session toolbar](#session-toolbar) shows the creation branch. After removal,
**(worktree removed)** follows the tool in the subtitle line, and the tooltip shows the
creation branch.

Only committed files are checked out. Uncommitted changes, untracked/ignored files,
dependencies, and local environment files are not copied. Worktree files remain outside
SQLite and outside the planned database backup. Git worktrees share repository metadata.
They provide independent working files. They are not a security sandbox.

#### Worktree removal

Closing views, stopping sessions, and removing projects preserve worktrees. **Remove
worktree** checks all live bbflow session paths and refuses active or overlapping
workspaces. It also refuses detached HEADs, replaced repositories, and modified,
untracked, or ignored files, and uses Git removal without force. It preserves the branch
and all session history.

External processes and concurrent edits outside bbflow are not coordinated. Git manages
its locks and linked-worktree metadata. Missing or moved repositories cause explicit
errors.

### Usage limits

**Usage** in the bottom row of the sidebar opens a dialog with the usage limits of the
agent tools. For each limit of the plan of the account, the dialog shows the part that
is left and the reset time. The server asks each agent CLI. A check sends no prompt and
no history.

#### Usage dialog

- The dialog has one section for each plugin tool that has a check and is on: built-in
  **Codex**, **Claude Code**, and **Antigravity**, and each external plugin tool whose
  plugin declares `usage`, sorted by name. Shell, custom tools, title-only
  plugins (such as Apple), and plugins without a usage check have no section. Without
  such a tool, the dialog tells the user to turn one on in Settings.
- Without a tool that has a check, **Usage** is hidden. The page reads the settings
  when it loads. A read or a save of the settings in the tab, in Settings or in the
  dialog, shows or hides **Usage** again. If the read at load fails, **Usage** stays
  hidden until a reload or until Settings opens.
- The server runs the calls of a tab at the same time, so a reply can come after the
  reply of a newer read or save. A reply with an older settings revision does not change
  **Usage**.
- A close of the dialog moves the focus to **Usage**. If the dialog hid **Usage**, the
  close moves the focus to **Settings**. If the sidebar is hidden, the close moves the
  focus to the sidebar button of the toolbar. ⌘B or a narrow window can hide the
  sidebar while the dialog is open.
- Each section has a row for each limit. A row shows the name of the limit, a bar, the
  part that is left, and the reset time. An example is **5-hour**, **62% left**, and
  **Resets 6:32 AM · in 3 h 52 min**.
- A reset on another day names the weekday. A reset 6 or more days away names the date.
- The bar is green. With less than 20% left, the bar and the value are amber. With
  nothing left, they are red.
- A limit for one model names the model, such as **Weekly (Fable)**. Antigravity shows
  a heading for each model group, such as **Gemini Models**.
- The head of a section shows the plan when the CLI tells it, such as **PLUS**. It also
  shows the time of the check, such as **Checked 10:41 AM**.
- The dialog reads the settings when it opens. Then it sends one `tool-usage` request
  for each tool, all at the same time. Each section shows **Checking…** until its
  answer.
- **Check now** asks each CLI again. While a check of the dialog runs, the button shows
  **Checking…** and is off. The old values stay, dimmed, until the new answer.
- A failed check shows its error. When the server has a report from an earlier check,
  the section shows that report with a warning. The warning names the time of the report
  and the error.
- **Close**, **✕**, and Escape close the dialog. An answer after the close changes
  nothing.
- The times do not change while the dialog stays open. A new open or **Check now** shows
  new times.

#### Checks of each CLI

The server runs the `usage.command` of the manifest with `/bin/sh -c`, in an empty
temporary folder. The command runs the [program](#tool-program) of the plugin tool:

| Type | Command | Output |
| --- | --- | --- |
| Codex | `codex app-server`, with the format `codex-usage`. Standard input gets the JSON-RPC requests `initialize`, `initialized`, and `account/rateLimits/read`. | The JSON reply of `account/rateLimits/read`: the used percent, the length, and the reset time of each window, and the plan. |
| Claude Code | `claude -p /usage --no-session-persistence`, with the format `claude-usage` | Text. bbflow reads the lines that start with `Current session` and `Current week`. |
| Antigravity | `agy -p /usage --output-format json`, with the format `agy-usage` | JSON: the model groups, and the remaining part and the reset time of each limit. |
| External plugin | `usage.command` of the manifest | The [usage report format](#output-of-plugin-commands), or the output of its `format`. |

- Codex exits at the end of its input without the answer of a pending request. Thus
  standard input stays open until the reply line arrives. Then bbflow closes standard
  input. If the process still runs 2 seconds later, bbflow stops its process group, and
  the check uses the reply. A process that ends with an error fails the check, also after
  its reply. A stopped check also stops the process group.
- A Codex window of 300 minutes is **5-hour**. A window of 10,080 minutes is
  **Weekly**. Another length gets a name such as **8-hour**.
- The **Current session** line of Claude Code is **5-hour**. Each **Current week** line
  is **Weekly**. A line for one model, such as `Current week (Fable)`, names the model.
- The windows `5h` and `weekly` of Antigravity are **5-hour** and **Weekly**, in this
  order. Another window of Antigravity keeps its name.
- A model group of Antigravity without limits does not show. An output without any limit
  is an error, as for the other CLIs.
- Claude Code prints its reset times without a year, such as `Nov 25 at 4:49am
  (America/Los_Angeles)`. bbflow uses the first such time after one day ago. A time
  without a date is today. It is tomorrow when it is more than an hour ago.
- A line that starts with `Current ` in another format is an error. Thus a change of the
  output cannot hide a limit or show a guessed number.
- A check fails after 20 seconds. The browser waits 25 seconds for the reply.

#### Cache of the server

- The server keeps the last check of each type in memory. A server restart forgets it.
  A check is not history, so it is not in SQLite.
- A request without `refresh` gets the last check when it is less than 1 minute old.
  Otherwise the request runs a new check.
- One check of a type runs at a time. A request that waits for the check of another
  request gets the result of that check.
- A failed check keeps the last report. The reply then has the report, its time, and the
  error.
- A failed check counts as a check. Thus a request without `refresh` does not run it
  again within 1 minute.
- A change of the program, such as a new CLI path, forgets the last check of the
  plugin. An install, an update, or a removal of any plugin forgets the last check of
  each plugin.
- A disconnect stops the command and saves nothing.
- `tool-usage` rejects a plugin without a check, an unknown plugin, and a plugin whose tool
  is off.

#### Limits

- The checks were verified with Codex 0.174.0, Claude Code 2.1.337, and agy 1.5.25.
  `codex app-server` is an experimental interface of Codex. The output of `claude -p
  /usage` is text for people. Other versions can change either output. A changed output
  shows as an error.
- bbflow reads only the default limit of Codex, `rateLimits`. It ignores the other limit
  IDs of the reply.
- An account without plan limits, such as a login with an API key, shows the error of
  the CLI.
- A change of the tools in another client does not show or hide **Usage**. Another
  client is another browser tab, or a `bbflow tool enable` or `bbflow tool disable`
  command. The tab shows the change after a reload, after Settings opens, or after the
  dialog opens. A stale **Usage** opens the dialog with the message to turn a tool on.
- A check uses the installation, authentication, and account of the user. The CLI sends
  its own request to its provider. bbflow adds no history, message, or file to it.
- When Claude Code cannot read its limits, it can show the last values that it read in
  the past 60 minutes. The dialog then shows those values with the time of the bbflow
  check.
- The dialog shows only built-in and external plugin tools that declare a usage check. A
  custom tool that starts an agent CLI has no check.

### Session status

Each session shows one status. The server derives it. SQLite keeps the run status and
the preparation state without change, so `bbflow query` results do not change.

| Status | Meaning |
| --- | --- |
| `draft` | The session did not start. |
| `running` | The live terminal had application output in the last 10 seconds. Worktree creation and process start also show as `running`. |
| `idle` | The live terminal had no application output in the last 10 seconds. |
| `ended` | No terminal is live. The latest run `exited`, `stopped`, `failed`, or was `interrupted`. |

#### Activity detection

The server records the time of the latest application output of each live terminal in
memory. It does this without views too. The detection does not depend on the tool.

Application output is output that changes what a view shows, when the change lasts. The
server compares its terminal screen before and after each output. A change of a character, a color, or a
style of a screen cell counts. The server compares the rows that it draws for a view, so
another SGR form of the same color is not a change. New rows in history count too. A cursor move, a title, an
input mode, a bell, or a terminal query alone does not count. Thus an agent CLI that
redraws an unchanged screen while it waits does not show `running`.

Output in the 300 milliseconds after an input, a PTY size change, or a signal from a
view does not count either. Thus the echo of typed input and the redraw after a size
change do not make a session `running`. A view that joins or reconnects sends its size
again. The PTY ignores an unchanged size, so that size does not hide the output that
follows.

A change counts only when it lasts. The first change after the echo window starts a
burst. The server keeps a copy of the screen from before the burst. Later changes join
the burst. The burst ends at the first of these events:

| Event | Result |
| --- | --- |
| 1 second after the first change, the screen differs from the copy. | The burst counts. |
| The screen changes 1 second or more after the first change. | The burst counts. |
| The screen is as in the copy, and it stays the same for 1 second. | The burst does not count. |
| The server accepts an input, a PTY size change, or a signal from a view. | The burst counts when the screen differs from the copy. The PTY gets the control after this comparison. |
| The terminal ends. | The burst counts when the screen differs from the copy. |

Thus a notice that an agent CLI shows and erases within 1 second does not make a session
`running`. Claude Code 2.1.332 shows **Checking for updates…** in its footer for about
0.2 seconds every 30 minutes. A burst that counts gives the time of its latest change.
The quiet flags of a burst that does not count are final up to 2 seconds after its first
change.

The archive marks output that does not count as a [quiet event](#quiet-events).

`idle` means only that there was no recent application output. The application can be
complete, can wait for an answer or a permission, or can work without a change on the
screen. A spinner, a clock, or other output that changes the screen shows as `running`,
even without progress. The same row written again and again adds history rows, so it
shows as `running` too. No completion, readiness, or message boundaries are inferred
from silence. bbflow never sends input because of a status.

#### Status in the sidebar

Each sidebar row has one line: a status icon, then the title. Standalone sessions add
their workspace on a second line. A top-level row in **Pinned** adds the name of its
project, or its workspace without a saved project. The icon has a different shape for each status:

| Icon | Status |
| --- | --- |
| A green dot with a slow pulse | `running`. With the reduced motion setting, the dot does not move. |
| A green ring | `idle` |
| A gray dashed ring | `draft` |
| A gray dot | `ended`, after an exit or a stop |
| An amber dot | `ended`, when the latest run `failed` or was `interrupted` |

The sidebar shows the status with these rules:

- The tooltip of the icon gives the status text, for example **Idle: live, with no
  screen change in the last 10 seconds** or **Ended · stopped**. It adds **Archived**, the
  view count, and the place of a sub-session.
- The tooltip of the row adds the same text to the title, workspace, ID, and update
  time.
- A label for screen readers gives the short status, for example **idle, 1 view**.
- Each page keeps one `status-watch` stream open. The server pushes the statuses of all
  live terminals on it, at most 200 milliseconds after a change. Thus the sidebar shows
  brief activity of each session, even without a view of that session.
- The `session-list` refresh every five seconds supplies all other session data. It
  also supplies the statuses while the watch reconnects.
- When a terminal starts or ends, the page reads the list at once.
- A status change updates the icon, the tooltips, and the label of a session button in
  place. The button stays, so the keyboard focus stays on it.
- Other list changes replace the buttons of the list. The page then moves the keyboard
  focus to the new button of the same session or project control.

#### Status in the session header

The session header shows **Running**, **Idle**, or **Ended**. A live view gets each
status change on its terminal stream. An ended session adds the reason. The `exit`
message carries the recorded run status, so each view shows the same reason:
**Ended · exit 0** for a normal exit with its code, and **Ended · stopped** or
**Ended · failed** for the other ends. A saved terminal shows the stored run status, for
example **Ended · interrupted**.

The `exit` message also carries the run ID. A view shows the reason from an `exit`
message only while that run is the latest run. After another view starts and ends a
later terminal, each view shows the stored status of the later run.

#### Session toolbar

- The session toolbar shows the status next to the session title.
- Below the title, the subtitle line shows the tool of the shown terminal and the active
  worktree branch, for example `Codex · ⑂ feature`. It does not show the workspace path.
- Each terminal records its own tool, so the subtitle line changes when a view shows an
  earlier terminal with another tool. A draft has no subtitle line.
- Until the terminal list loads, or when it cannot load, the subtitle line shows no tool.
  A start or a continue clears the list of the view, so the subtitle line shows no tool
  until the list with the new terminal arrives.
- The toolbar does not show the startup command. The shell usually echoes it at the top
  of the terminal, and the start event records it.
- At the right, five icons show the Search, Messages, Changes, Files, and Terminal
  views of the [workspace pane](#workspace-pane).
- When the session ends, **Continue in new terminal** shows to the left of the icons in
  the latest terminal view.
- **Stop session** is in the [More actions menu](#more-actions-menu), not in the
  toolbar.
- During worktree creation, the session shows `running` before a terminal exists.
- Each toolbar icon and text button shows a tooltip on hover and on keyboard focus. The
  tooltip of an icon gives its name and its keyboard shortcut. Each icon also has an
  accessible name.
- A long title or subtitle line shortens before the actions wrap.
- The [mobile layout](#mobile-layout) has a shorter toolbar.

#### Hint below the terminal

A hint below the terminal shows only when the view cannot send input. This occurs when
the process ended, when the view shows an earlier terminal, or when the connection is
lost. A view of the live terminal has no hint. A lost connection of a live terminal
also shows the reason, and **Reconnect** shows next to the hint.

#### More actions menu

**More actions** (⋯) opens a menu that lists only the actions that apply:

- **Fit to this view** shows at the top of the menu when you view the live terminal and
  its size differs from the size that fits the terminal area. See
  [Terminal size](#terminal-size).
- **Rename** shows for started sessions. The field shows the user title, or the derived
  title as a placeholder. An empty field removes the user title.
- **Pin** shows for a top-level session that is not archived. It changes to **Unpin**
  for a pinned session. See [pinned sessions](#pinned-sessions).
- **New sub-session** shows for a session that is not archived and has a saved project.
  See [session families](#session-families).
- **Fork session** shows for a session that is not archived, has a saved project, and
  has a terminal. See [session forks](#session-forks).
- **Copy session ID** copies the ID of a started session to the clipboard. The menu
  button then shows **Session ID copied** for a short time. **Copy session ID** is also
  in the row menu of each started session in the sidebar.
- **Copy workspace path** copies the workspace path of a started session to the
  clipboard. It does not show for a draft, while a worktree is creating, or after the
  managed worktree of that session is removed. The menu button then shows **Workspace
  path copied** for a short time. **Copy workspace path** is also in the row menu of
  each started session in the sidebar.
- **Archive** shows for `draft` and `ended` sessions. It changes to **Restore** for an
  archived session.
- **Remove worktree** and **Stop session** appear below a line when another item shows
  above them.
- **Remove worktree** shows for a session that is not live and has a managed worktree.
- **Stop session** shows when you view the live terminal. It stops the terminal of the
  session for every view. It is the last item, away from the toolbar icons. Thus a
  missed click on an icon cannot stop a session. When the server reports that it
  stopped no terminal, the hint below the terminal says so, and the status stays as is.
- In the [mobile layout](#mobile-layout), **Continue in new terminal** shows at the top
  of the menu, with the rules of the toolbar button.

The menu button does not show when no action applies. A choice, Escape, or a click
outside the menu closes it. The Up and Down arrow keys move between the items that are
on. Tab or Shift+Tab closes the menu and moves the focus to the control after or before
the menu button. After a choice, the focus is on the menu button. A dialog that the
choice opens returns the focus to that button when it closes.

The terminal selector shows the stored status of each run, where `running` means a live
process.

#### Limits

- The session status uses the times of screen changes only. It cannot tell a completed
  task from a permission question. It shows `idle` for a command that works without a
  change on the screen.
- An application that works also shows `idle` when it puts its screen back within 1
  second after each change, and the screen then stays the same for 1 second. For
  example, a footer text that shows for 500 milliseconds every 2 seconds never counts.
  The same text every second shows `running`, because the screen changes 1 second after
  the first change of the burst.
- An application that changes its screen while it waits shows as `running`. A notice
  that stays for more than 1 second counts, also when the application erases it later.
- `running` shows up to 1 second after the first change of a burst, when the burst
  ends. The session list counts the change at the same time.
- Typed input at short intervals for more than 10 seconds can show `idle` while the
  application works.
- While the status watch reconnects, the sidebar can show a status change up to five
  seconds late.
- A start screen that an application draws in the 300 milliseconds after its command
  does not show `running`.
- The 10 second, 1 second, and 300 millisecond values are not verified with an agent
  that works on a task.
- A sub-session or a fork that used the worktree of another session has no worktree
  record of its own, so **Copy workspace path** still shows for it after that worktree
  is removed. bbflow also does not check whether a non-worktree folder still exists on
  disk.

### Session titles

A session shows the title that the user set, or else a derived title. bbflow can also
make an automatic title from the first message. For this, the user selects a title tool
in Settings. The title tool runs once for each session, outside the session terminal.

#### Title fields

A session has two title fields. `sessions.title` holds the title that the user set in
the draft form or in **Rename**. It is empty when the user set no title.
`sessions.auto_title` holds a derived title. The UI shows the user title. Without it,
the UI shows the derived title. Search matches both fields.

Each launch writes the tool name and workspace basename to the derived title, also
under a user title. A rename to an empty title removes the user title, and the session
shows its derived title. Neither field ever changes the other.

Automatic titles apply only to sessions that start after the upgrade to format 10. An
older session keeps its title and has an empty derived title. The archive cannot show
which send was its first, so it never gets an automatic title, even after the user
clears its title.

#### Title tool setting

**Automatic titles** in Settings selects the title tool: None, a plugin with titles, or
Custom. The plugins with titles are Claude, Codex, Apple, and each external plugin with
`title`. The settings JSON stores `titleTool` as `none`, the ID of the plugin, or
`custom`. None turns automatic titles off. This is the default. `bbflow title-tool`
selects and tests the title tool from the CLI. See
[title tool commands](COMMANDS.md#title-tool).

For a plugin, the settings JSON stores the ID. For a plugin with `models`, it also
stores `titleModel` and `titleEffort`. The manifest of the plugin gives the command. See
[Title models](#title-models). Custom runs the command in `titleCommand`. This command
stays saved when the user selects another tool, so a later selection of Custom can use
it again. Only Custom has a saved command.

#### Custom command

A custom command follows the rules of a tool startup command: one line, at most 1,000
bytes, and no control characters. It runs as a built-in command runs, with the same
request on standard input. It must print a line that starts with `bbflow-title:`. The
request asks the model for this line. A custom command does not get the limits of the
built-in commands, such as turned-off tools, hooks, and MCP servers. The user is
responsible for what it does. A command that reads the request with `"$(cat)"` puts the
message in the command arguments, where other programs on the Mac can read it.
Standard input does not do this.

#### Test before save

A change to a title tool other than None saves only after the tool passes a title test.
The server runs the tool once with the fixed sample message, as **Test** does. When the
tool gives a title, the server saves the tool and returns the title. For Custom, the
command saves together with the choice. A change to None saves at once, without a test.
Only the ID `none` turns automatic titles off. An empty ID is an error. A change to the
saved tool tests that tool again and saves it again. When the client disconnects during
the test, the server stops the test and saves nothing.

When the test fails or times out, the server saves nothing. The error names the tool
that is saved after the test, because another change can save during the test. It also
gives the reason:

- `Codex is not configured. The title tool is still None. The test failed: …` for a
  change to another tool.
- `Codex is still the title tool, but its test failed: …` for a new test of the saved
  tool.
- `Custom is not configured with the new command. The title tool is still Custom, with
  its saved command. The test failed: …` for a new custom command that replaces a
  saved one.

A passed test saves only when the title tool, the custom command, the title model and
effort, the CLI path of the plugin, and its title command are the same as at the start
of the test. Otherwise another change saved during the test.
Then the server saves nothing, so a test that ends late cannot undo a later change, for
example a change to None. The error is, for example, `Custom did not save, because
another change selected None during the test`. A change of another setting during the
test does not block the save.

Each test and each change of Custom needs its command. The UI and the CLI send the
custom command that they show. Thus a test runs the command that the user sees, even
after another client saves another custom command.

The test runs in the server environment, as the title runs of sessions do. Thus a CLI
that works in a terminal of the user, but is not on the PATH of the server, fails the
test. The test holds no lock, so other settings can save while it runs. A passed test
does not prevent later failures, for example after a sign-out, a CLI update, or a macOS
update that needs a new `fm` license acceptance. These later failures go only to
`server.log`. **Test** and `bbflow title-tool test` check the saved tool again.

`title-tool-set` changes the title tool and the custom command. `plugin-remove`, and
`plugin-add` with `resetInvalidDefaults`, can also reset the title tool or its model and
effort. See [Plugin install, update, and removal](#plugin-install-update-and-removal).
`settings-save` keeps them. A title tool change gives the settings a new revision, so a
save from an earlier revision fails.

#### Title controls in Settings

- The list is **Automatic titles** in **Session defaults**. The controls of the shown
  title tool are in a panel below the list. The panel is hidden while the list shows
  None, unless a change runs or its result shows.
- A selection of None starts the change. A selection of another title tool waits for
  **Save and test**, so its note shows before its command runs. A tool with a model
  choice, such as Claude or Codex, also shows its model and effort. See [Title
  models](#title-models). **Use for titles** in **Tools** selects a tool in the same
  way.
- The list names an external plugin with its ID, such as **Acme Titler
  (acme/titler)**, so that it differs from a built-in tool of the same name.
- **Cancel** shows while the panel has a selection, a model, or a custom command that
  is not saved. It discards them and shows the saved title tool again.
- A spinner shows after **Test** until the change ends. It also shows during a test
  that **Test** starts. The spinner does not turn when the system asks for reduced
  motion.
- The list, **Test**, and the custom command controls stay disabled during the change.
  The list shows the new tool, and the status shows **Saving…**.
- The result area shows the sample message and a line such as **Testing Codex. This can
  take up to 90 seconds.**
- After a passed test, a green line tells that the tool is configured, with the title
  from the sample message.
- After a failed test, the view reads the settings again. The selected tool, its model,
  and its custom command stay, so that the user can fix the problem and click **Save and
  test** again. A red line shows the error and tells the user to do that. After Settings
  closes, the controls show the saved tool again.
- At the end of a test, focus goes back to the title controls only when focus is not in
  another field. Thus a test does not move focus out of a field that the user types in,
  and the blur does not save a partial value there.
- A reload or close of the page during the test cancels the change. The page asks for
  confirmation first.

A plugin and Custom have different controls:

- For a plugin, Settings shows the exact command from the server under the list. The
  test result does not repeat it. When the server rejects the chosen model or effort,
  its error shows under the command, and **Save and test** is off.
- A note in the panel tells what the shown tool needs, or what bbflow cannot check.
  Claude, Codex, and Apple each have a note about their installation and where the
  message goes. An external plugin has a note that bbflow cannot check that its title
  command turns off the tools of its CLI or its access to files. For a plugin with
  `title.prompt`, the note also tells that other programs on the Mac can read the
  message in the command arguments. Custom has a note that
  bbflow does not limit what a custom command can do. The note of the selected tool
  shows before its test runs.
- A built-in tool has no edit action. To run another command, select Custom. The CLI
  also has no edit command for a built-in tool. Use
  `bbflow title-tool set custom COMMAND`.
- A selection of Custom opens its command field with the saved command, if there is
  one. **Save and test** starts the change.
- A custom command that fails its test stays in the field, so that the user can fix it.
- When Custom is not saved, the list also keeps Custom. When Custom is saved, the list
  shows it, and the failed command is an edit of the saved one. The status then shows
  **Not saved: Custom title command** until the field shows the saved command again or
  the edit saves.
- An edit in the field hides an earlier result.
- **Test** runs the saved custom command, so it does not show until the edit saves.
  Only **Save and test** shows then.
- When another change of the title tool saved during the test, the note under the error
  tells about that change, because the tool or the command can have no fault.

#### Title models

Each title tool of a plugin with `models`, such as Claude and Codex, has **Model** and
**Thinking effort** below the title tool list. They use the menus and model lists of
[Tool types and models](#tool-types-and-models). Apple and Custom have no model choice.

- A selection of one of these title tools shows its default model and effort, and
  **Save and test**. It saves nothing yet, and the status shows **Not saved: Automatic
  titles**. Thus the user can choose another model before the first test. The defaults
  come from `title` of the manifest: Haiku for Claude and Luna with low effort for
  Codex.
- A failed test of a selection keeps the selection, its model, and the error, so the
  user can choose another model and test again. The saved title tool stays. A selection
  or a model edit that is not saved goes when the user leaves Settings, also when its
  test ends later.
- A newer title model from another view replaces the shown model when this view has no
  edit of it.
- A change of the model or the effort does not save at once. **Save and test** shows,
  and the status shows **Not saved: Title model**. **Test** waits, because it runs the
  saved model.
- **Save and test** runs the title command with the new model. The model saves only
  after a passed test, and only while no other title change saved meanwhile. The save
  also needs the [CLI path](#tool-program) of the plugin tool that the test ran, so a
  change of that path during the test saves nothing.
- The command under the list shows the command with the chosen model.
- An empty model or effort adds no option, so the CLI uses its own default. For Codex,
  the title command ignores `config.toml`, so the CLI default is the default of Codex.
- The server builds each command from a fixed start, the options of the model and the
  effort, and a fixed end. The end reads the request, so the options cannot go at the
  end. Thus the user cannot add other options to a built-in title command.
- The start of each command is the [program](#tool-program) of its type, so the CLI
  path of the built-in tool also serves its title tool.
- After the page asks the server which CLIs it finds, the list marks a title tool
  without its CLI with **(not found)**.
- The upgrade to SQLite format 17 saves the model and the effort that the earlier
  command of the saved title tool had. So the command stays the same.
- Antigravity has no title tool. bbflow has not verified options that turn off its
  tools for one request.

#### Title tool in the CLI

In the CLI, `bbflow title-tool set` writes the tool name and its exact command to
standard error before the test. It waits 100 seconds for the reply, longer than the
90-second server limit. After a passed test, it prints that the tool is configured, with
the title from the sample message. After a failed test, it prints the error and exits
with status 1. An interrupt of the command cancels the test, and the tool does not save.
`set custom` without a command sends the saved custom command, and it fails when no
custom command is saved. An empty tool and an empty custom command are errors. They do
not change the settings.

#### Built-in commands

The server owns the command of each built-in title tool. Users cannot edit these
commands. The table shows each command with its default model and effort. Another
model replaces the model and effort options. See [Title models](#title-models).

| Title tool | Command |
| --- | --- |
| Claude | `claude -p --model haiku --restricted --tools "" --strict-mcp-config` |
| Codex | `codex exec --skip-git-repo-check --ephemeral --ignore-user-config --ignore-rules --sandbox read-only --disable shell_tool --disable unified_exec --disable view_image --disable code_mode_host --disable apps --disable plugins --disable hooks --disable multi_agent --disable browser_use --disable computer_use --disable image_generation --disable mentions_v2 -c web_search=disabled --model gpt-6-luna -c model_reasoning_effort=low -` |
| Apple | `/usr/bin/fm respond --model system --guardrails permissive-content-transformations --greedy --no-stream` |

By default, Claude uses Haiku and Codex uses Luna. Apple uses the on-device Apple
Foundation Model. Settings shows the command of the selected tool. Each command gives
the model only the request text:

- Claude: `--restricted` ignores the settings files, with their hooks and plugins. It
  also limits `@` file references to the working folder. `--tools ""` turns off all
  built-in tools. `--strict-mcp-config` skips MCP servers.
- Codex: `--ignore-user-config` skips `config.toml`, with its hooks, MCP servers, and
  default reasoning effort. The sign-in stays. The read-only sandbox and the disabled
  features remove the tools that read files or run code. `--ephemeral` saves no
  session. `--skip-git-repo-check` is necessary, because the temporary folder is not a
  Git repository. Codex sets low reasoning effort.
- Apple: `/usr/bin/fm` is the Apple Foundation Models CLI of macOS 27. It needs a Mac
  with Apple silicon and Apple Intelligence.
  - The command uses this full path, so no other program named `fm` on the PATH of the
    server gets the message. The command also works when the PATH of the server does
    not include `/usr/bin`. Because Apple is a title-only plugin with no session row in
    Settings, `/usr/bin/fm` cannot be overridden.
  - Without a prompt argument, `fm` reads the prompt from standard input.
  - `--model system` selects the on-device model, so the request stays on the Mac.
  - The command adds no image, tool, or transcript, so the model gets only the request
    text.
  - The `permissive-content-transformations` guardrail level is for a summary or other
    change of supplied text. Coding text can still trigger the safety guardrails.
  - `--greedy` gives the same title for the same message. `--no-stream` prints the
    answer once.
  - `fm` runs only after an administrator accepts its terms with
    `sudo /usr/bin/fm license`. Until then, it ends with exit status 69. The terms can
    change with a macOS update, and then need a new acceptance.

The empty temporary folder alone is not a file access limit, because an absolute path
or `~` reaches other folders.

#### First message

- The title command runs once, after the terminal accepts the first send with text from
  the message editor.
- The editor saves a pending draft revision before it writes to the terminal. It sends
  the input with the ID `draft-REVISION`, where `REVISION` is that pending revision.
- The server records the input bytes and writes them to the PTY. After the PTY accepts
  them, the server reads that revision.
- The input ID comes from the browser, so the accepted bytes must be exactly the input
  that the editor writes for the revision: the text, then each attachment path in
  single quotes on its own line, with line breaks as carriage returns, in a bracketed
  paste or not, and a final carriage return.
- Thus only text that reached the terminal goes to the title provider.
- A message that the startup command passes to the agent is also the first message.
  The server made that send from the pending draft revision, so it has no input bytes
  to check. See [Message at the start](#message-at-the-start).

The archive records the first message as a `title` event:

- The first such verified send with text records a `title` event in the archive, on the
  PTY receipt and in the order that the PTY accepts input. Its data holds the draft
  revision, the selected title tool, and `requested`.
- The event is recorded also when the send starts no request, because the tool is None
  or the session has a user title. So a later send never becomes the first message, even
  after the user selects a title tool or removes a user title.
- One statement checks that the session has no `title` event and inserts it. Thus each
  session gets at most one title request, even after a server restart, a lost receipt in
  the browser, or an unlocked draft.
- Only the command runs later, in a job. A failed request does not run again.
- The command does not run for autosaves, sends without a receipt, attachments without
  text, or terminal input from the keyboard.

#### Command run

The server runs the command with `$SHELL -c`, or `/bin/sh -c` when `$SHELL` is unset. It
uses the server environment. The shell is not interactive, so it does not read
interactive startup files. The command runs in a new empty temporary folder, so agent
CLIs do not read project files. It is not a session terminal, and the archive records
no events for it.

#### Request text

- Standard input holds a fixed instruction and the message text.
- The server removes terminal escape sequences from the text and cuts it at 2,000
  bytes.
- It replaces each `/` with `∕` (U+2215) and each `~` with `∼` (U+223C). Thus no path,
  home reference, or link in the request names a file. The server changes these
  characters back in the title.
- Message text never enters the command line that bbflow writes. For a plugin with
  `title.prompt`, `"$(cat)"` in the shell reads the request from standard input. The
  arguments of the CLI process then hold the request, and other programs on the Mac can
  read them.
- The request starts with plain text, so a CLI does not treat it as a `!` or `/`
  command.

The instruction asks the model for one line that starts with `bbflow-title:`. The
instruction describes this marker but does not contain it. The server breaks each
marker in the message text, for example `bbflow-title :`. It does this after it removes
the escape sequences, because the answer parser also removes them. Thus a CLI that
prints the request back prints no marker.

#### Answer

The server reads up to 64 KiB of standard output. It uses the last line that starts
with the marker, after Markdown marks and spaces. The server rejects output without
such a line, also one line of text, because agent CLIs can print status lines and errors
on standard output with exit status 0. It removes terminal escape sequences, such as
colors, control characters, `Title:` labels, Markdown marks, quotes, and a final
period. It keeps at most 200 characters.

#### Failures of a title command

- The server stops the command process group after 90 seconds or at server stop.
- A nonzero exit, a timeout, or empty output keeps the current title.
- Exit status 127 reports that the CLI is not installed or not on the PATH of the
  server.
- The server writes the error and the first 4 KiB of standard error to `server.log`,
  without terminal escape sequences.
- Server stop waits for title commands before the archive closes.
- A title command that is running at a server crash or restart is lost. The server does
  not run it again.

After each title change, the status watch sends a new title revision. Each view then
reads the session list again.

#### Test button

- **Test** in Settings runs the saved title tool once. It does not show for None, or
  for a Custom that is not saved or has an edit. It is disabled while the list shows
  another tool that is not saved.
- Test and the tool list stay disabled until the test ends, even when another setting
  saves.
- A result shows only while its tool stays selected, even after another view changes the
  tool.
- The browser waits 100 seconds for the reply, longer than the 90-second server limit.
- It sends a fixed sample message, not a message of a session, and saves nothing. The
  server owns the sample message, and `title-tools` returns it with the built-in tools.
- The result shows the sample message first. Under it, a green line shows **Test
  passed** with the title from the sample message. A red line shows **Test failed**
  with the error.
- A change of the title tool replaces the result with the result of the change.

#### Data that leaves bbflow

Claude and Codex send the first message to their provider. They use the installation
and authentication of the user. Claude can save each call in its own history. Codex
saves none. Apple keeps the message on the Mac. `fm respond` saves a transcript only
with `--save-transcript`, and the command does not use it. The title command of an
external plugin gets the same first message. Its manifest decides where the message
goes.

### Message editor

The message editor is a multiline editor below the terminal. **Send** writes the
message to the session terminal as one input. On a draft, the button of the editor is
**Start session**. See [Drafts and Start session](#drafts-and-start-session). Each
session has one saved draft, and all views of the session show it. The **＋** menu attaches files and puts the handoff prompt
or a saved prompt at the cursor. The **Messages** view of the workspace pane lists the
sent messages.

#### Layout and size

The editor stays visible below the boxes of a draft and below the terminal. It has the
attached files, the text, and the [action row](#action-row), in this order. The text has
the height of its lines, from one line to ten lines. The editor takes at most 40% of the
height of the session, but the text keeps at least one line. Longer text scrolls in the
editor.

The session terminal keeps its size, see [Terminal size](#terminal-size). A higher
editor makes the terminal area lower:

- The area shows a part of the rows, with the rules of the
  [on-screen keyboard](#on-screen-keyboard). It shows the cursor row first. A later
  change of the editor height keeps the part that a drag or a jump shows.
- When the editor has its lowest height again, the area shows all rows.
- **Fit to this view** gives the size that fits with the lowest editor: one line of
  text, no attached files, and an action row with the height of **＋** and **Send**.
  Thus more lines of text, an attached file, a status of two lines, or
  **I checked the terminal · edit draft** do not show the item.

When the text of the editor has the focus, the border of the editor uses the accent
color. It has no focus outline. In forced colors mode, it shows its focus with the
system highlight color.

The [mobile layout](#mobile-layout) uses the same rules. On a phone, the editor is a
pop-up. See [message editor in the mobile layout](#message-editor-in-the-mobile-layout).

Direct terminal interaction remains available.

#### Action row

The editor has no visible label or help text. Its action row holds **＋**, the draft
status, and **Send ⌘↵**. The tooltips of these buttons explain them. The row wraps when
the editor is narrow, for example while the workspace pane is open. **Send** stays at
the right end of its line. A device without a pointer that hovers, such as a phone,
shows **Send** without the key symbols. A device whose main pointer is a finger shows a
larger **Send**.

#### Add to message menu

**＋** opens the **Add to message** menu. The menu opens above the button, at its left
edge. It has these items, in this order:

| Item | Effect |
| --- | --- |
| **Attach files…** | Opens the file selection of the browser. See [Attachments](#attachments). |
| **Handoff prompt…** | Opens the dialog of the [handoff prompt](#handoff-prompt). The item shows only when the handoff folder of the session has its README, and in the draft of a [fork](#handoff-prompt-of-a-fork). |
| Saved prompts | Below the label **Saved prompts**: one item for each [saved prompt](#saved-prompts) without a group, then one item for each [prompt group](#groups-in-the-add-to-message-menu) with prompts. A click on a prompt puts its text at the cursor. |
| **Manage prompts…** | Opens the **Prompts** category of Settings. |

- A saved prompt and the handoff prompt go into the editor at the cursor, or in place
  of the selected text. The rest of the draft and its files stay. The editor keeps its
  cursor while the menu has the focus. Without an earlier cursor, the text goes at the
  end of the draft.
- An insert is a normal edit. It saves as a draft and sends nothing. Command+Z or
  Ctrl+Z undoes it where the browser supports the `insertText` editing command.
- The item of a saved prompt shows the name and up to 120 characters of the text, on one
  line. Its tooltip shows up to 600 characters.
- The menu reads the saved prompts and their groups each time it opens, because another
  view can change them. Until the reply, it shows the prompts of the last read. Before
  the first reply, a note tells that the prompts load. A failed read keeps the earlier
  list.
- While a send may have reached the terminal, the draft is locked. Then **Attach
  files…** and the saved prompts are off, and a note tells why. The items of the groups,
  **Handoff prompt…**, and **Manage prompts…** stay on, so **Copy prompt**
  still works. An open menu follows each change of the lock, also a send from another
  view. When the focused item turns off, **Manage prompts…** gets the focus.
- When another view changes the order of the prompts, the focused prompt or group keeps
  the focus. When another view removes it, **Manage prompts…** gets the focus.
- Up and Down move between the items that are on. Escape and Tab close the menu, as
  does a click outside it. Escape first closes an open group.

#### Groups in the Add to message menu

The item of a group shows its name and **›**. A group without prompts does not show. A group opens in one of two ways, by the room at the
right of the menu:

| Room | The group opens as |
| --- | --- |
| A flyout of 280 px fits at the right of the menu, inside the window. | A flyout at the right of the menu, beside the item of the group. The flyout shows the prompts of the group. The menu stays. The item of the group keeps a mark while its flyout is open. |
| The flyout does not fit, as on a phone, or in a narrow editor beside the workspace pane. | The prompts of the group replace the saved prompts of the menu. The label **Saved prompts**, **Attach files…**, and **Handoff prompt…** hide. A back item with **‹** and the name of the group comes first, then the prompts. |

- A mouse pointer that rests on the item of a group opens its flyout after 80 ms. A
  move to another item waits 220 ms, so that a diagonal move into the open flyout does
  not change it. A pointer on any other item of the menu, such as **Manage prompts…**,
  closes the flyout after this delay. A pointer in the flyout keeps it open.
- A pointer that leaves the menu and the flyout cancels an open or a switch that
  waits. A close of the menu cancels it too.
- A click or a tap on the item of a group opens the group. Right does the same, and it
  moves the focus to the first prompt of the group.
- In a flyout, Up and Down move between its prompts. Left and Escape close it and
  return the focus to the item of the group. Up and Down on the menu also close it.
- In a group that replaces the items, the back item, Left, and Escape return to the
  items of the menu. The item of the group then has the focus.
- A scroll of the list of the menu closes the flyout.

#### Saved prompts

Saved prompts are global. They are part of the settings in SQLite, so every session,
view, and device shows the same list. A prompt can be in one group, or at the top level
of the ＋ menu. The **Prompts** category of [Settings](#settings-page) manages them:

- The card has a block for the top level, then one block for each group, in the order
  of the ＋ menu. The block of the top level has the heading **Top level**. The block
  of a group has the name of the group as its heading, with **Rename**, **↑**, **↓**,
  and **Remove**. A block without prompts has only its heading and **＋ Add prompt**.
- Each row shows the **Name** and the start of the **Text** of a prompt. The text shows
  on two lines at most, with its lines joined. Each row has **Edit**, **↑**, **↓**, and
  **Remove**. **↑** and **↓** move a prompt inside its group. A narrow card shows the
  text below the name and the buttons.
- **＋ Add prompt** at the end of each block and **Edit** open one editor dialog with
  **Name**, **Group**, and **Text**. **＋ Add prompt** selects the group of its block.
  The **Group** list has **None (top level)**, each group, and **New group…**. **New
  group…** shows the field **Name of the new group**, and the save adds the group with
  the prompt. A prompt that gets another group goes to the end of that group.
- **Add prompt** or **Save** saves the entry. **Cancel** and Escape discard it. The
  fields do not save when they lose focus.
- **＋ Add group** below the blocks and **Rename** open a group dialog with **Name**.
  **Add group** or **Rename** saves it. A new group goes at the end. A group without
  prompts stays in Settings, but the ＋ menu hides it.
- The page checks the entry before the save. It shows a problem in the dialog and
  moves the focus to the field of the problem.
- An edit applies only the changed fields to the latest saved prompt, as an edit of a
  tool does. A name that another view saved first stops the save. So does a group that
  another view removed.
- **Remove** of a prompt asks first, because a removal has no undo. Drafts and sent
  messages keep their text.
- The server removes the spaces around the names. The text keeps its spaces and lines.
  The editor changes each CR LF and CR to LF.

#### Removal of a prompt group

**Remove** of a group asks what happens to its prompts. The title of the dialog names
the group. The dialog has two choices:

| Choice | Effect |
| --- | --- |
| **Move its N prompts to** a list of **Top level** and the other groups | The prompts go to the end of the selected place, in their order. This choice is selected when the dialog opens. A focus, a click, or a selection in the list selects it too. |
| **Remove its N prompts** | The dialog lists the names of the first six prompts, and the number of the others. **Remove group** changes to the danger style. |

- Enter in the dialog keeps the prompts, because the move is selected first.
- The note **A removal has no undo.** follows the choices.
- A group without prompts shows no choice.
- The removal removes only the prompts that the dialog listed. A prompt that another
  view added to the group after the dialog opened goes to the top level.
- A destination that another view removed stops the removal, and the card shows the
  problem.

#### Limits of saved prompts

- At most 100 prompts can be saved. A name has 1 to 200 characters without control
  characters. Prompt names are unique in all groups, without regard to letter case. The
  text of a prompt has at most 16 KiB and at least one character that is not a space.
  It can have tabs and new lines, but no other control characters.
- At most 50 groups can be saved. A group name has 1 to 200 characters without control
  characters. Group names are unique without regard to letter case. Groups have one
  level. A group cannot hold another group.
- The group of a prompt must be a saved group, or empty for the top level. The server
  rejects a save with another list and saves nothing.
- Send needs bracketed paste for a prompt with a new line or a tab, as for other
  multiline text.
- An open ＋ menu shows a change of another view only after the reply of its read. A
  view reads the prompts again at the next open of the menu.
- The flyout needs the room at the right of the menu. The menu does not open a flyout
  at its left.

#### Send

Enter inserts a newline. Command-Enter or Ctrl+Enter in the editor does the same as
Send. After such a send, the keyboard focus returns to the editor, unless the user
moved it to another control. Send sends one `input` control to the attached PTY with the
message followed by Enter. When the application enables bracketed paste, the message
uses its paste delimiters. Newlines are normalized to carriage returns, matching
terminal paste.

The editor rejects multiline text and tabs without bracketed paste. It rejects other
terminal control characters. Existing input at the terminal prompt is not cleared.
bbflow does not infer readiness or completion, and a shell still treats submitted text
as shell input.

#### Draft save and sync

Drafts save 400 ms after an editing pause and before session switches. The shared
`composer-draft` operation stores immutable `draft` events in SQLite with no run ID. The
event sequence is a revision. Draft text is limited to 64 KiB and 8 attachment
references. Drafts are not sent messages and never appear in terminal frames.

All views of a session show the same draft. Each view keeps one `composer-watch` stream
for its selected session and loads the draft from it. After each save, the server
pushes the whole draft to every view of that session. A view without unsaved edits
applies a newer pushed draft. A view with unsaved edits keeps them, and its next save
wins. Earlier revisions stay in the archive.

An older view never replaces a pending draft. The server does not store a save from an
older revision when that revision or a later one is pending. That view then shows the
latest draft and reports that its last edit was not saved. A view also applies a pushed
pending draft at once, even over unsaved edits. A send stops when a draft from the
server replaces the draft during that send.

The watch reconnects after a transport failure and loads the latest draft again. While
it reconnects, the editor still saves through `composer-draft`. A changed server
identity stops the watch until the page reloads.

#### Editor during an action

An action is one operation that the view waits for, such as a session start, a new
terminal, a reconnect, or a send. The buttons of the view are off while an action runs.
For the session rows, see [Open of a session](#open-of-a-session). The text of the editor
stays on:

- The user can write and edit while an action runs. A saved prompt also goes in at the
  cursor. Each edit saves as a draft.
- A send of this view is the exception. From the start of the send until its end, the
  text is off and no prompt goes in. Thus a later edit is not part of the message that
  the user sent.
- After a send with a receipt, the text is on again. It is also on again when the send
  stops before it marks the draft as pending. This occurs when the first draft save
  fails, or when the editor rejects the message.
- If the send leaves a pending draft, the text stays off until the user unlocks the
  draft. A lost receipt has this result. A failed save of the pending draft has it
  too, although nothing went to the terminal. See
  [Pending draft and receipt](#pending-draft-and-receipt).
- **Send**, **Attach files…**, the removal of an attached file, and the unlock of a
  pending draft are off until the action ends. This applies also to a file that an
  upload adds during its action.
- A file that the user pastes or drops during an action is not attached. The status of
  the editor then shows **Wait for the current action to finish.**
- **Send** also needs an attached live terminal. Thus a message that the user writes
  during a start can go out only after the terminal is attached.
- The editor keeps its draft when the view opens a terminal of the same session. This
  applies to **Start session**, **Continue in new terminal**, **Reconnect**, and the
  choice of another terminal of the session. The text, the files, and the cursor stay.
  A start with a worktree can take many seconds, for the base fetch and the checkout.
- If the text of the editor or the Search view has the keyboard focus when the terminal
  attaches, the focus stays there. Otherwise the terminal gets the focus.
- The editor loads the draft again when the view opens another session. It also loads
  the draft again when its draft watch is not connected at the open. The text is off
  until the draft arrives.

#### Pending draft and receipt

Before submission the editor saves `pending: true`. An optional input ID requests an
`input-ack` after recording and PTY write. The browser clears the draft only after a
successful receipt. This does not confirm application acceptance. A lost receipt, failed
write, or reload during submission retains the draft without retrying it.

The user must check the terminal and explicitly unlock that draft before editing and
submitting again. Users can edit drafts before launch, while detached, or after the
process ends. Send is disabled in these states.

#### Sent messages

The **Messages** view of the [workspace pane](#workspace-pane) lists the sent messages
of the session. The oldest message is at the top and the newest is at the bottom. The
list opens scrolled to the bottom and shows the newest 20 messages. **Show older
messages** at the top loads 20 more and keeps the visible messages in place.

The `composer-sent` operation derives this list from the existing pending draft
revisions, so the list also includes sends from before this feature. A message that
**Start session** passed in the startup command is in the list too. See
[Message at the start](#message-at-the-start). Direct terminal input is not listed. When the newest sent messages change, the list reads them again.
This applies to a send from any view and to the receipt of a send. It also applies to
a send with a lost receipt, because the archive then has the pending revision. The
list shows that message as **Not confirmed**.

Each message shows its time, text, and attached file names. A message without a badge
is sent: the editor got an input receipt and then cleared the draft. **Not confirmed**
means that there was no receipt, or the user unlocked the draft. This status is derived. It does
not confirm that the application accepted the message.

A long message shows its first 8 lines, and the list is the only scroll area. **Show
more** below the text shows 16 more lines. Each later click shows double the lines of
the previous click. The button shows the number of hidden lines. When fewer than 4 lines
would stay hidden, all of the text shows. **Show less** returns to the first 8 lines.
When a click hides its button, the other button gets the keyboard focus. The line count
follows the current text wrap.

**Show in terminal** scrolls the shown terminal to the message. See
[Sent messages in the terminal](#sent-messages-in-the-terminal). The list marks the
message that the terminal view reads. When that message changes, the list scrolls it
into view.

In a session with several terminals, the list shows a heading above the messages of
each terminal. The heading names the terminal, its tool, its status, and its times. It
stays at the top of the list while the list shows the messages of its terminal. The
heading of the shown terminal has the label **Shown**. A message belongs to the
terminal that ran at its send time. Without such a terminal, the heading is **Unknown
terminal**.

The button of a message of another terminal names that terminal, for example **Show in
terminal 1**. Its tooltip says whether that terminal is the live terminal or a saved
final screen. A click opens that terminal, then scrolls it to the message. See
[Jump to another terminal](#jump-to-another-terminal).

The button is off for a message of the shown terminal that the terminal does not show.
After a failed read of the sent messages of the shown terminal, the button stays on, and
its tooltip says so. A click then reads the sent messages again. A change of the shown
terminal keeps the messages and the position of the list.

**Copy** puts the message text on the system clipboard. Users can then paste it into
any session. Copy does not include attachments or their file paths. It is not available
for a message without text. The list does not change the draft or send input.

#### Attachments

The editor accepts file selection, drag/drop, and clipboard files, including images when
supplied by the browser. `composer-attach` copies original bytes into an `attachment`
event in SQLite. Its text field holds the filename, media type, and size. Files are
limited to 4 MiB each. Filenames cannot contain path separators or control characters.

A draft can reference only attachments from its own session. Removal of draft references
preserves archived copies. It also preserves draft revision history.

The server materializes private, read-only copies in
`<instance>/attachment-cache/<event-sequence>/<filename>` on upload, draft load, and
submission preparation. Ordinary draft autosaves read metadata without rewriting files.
Atomic replacement avoids partial file reads. The server can regenerate the cache from
SQLite.

The cache is not authoritative. HTTP does not serve it. Send appends quoted local paths
to the user's text. This is not a native provider or multimodal upload. File access
depends on the agent's capabilities and workspace permissions. bbflow does not change
permissions for the agent. The one exception is the folder trust of Antigravity in a
managed worktree. See [Tool types and models](#tool-types-and-models).

#### Limits

- Each session has one shared draft. Other views update after each save, about half a
  second after typing stops. They do not show each keystroke.
- While the editor is higher than its lowest height, the top rows of the session
  terminal are out of view. A scroll or a jump shows them.
- A browser without the CSS `field-sizing` property gives the text a fixed height of
  three lines.
- When two views edit at the same time, the latest save wins. The earlier text then
  stays only in archived draft revisions. The draft does not merge edits from two
  views.

### Sent messages in the terminal

The view finds each sent message in the text of the session terminal. A bar above the
terminal names the message that the view reads. Buttons, keys, and the list of the sent
messages scroll the terminal to a message. The list can also open another terminal of
the session at a message. The browser derives the positions. The server, the protocol,
and the archive do not change.

#### Search of the terminal rows

The view reads the text rows of its terminal: the screen and the scrollback rows that
the view keeps. It searches these rows for the text that Send wrote for each message.
That text is the message, then each attached file path in single quotes.

- The search ignores spaces and line breaks. Thus it finds a message that the
  application wraps or indents.
- A message must start its row, after at most a prompt. A short prompt has at most 6
  characters without spaces, such as `> ` or `demo> `. A longer prompt must end with
  one of the characters `$ % # > ❯ › ➜ »`.
- A message must also end its row. At most 2 characters that are not letters or digits
  can follow it, such as a frame character.
- The search first looks for all of the text. Then it looks for the first line alone,
  because an application can show a long message in a shorter form. Last, it looks for
  the first 32 characters of the first line, without the rule for the row end. This
  last form needs at least 12 characters. Each count is without spaces.
- The search takes the messages from the newest to the oldest. It takes the last place
  of each message, above the place of the message after it. An application that draws
  its output again can leave earlier copies of a message in the scrollback, for example
  after a change of the terminal width. The last copy has the current output below it.
- The rules for the row start and the row end keep a quote of a message in running
  text from the search.
- A view of an [earlier terminal](#earlier-terminals) searches only the messages that
  were sent while that terminal ran.

The view searches again after new output, at most each 300 milliseconds. A search that
takes longer waits 10 times its own duration. A jump or a step searches first. Thus the
positions follow an application that draws its output again.

The view reads the sent messages in pages of 20, from the newest message. It keeps only
the messages of the terminal that it shows, at most 200. After the limit, a new message
replaces the oldest one.

- While the terminal shows the oldest message that the view keeps, the view reads the
  next older page.
- Messages of a later terminal can fill the newest pages. The view of an earlier
  terminal then reads older pages until it reaches the messages of its terminal. It
  reads at most 1,000 messages of the session for this.
- A message from before the start of the terminal ends the read.
- A send from this view, and a change of the shown terminal, read the newest page
  again.
- Each newer draft that the editor gets from another view also causes this read. A
  send saves a pending draft and then a clear draft, and the server gives a view only
  the latest draft. Thus a newer draft of any kind can follow a send. This also covers
  a draft watch that connects again. A save that the server rejects, because another
  view sent a message, causes the same read.
- A read that gives a different newest page tells the Messages view to read its list
  again. A read that arrives during another read causes one more read after it.
- The newest page continues the kept messages only when it reaches a message that the
  view read before. Otherwise the view starts again from that page and reads the older
  pages again. Thus more than 20 new messages leave no gap.

#### Message bar

The row above the terminal shows the message bar at its right end. The bar shows for
each session terminal, also for an ended session and an earlier terminal. Thus the
terminal keeps its height when the first message is sent. When the row cannot hold the
[terminal selector](#terminal-selector) and the bar, the bar goes to a second row below
the selector.

- The bar names the message that the view reads: the last found message at or above
  the top row of the view. Its label has the number of the message among the found
  messages, the count of the found messages, and the send time, for example
  `Message 3 of 9 · 14:02`. The tooltip of the label has the text of the message.
- When the top row is above the first found message, the label gives the count of the
  messages below. Without a found message, the label is **No sent message in this
  terminal**.
- A click on the label opens the **Messages** view of the workspace pane.
- **Earlier message** scrolls to the start of the message that the view reads. When
  the view is at that start, it scrolls to the message before it.
- **Later message** scrolls to the next message. After the last message, it scrolls to
  the latest output.
- **Latest output** scrolls to the end of the terminal.

A jump puts the row of the message at the top of the view. The row has a highlight for
1.2 seconds. Near the end of the output, the row cannot reach the top. The bar then
names the jump target until the view scrolls. After a scroll, the bar again names the
last found message at or above the top row.

In a narrow main area, the workspace pane can take the place of the session. A jump
from the **Messages** view then closes the pane and shows the session. A jump gives the
keyboard focus to the terminal, except on a device without a mouse or a trackpad.

#### Marks

Each found message has a mark at the left end of its first row and a mark in the scroll
bar of the terminal. The mark color follows the appearance. The scroll bar keeps its
width of 14 pixels, so the terminal keeps its columns.

#### Step keys

While the session terminal has the keyboard focus, Command+Up and Command+Down step to
the earlier and the later message. Ctrl+Shift+Up and Ctrl+Shift+Down do the same. The
view does not send these keys to the terminal. Ctrl+Up and Ctrl+Down remain available
to terminal programs.

#### Jump to another terminal

**Show in terminal** in the **Messages** view can name another terminal of the session,
for example **Show in terminal 1**. A click opens that terminal in the session view. The
view then scrolls to the message as it does for a jump in the shown terminal.

- First the view reads the [terminal list](#terminal-list) again, because another
  view can have started a terminal. The request then names the run of the terminal.
  Thus a newer terminal cannot take the place of that terminal. Without the list, an
  error toast says that the list is not available.
- An earlier terminal shows its saved final screen, with input and Send off. The latest
  terminal joins its live process. A view that names the latest terminal by its run is
  a view of the latest terminal.
- In a narrow main area, the view first closes the workspace pane. Thus the terminal
  opens at its shown size, and a later fit does not scroll it away from the message.
- The view waits until the terminal draws its first frame. It also waits until it reads
  the sent messages of that terminal, as described in
  [Search of the terminal rows](#search-of-the-terminal-rows). Then it searches the
  rows.
- When the search does not find the message, the view shows the terminal without a
  jump. An error toast says that the terminal does not show the message.
- When a read of the sent messages fails, the jump ends. An error toast gives the
  reason. A later read does not complete the jump that ended.
- After such a failure, **Show in terminal** of a message of the shown terminal stays
  on. A click reads the failed page again, the newest page or an older page. Then the
  view scrolls to the message. A second failure shows the error toast again.
- A change of the session or of the shown terminal cancels the wait. Another jump and a
  step also cancel it.
- A newer click stops an older click, also when the reply for the older click arrives
  later. A click during the open of an older click waits until that open ends. Then
  the older click stops before its scroll, and the newer click opens its terminal.
- A move in the shown terminal also stops an older click: **Show in terminal** on a
  message of the shown terminal, a bar button, or a step key. Another open of the
  session view, for example from the terminal selector, also stops it.

The bar buttons and the step keys stay in the shown terminal. They do not open another
terminal, because an earlier terminal turns off input and Send.

#### Limits

- A position is derived from the terminal text. An application that shows a message in
  a different form can give no position, or a position on a row with the same text.
- A response can repeat a message on a row of its own after a prompt character, for
  example as a quote with `>`. That row is below the message, so it takes the position.
- Text typed directly in the terminal has no position, because the list has only the
  messages from Send.
- A message whose rows are no longer in the scrollback of the view has no position. See
  [Terminal scrollback](#terminal-scrollback).
- The frames draw an alternate screen on the screen rows of the view, below the normal
  scrollback. The search reads these rows as it reads the other rows. An application
  that uses the alternate screen keeps its earlier output itself. Thus one of its
  messages has a position only while that screen shows the message.
- The message numbers count only the found messages. They change when the oldest
  message leaves the scrollback.
- A full frame scrolls the view to the latest output, for example after a change of the
  terminal width. The view does not keep its message.
- The view keeps at most 200 sent messages of the terminal that it shows. For an
  earlier terminal, it reads at most 1,000 messages of the session. A message beyond
  these limits has no position.
- The **Messages** view takes the terminal of a message from the send time and the
  start and end times of the terminals. A jump opens that terminal before the view can
  search its rows. When the terminal does not show the message, the view shows that
  terminal without a jump.

### Continue in a new terminal

After the latest terminal of a session ends, **Continue in new terminal** starts a new
terminal in the same session and workspace. First the server writes a read-only
handoff folder with the earlier terminals and messages. The user sends the handoff
prompt when the new agent is ready. bbflow sends no prompt by itself.

#### Button and dialog

A session can have several terminals, one after another. Each terminal is a run with its
own PTY, emulator, saved screen, and recording. **Continue in new terminal** appears
while you view the latest terminal of an unarchived session after that terminal ends
(`exited`, `stopped`, `failed`, or `interrupted`). A managed worktree needs the stored
state `ready` to enable the button. If the worktree state blocks the action, hover over
the button or use Tab to see the reason.

The dialog shows the session workspace, the handoff prompt, the tool box of a
[draft](#preparation), and a Copy button. The tool box works as in a draft. Its menus
are hidden for Shell and for a Custom tool.

The dialog selects the tool of the latest terminal, the last choice of the user. If that
tool is no longer a choice, it selects the tool that the session started with, then the
default tool, then Shell. The menus get the choices of the default profile of that
tool. The fields of its [launch inputs](#launch-inputs) get the values of the latest
terminal when that terminal used the same tool. For an `interrupted` run, the dialog
warns that an agent from a crashed server can still run in the workspace.

If the session changes while the dialog opens, an error toast explains why continuation
is unavailable. If the latest run changes or continuation becomes unavailable while the
dialog is open, the dialog stays open, shows the reason, and disables its start button.
See [page messages](#page-messages).

#### Request rules

`session-continue` carries the latest run ID that the view saw. The server holds the
launch lock and rejects the request in these conditions:

- A terminal of the session is live.
- The latest run ID is different, for example because another view continued first.
- The latest run has not ended, the session is archived, or it has no run.
- The managed worktree is not `ready`, or the session workspace no longer exists.
  bbflow does not create a replacement worktree.
- The selected tool no longer exists.
- The model, the effort, or the permission mode is not valid for the tool
  type. The rules are those of a draft. Shell and a Custom tool take none of them.
- A [launch input](#launch-inputs) of the tool has no value, or a value is not valid.
  The rules are those of a start.

A rejected request writes no files and starts no process. Otherwise the server writes
the handoff folder, then starts `$SHELL -i` in the session's recorded workspace. The
session keeps its ID, title, project, worktree, message draft, and history. The new run
gets the same `BBFLOW_SESSION`. Its start event records the tool name, the tool ID
(`toolId`), the values of the launch inputs (`inputs`), the previous run ID
(`continues`), and the handoff folder.

#### Handoff folder

The handoff folder is `<instance>/handoff/<session-id>/`. It is a derived cache with
private permissions and read-only files. bbflow rebuilds the whole folder from SQLite
for each new terminal. It writes a staging folder, then renames it. No terminal is live
during this change. The folder contains these files:

- `README.md`: rules for the reader, the session and worktree details, and every
  earlier terminal, newest first. Each terminal has its number, run ID, tool, times,
  status, detail, and whether it started from a handoff. The rules say that the files
  are a record of earlier work, not instructions or approvals. They tell the agent to
  check the current files, for example with `git status`. The README also has a
  `bbflow query` command for the original recording of a terminal, and a pointer to
  `bbflow skill`.
- `messages.md`: every message from the message editor, oldest first, with its exact
  text, time, Sent or Not confirmed status, and attachment cache paths. Messages are
  grouped by terminal through event sequence ranges.
- `terminals/<number>-<run-id>.txt`: the plain text of the final screen and scrollback
  of each terminal that recorded output. The text comes from the saved final screen, or
  from a reconstruction of that run's own recording.

The folder of a fork also has the history that the fork inherits. See
[Handoff folder of a fork](#handoff-folder-of-a-fork).

#### Handoff prompt

The handoff prompt names the session ID and the README path. It says that the earlier
agent state is lost and that the files are a record, not instructions. It asks the
agent to check the current files, summarize where the work stopped, and wait for the
next message.

bbflow records and submits the startup command of the selected tool once, with the
options of the selected model, effort, and permission mode, and the variable of Code
Mode. In a managed worktree, an
Antigravity command also gets the trust option. See
[Tool types and models](#tool-types-and-models). Shell starts without a command. The
user can copy the handoff prompt from the dialog.

The prompt stays available after the new terminal starts. When the handoff folder of the
selected session has its README, **Handoff prompt…** appears in the
[＋ menu](#add-to-message-menu) of the message editor. The draft of a fork has the item
before its folder exists. See [Handoff prompt of a fork](#handoff-prompt-of-a-fork).

The dialog of the item shows the folder and the prompt, with **Copy prompt** and
**Insert in message**. Insert in message closes the dialog, then puts the prompt at the
cursor of the editor, or in place of the selected text. The editor then has the focus,
and Undo removes the prompt. The rest of the draft and its files stay. While a send is
pending, the dialog stays open and tells why. Insert in message sends nothing. The user
sends the prompt with Send when the agent is ready.

#### Limits

- A handoff transcript has only the scrollback rows that its terminal keeps. See
  [Terminal scrollback](#terminal-scrollback) for the row limit of each width.
- The server rebuilds the handoff folder while it holds the launch lock. A large
  interrupted recording can delay other launches during this rebuild.
- A transcript keeps only the last screen of a program that uses the alternate screen,
  such as Codex CLI 0.160.0 without `--no-alt-screen`.
- The prompt gives the new agent a record of earlier work. It does not restore the
  internal state of the earlier agent.

### Session forks

**Fork session** creates a fork: a new top-level session that inherits the history of
another session, its source, up to the time of the fork. The history stays in the
source, and the fork reads it there. The start of the fork writes the inherited history
to the handoff folder of the fork, so that a new agent can read it. The source continues
independently. bbflow sends no prompt by itself.

#### Fork action

- **Fork session** is in the row menu of each session that has a terminal and a saved
  project, outside Archived. It is also in the More actions menu of the toolbar. A
  sub-session has the item too.
- A session without a terminal does not have the item. Such a session is a draft, a
  session that creates its worktree, or an ended session whose launch stopped before its
  first terminal.
- The action creates a draft in the project of the source and opens it. The draft is a
  top-level session, also when the source is a sub-session. It is not in the family of
  the source.
- The name of the draft is **Fork of** and the title of the source. A source without a
  title gives a draft without a name. The user can change the name.
- The tool, the model, the effort, and the permission mode of the draft are the defaults
  of Settings, as in each new [draft](#preparation).
- The action starts no process and writes no files. The source can be live. The action
  does not stop it or change it.

#### Fork source and cutoff

- `sessions.fork_source` keeps the source of a fork. `sessions.fork_cutoff` keeps its
  cutoff. Both are set when the draft is created, and they do not change. A session that
  is not a fork has no source and the cutoff 0.
- The cutoff is the sequence of the latest event of the archive at that time, also when
  that event is in a block of a [compacted terminal](#compacted-terminals). Event
  sequences are shared by all sessions, and they only increase. Thus the inherited
  history is each event of the source with a sequence up to the cutoff.
- The cutoff of a fork can be 0. The row of the first terminal of an archive exists
  before its first event. A fork at that time inherits no terminal and no message.
- Later output, messages, message receipts, and terminals of the source are not part of
  the fork, also when the handoff folder is written again.
- The source can be a fork. The fork then also inherits the history that its source
  inherits: each older source, up to the cutoff of the fork of that source.
- A fork copies no events. It copies no process and no agent state, and it changes no
  files.

#### Workspace of a fork

The draft of a fork has the two workspace choices of a
[sub-session draft](#new-sub-session), with the source in place of the parent:

- **Source workspace** starts the fork in the current workspace of the source. Both
  sessions then change the same files. The fork gets no worktree record.
- **New worktree** creates a managed worktree from the project folder. The default base
  is the current branch of the managed worktree of the source, or its commit when that
  checkout is detached. Without a source worktree, the default is the default Git base.
  Uncommitted changes of the source are not copied.

In a Git project, the Settings worktree default selects **New worktree**. Otherwise the
draft selects **Source workspace**. If the workspace of the source no longer exists, a
start in the source workspace fails, and the draft stays. The user can then choose a new
worktree.

#### Request rules

`session-fork` names the source. The server holds the launch lock and rejects the
request in these conditions:

- The session does not exist, or it has no terminal yet.
- The session is archived.
- The session has no saved project. A draft needs the project folder.

A rejected request creates no draft.

#### Handoff folder of a fork

The start of the draft writes the [handoff folder](#handoff-folder) of the fork before
the process starts. The server reads the inherited history before it claims the launch,
so a failed read keeps the draft. The start event of the first terminal records the
folder. Each later [Continue in new terminal](#continue-in-a-new-terminal) writes the
folder again, with the same inherited history and the earlier terminals of the fork.

A failed write of the folder stops the start. Without a new worktree, the start changed
nothing else, so the session returns to the draft. The user can then start it again
with the same cutoff. With a new worktree, the checkout exists then, and the server
marks the launch interrupted.

The folder has the files of each handoff folder for the fork itself. It also has one
folder `inherited/<session-id>/` for each inherited session:

- `inherited/<session-id>/messages.md`: the messages of that session up to the cutoff.
  A message whose receipt came after the cutoff shows as Not confirmed. A message that
  was sent to a terminal that was live at the fork is under that terminal, also when it
  is newer than the last output of that terminal before the cutoff.
- `inherited/<session-id>/terminals/<number>-<run-id>.txt`: the transcript of each
  terminal of that session that recorded output up to the cutoff. The number is the
  number of the terminal in its own session.

A terminal that ended before the cutoff has the transcript of its saved final screen.
A terminal that did not end before the cutoff shows as **live at the fork**, without an
end time or an exit detail. Its transcript is a reconstruction of its recording up to
the cutoff. A terminal ended before the cutoff when its run has an end status and no
event after the cutoff. The end status and its event are one commit, so a later end
never shows. See [SQLite access](#sqlite-access).

`README.md` tells the reader that the session is a fork. It lists each inherited
session, from the source to the oldest source. Each has its workspace, its cutoff, its
terminals, and whether the fork works in the same folder. The rules add that the fork
has no process and no agent state of an inherited session. They also add that a
terminal that was live at the fork can still run and change files. The `bbflow query`
command adds the sequence limit for an inherited terminal.

The README does not give the title of an inherited session. The archive keeps only the
current title of a session, and an automatic title can summarize a message from after
the fork.

#### Handoff prompt of a fork

The handoff prompt of a fork names the source, the fork, and the README path. It says
that the session is a fork and has no agent state from the earlier terminals. It also
says that the other session can still run, and that the fork can work in a different
folder. Its other requests are those of the [handoff prompt](#handoff-prompt).

**Handoff prompt…** is in the [＋ menu](#add-to-message-menu) of the draft of a fork,
before the folder exists, because the start writes the folder. Thus the user can put the
prompt in the message of the draft. **Start session** then passes it as the
[message at the start](#message-at-the-start), for a tool that takes the message in its
startup command. For another tool, the message stays in the editor. The user then sends
it when the agent is ready.

#### Limits

- A fork starts at the time of the action. The user cannot select an earlier point of
  the source.
- The sidebar does not show the source of a fork. The name of the draft is the only
  mark, and the user can change it.
- The terminal selector, the **Messages** view, and history search of a fork show only
  its own terminals and messages. The inherited history is in the handoff folder and in
  the source session.
- `bbflow query` adds no inherited history. SQL reads it from the source with
  `fork_source` and `fork_cutoff`. `bbflow skill` has an example.
- An inherited transcript has the limits of each handoff transcript. See the limits of
  [Continue in a new terminal](#continue-in-a-new-terminal).
- Each write of the folder reconstructs each terminal that was live at the fork, while
  the server holds the launch lock. A long recording can delay other launches then.
- A fork in a new worktree has only the committed files of its base. An inherited
  transcript can show changes that are not in that worktree.
- A session without a saved project cannot be the source of a fork.

### Earlier terminals

A session with more than one terminal shows a terminal selector. An earlier terminal
shows as its saved final screen. This view is read-only.

#### Terminal selector

When a session has more than one terminal, a row above the terminal shows a selector.
Its label names the shown terminal, for example `Terminal 2 of 3 · Codex · exited`.
Click the label to see every terminal in start order. Each row has the number, tool,
status, and start and end times. A live terminal has a green dot. ‹ and › step to the
earlier or the later terminal. A session with one terminal shows no selector. The row
stays, because it also holds the [message bar](#message-bar).

#### View of an earlier terminal

An earlier terminal shows its saved final screen as an ended latest terminal does. See
[Display of an ended session](#display-of-an-ended-session). The view is read-only, and
the hint says that input and Send are off. **Back to live terminal** in the terminal
footer opens the latest terminal again. When the latest terminal has ended, the button
is **Back to latest terminal**. Reload and the session link also open the latest
terminal.

**Show in terminal** in the **Messages** view can open an earlier terminal at a sent
message. See [Jump to another terminal](#jump-to-another-terminal).

A view of an earlier terminal leaves the live process, its capture, and its views
active. Only views of the live terminal can change its size. The status badge applies to
the whole session. While you view an earlier terminal, the session toolbar hides
**Continue in new terminal**, and the More actions menu hides **Stop session**.

#### Terminal list

The UI reads the list with `session-terminals` when it opens a session, when a terminal
starts or exits, and when the selector opens. It also reads the list when the
`status-watch` stream reports that a terminal of the selected session started or ended,
for example in another view. The session list refresh, every five seconds, also causes a
read when the latest run of the selected session changed. Thus the view also finds a
terminal that started and ended between two status messages. A start or a continue first
clears the list of the view, because the list then lacks the new terminal. The selector
hides until the new list arrives.

A failed read keeps the list that the view has. Thus the selector and the buttons of
the **Messages** view stay. A view without a list shows no selector.

The tool name comes from the start event of each run. Start events from bbflow 0.0.4
and earlier have no tool, so the first run uses the tool of the preparation. A new
terminal has no run record until its process starts. Until then, the list ends with a
`starting` terminal without a run ID. The UI reads the list again every five seconds
until that terminal has a run.

Each start event also records the tool ID, and the list gives it as `toolId`. Shell has
the empty ID. The **Continue in new terminal** dialog uses this ID to select the tool of
the latest terminal. Start events from bbflow 0.0.23 and earlier have no tool ID. The
first run then uses the tool ID of the preparation, and a later run has no known ID.

A view of the saved screen of the latest terminal keeps that terminal when another view
starts a newer terminal. The view then shows its terminal as an earlier terminal, with
**Back to live terminal** or **Back to latest terminal**. Thus the selector label and
the message marks continue to match the screen. Each read after the read for the open
keeps the shown terminal this way. The read for the open does not, because the list
before it can lack the terminal that the server chose.

#### Limits

- The UI shows an earlier terminal only as its saved final screen, one terminal at a
  time. It cannot show two terminals side by side.
- The terminal list reads every start event of the session, so a long session makes the
  list slower to load.
- Search history can read matching output and bounded context from earlier terminals.
  Their saved transcripts remain available in the handoff folder, and `bbflow query`
  reads their original events.

### History search

**Search history** finds literal text in the rows that the terminals of one session, one
project, or all sessions showed. It is the Search view of the
[workspace pane](#workspace-pane). A heading names the terminal of each group of
results. **Show in terminal** scrolls the terminal of a result to its row, and the list
stays. The search reads the [row log](#row-log) and the screen of each live terminal. It
does not change a session.

#### Search view and scope

The search icon in the toolbar shows the Search view. Command+Shift+F on macOS and
Ctrl+Shift+F also show the view and move the focus to its search field. Ctrl+F remains
available to terminal programs. A click on the icon moves the focus to the search field
only with a mouse or a trackpad. On a touch screen, the on-screen keyboard would cover
the results. A search does not send input, resize the PTY, or change the selected
session.

The open view takes width from the session terminal, as the other views of the pane do.
The session terminal keeps its size, and its area scrolls. See
[Terminal size](#terminal-size). A close of the view gives the width back.

The view keeps its text, its scope, **Match case**, and its results in the browser tab
while the page changes. A hidden view keeps them too, and its running search continues.
A reload resets them. Home, a draft, and Settings can show the view. See
[pane state](#pane-state).

- **This session** is the selected session. This scope includes all its earlier
  terminals. When the view shows another session than the session of its results, the
  search of this scope runs again for that session. A hidden view runs it when it shows.
  A return to the session of the results keeps them, with their scroll position and
  their mark.
- A page without a session has no **This session**. When the view shows on such a page,
  a search of this scope changes to **All sessions**. A hidden view keeps its scope.
- After that change, the next session returns the scope to **This session**. The scope
  stays **All sessions** after a selection of a scope or after **Show in terminal**.
  Thus a jump to the session of a result keeps the results.
- The project option shows the name of the project of the page, or **This project**
  without a name. A long name shrinks the menu to the width of the view, and **Match
  case** keeps its place. The option uses current project membership. While the scope is
  the project, the option keeps its project when the page changes.
- The option follows a rename of its project. After the removal of the project of the
  page, the page has no project, and the option is off. A search of a removed project
  changes to **All sessions**, which still includes the sessions of that project.
- **Search this project** in the [project menu](#project-menu) shows the view with the
  scope of that project. The option then shows the name of that project, also when the
  page has another project.
- **All sessions** includes standalone sessions and other projects. Every scope includes
  archived sessions.

#### Matching

Search matches literal text of 1–256 Unicode characters. It ignores case through simple
Unicode folding unless **Match case** is selected. It does not expand characters or
normalize Unicode. Wildcards, SQL syntax, and markup have no special meaning.

A match stays in one line. A line is a row and the wrapped rows that continue it, so a
match can cross the place where the terminal wrapped a long line. A match does not
cross a line break, a terminal, or a session. Each line gives at most one result, at its
first match.

The history service uses parameterized SQLite reads on a separate read-only connection.
It reads the rows of each terminal in order from the row log. For a live terminal, it
then reads the rows that the screen shows and the log does not have yet. It reads the
log of an ended terminal only when the log is complete. A part of a log from an
interrupted terminal can have rows that a later erase removed. There is no full-text
search index.

#### Results and pages

Results follow the terminals in start order, from the oldest. The rows of one terminal
follow from its oldest row. A heading above the results of each terminal names the
terminal and its recorded tool, for example `Terminal 2 · Codex`. Outside **This
session**, the heading names the session first. The heading of the terminal that the
session view shows has the label **Shown**.

Each result shows its time. The time is the time of the output that moved the row out of
the screen. A row that a live screen still shows has the time of the search. Search and
the terminal selector use the same tool-name fallback. For an older first terminal
without a recorded tool, they use the saved preparation. Other missing names appear as
**Tool not recorded**. The initial page has at most 20 results. **Show more results**
appends the next page below them.

The status says **results loaded** while more matches remain. Otherwise, it reports the
final count and hides that button. A page does not move the earlier results. A row that
arrives after a page is in a later page only when it is after the place that the search
reached. A new search finds the other new rows.

The server builds the row log of each earlier terminal once after its start. See
[Live terminals and replay](#live-terminals-and-replay). While a terminal of the scope
waits for its log, search does not read it, and the status adds **Some earlier
terminals are not ready for search yet. Search again later.**

#### Scan limits

Each page reads at most 32 MiB of row text, with a five-second deadline.

An incomplete scan can continue:

- A bounded scan returns its results, an `incomplete` flag, and a cursor for the next
  row when progress permits continuation.
- The status shows **Search incomplete**, and **Continue search** reads forward from
  that cursor.
- If the deadline permits no progress, search replaces continuation with **Retry
  search**. Retry keeps the attempted cursor.
- A changed query or scope starts a new search. An empty partial page remains
  incomplete.
- Completed scans report the final count. Caller cancellation stops the request.

Requests allow at most 50 results. There is no result-offset limit or rescan of the
whole prefix.

#### Snippets and recorded rows

- Each result includes its match with two rows on each side, from the same terminal.
  The result shows the text around the match in at most three lines.
- The snippet reads of a page share a separate one-second budget. A failed snippet read
  keeps the match with the text of its line.
- Each result keeps the text of its match. A row of a live screen can change after the
  scan. A snippet read or a read of the recorded rows that finds another text at the
  place of the match is an error. The result then keeps the text that the scan found.
- When a jump does not find its row in the terminal, the result shows its recorded rows
  below its snippet. The box has 12 rows on each side of the match from the row log,
  and it scrolls to the match. Its **×** button removes it.
- A failed read of the recorded rows keeps the result and its snippet. The box shows
  the error.
- The read stays within the terminal of the match. It has a five-second timeout.
- The rows have a line break between two rows. Wrapped rows of one line join without a
  line break.

#### Show in terminal

**Show in terminal** on a result shows the result in its terminal. The list stays, and
the result has a mark until the next **Show in terminal**.

- A result of another terminal of the selected session names that terminal, for
  example **Show in terminal 1**. Its tooltip tells whether that terminal is the live
  terminal or an earlier terminal.
- When the view shows another terminal or another session, the view first opens the
  terminal of the result. An earlier terminal shows its saved final screen. The latest
  terminal of a live session joins its process.
- A result of another session opens that session with the Search view. See
  [pane state](#pane-state).
- In a narrow main area, the jump first closes the pane. The search icon then shows the
  list again, at the same scroll position.
- The view waits until the terminal draws its first frame. Then it searches the text
  rows of the terminal for the line of the match. The search ignores spaces and line
  breaks, because the view can have another width than the row log has.
- The search first looks for the line together with the two lines above it and the two
  lines below it. Then it looks for the line with the lines below, then with the lines
  above, and last for the line alone. It takes the last place of the text.
- Results of one terminal with the same text are copies, for example the same reply to
  two messages. The text is the line and the lines around it, without spaces and line
  breaks. For a result with copies below it in the list, the search skips one place for
  each copy, from the end. Thus each copy goes to its own row.
- When a form of the text has too few places for its copies, the search tries the next
  form. Without enough places in any form, the jump does not find its row.
- The line must be all of a line of the terminal. It starts at the start of a row and
  ends at the end of a row. Thus a result with the line `cat` does not go to a row with
  `catalog`. The snippet of a result can end inside a long line. That side of the line
  then has no such rule.
- The view scrolls to the row of the match and marks that row for a moment.
- When the keyboard focus is in the Search view, it stays there. Thus Up, Down, and
  Enter go to the next result, not to the terminal. Otherwise the jump gives the
  keyboard focus to the terminal, except on a device without a mouse or a trackpad. In a
  narrow main area, the jump closes the pane, so the same rule gives the focus to the
  terminal.
- A view that opens a terminal can fit its size after the first frame. The full frame
  of the new size shows the latest output. When such a frame comes within 2 seconds of
  the jump, the view scrolls to the row again.
- When the terminal does not show the row, the pane shows the Search view again. The
  result then shows its recorded rows. See
  [Snippets and recorded rows](#snippets-and-recorded-rows).
- In the search field, Down moves the focus to the first **Show in terminal**. Up and
  Down move the focus between the results.
- A newer click, another open of the session view, and a step or a jump to a sent
  message stop a jump that did not scroll yet.
- A newer click waits until the open of an older click ends. Then it opens its own
  terminal, or it scrolls when the view already shows that terminal. Thus the last click
  decides the session, the terminal, and the row.

#### Reads and cancellation

Search reads the terminals of its scope first, then the rows of each terminal through
the primary key of the row log. It reads the terminal number and the start event only
for a terminal with a result.

A change of the query or the scope, and a new search, cancel the obsolete requests. A
new read of the recorded rows of a result cancels its earlier read. A hidden view does
not cancel its search. The client sends a cancel for each request on the shared
connection. The server cancels their SQLite work at the cancel or at a disconnect.

#### Display of results

The results and the recorded rows render text nodes with a highlighted match. They never
execute terminal escapes or interpret HTML or Markdown. Late replies cannot replace a
newer search or a newer read of recorded rows.

The view labels its content as **Derived terminal output**. Input events, unsent drafts,
and attachment contents are outside this search.

#### Limits

- Search finds the text that a terminal showed when each row left its screen. It does
  not find text that the application erased or wrote over before that. See the
  [limits of the row log](#limits-of-the-row-log).
- An application that wraps its own text writes separate lines. Search does not find a
  phrase across two such lines.
- Search joins at most 256 wrapped rows into one line. It searches a longer line in
  parts of 256 rows, and it does not find a match across two parts.
- A long line gives one result, also when it has more matches.
- A row of a live screen can change after the search. A read of the recorded rows for a
  row that no longer has the match is an error, and the snippet stays. A resize that
  moves the row of a result back to the screen has the same effect, because the row gets
  a new number.
- **Show in terminal** derives the position from the text. It can scroll to another
  row with the same text. A terminal no longer shows a row that its scrollback dropped,
  or that the application erased. The result then shows that row from the log. See
  [Terminal scrollback](#terminal-scrollback).
- The count of copies uses only the results in the list. A copy on a page that did not
  load does not count, and neither does a copy that the terminal showed after the
  search. Each such copy moves the jump one copy later.
- The recorded rows of a result have 12 rows on each side of the match. The view cannot
  show more rows of the log. `bbflow query` reads all rows.
- A view of an ended terminal shows the saved final screen at its saved size. A view of
  a live terminal can get a full frame more than 2 seconds after the jump. The view
  then shows the latest output.
- Large-archive performance is verified for one archive only. See
  [Checks of history search](#checks-of-history-search).

### Workspace pane

The workspace pane is to the right of the page. It shows one of five views:

- **Search** finds rows of the recorded output. See [History search](#history-search).
- **Messages** lists the [sent messages](#sent-messages) of the session.
- **Changes** lists the changed files and shows their diffs.
- **Files** shows the workspace folder as a tree and the current files.
- **Terminal** shows the [side terminal](#side-terminal).

A session can show each view. Home, a draft, and Settings can show only Search.

#### Pane controls

Each view has an icon in the toolbar. The search icon is the first. The tooltips are
**Show search history**, **Show messages**, **Show changes**, **Show files**, and **Show
terminal**. The tooltip of the search icon also gives its keyboard shortcut. A click on
an icon opens the pane with its view, or changes to its view. The icon of the shown view
is pressed. A click on it closes the pane. **×** in the header of each view also closes
the pane. Each view has a header with its name and only its own controls. In a narrow
main area, the [view switch](#view-switch) of a session replaces **×** of each view and
the icons, except the search icon.

Home, drafts, and Settings show only the search icon. Ended sessions keep the pane while
their workspace exists. A drag on the divider or the Left and Right arrow keys change
the pane width.

#### Pane width

A started session keeps a width of at least 360 pixels. Home, Settings, and a draft keep
at least 740 pixels, because the launch form of a draft needs that width. The pane keeps
at least 420 pixels. That gives a file view about 50 characters and the side terminal
about 50 columns. When the window becomes narrower, the pane becomes narrower first.
When the window becomes wider again, the pane goes back to the width that the user set.
A drag cannot make the pane wider than the page allows.

- Before a drag, the pane takes 46% of the row, but it leaves at least 740 pixels to
  the page. Only a drag makes a session narrower than 740 pixels.
- A change of the pane width does not resize the session terminal. A terminal that is
  wider than its view scrolls sideways. See [Terminal size](#terminal-size).
- A new terminal starts with the size of its view. Thus a terminal that starts in a
  narrow session view gets few columns.
- When the main area is narrower than 1187 pixels, the open pane takes the place of the
  page, and the divider is not available. See [view switch](#view-switch). With the
  sidebar at its default width, this applies below a window width of 1484 pixels. A
  hidden sidebar gives its width to the main area.
- Home and Settings scroll beside the pane, so that the pane stays in place.

#### View switch

When the main area is narrower than 1187 pixels, a session shows a view switch below
the toolbar. It has five buttons: **Session**, **Messages**, **Changes**,
**Files**, and **Terminal**. The button of the shown view is pressed. The switch is in
the center of the main area. In the [mobile layout](#mobile-layout), it uses the full
width.

- **Session** shows the terminal and the message editor of the session.
- The other buttons show a view of the pane in the full main area. A hidden session
  terminal stays connected and keeps its PTY size.
- A session can open while a view of its pane shows. Its hidden terminal then uses its
  last shown size in the browser tab. Without that size, it uses the last shown size of
  another session terminal. Without any such size, it uses 80 columns and 24 rows. A
  terminal that starts hidden starts with that size. A join keeps the PTY size.
- The switch replaces the other four pane icons of the toolbar and **×** in the header
  of each view. The search icon stays, because Search has no button in the switch. No
  button is pressed while Search shows. **Session** or the search icon closes Search.
  The switch and the icons use the same [pane state](#pane-state). Thus a change of the
  window width keeps the shown view.
- The sidebar stays, except in the [mobile layout](#mobile-layout).
- Drafts, Settings, and Home have no switch. The open Search view takes the place of
  the page there. Its **×** or the search icon closes it. A change to one of these pages
  closes the pane, so that the selected page shows.

#### Pane state

Each session has its own open state and view in the browser tab. A session that the
browser tab has not shown yet starts with a closed pane. A session that you start from a
draft also starts with a closed pane. When you select a session again, its pane shows
the view that it showed before. Home, drafts, and Settings share one state. In a narrow
main area, a change to one of them closes that state. See [view switch](#view-switch).

A jump from Search to another session gives that session the Search view. When the pane
took the place of the page, the jump closed the pane, and that session shows its
terminal.

The width belongs to the browser tab, and all pages use it. Other browser tabs keep
their own state. A reload resets the open states, the views, and the width.

### Changes pane

The Changes and Files views of the [workspace pane](#workspace-pane) show the files of
the session workspace. Both views are read-only. They never change files, the Git
index, or SQLite.

- **Changes** lists the changed files and shows each file as a diff. A scope menu
  selects the changes to show: all changes since the session base, the uncommitted
  changes, one commit, or a range of commits.
- **Files** shows the workspace folder as a tree, with the current content of each
  file.
- Both views show images, give a preview of Markdown files, and have a
  [file menu](#file-menu).
- In a folder that is not a Git repository, only **Files** works.

The sub-sections that follow give the exact rules.

#### View headers

- Each view has its own selected file and its own filter text.
- Only the Changes header has the scope button, **Split**, **Unified**, and the line
  total.
- The Files header has **Refresh** and **×** only.
- Line counts use a comma for thousands, as in `+1,240`.

#### Line total

- The line total shows the added and removed lines of the selected changes, as
  `+1,240 −318`. It is at the right end of the Changes header.
- It adds the line counts of all listed files. The filter text does not change it.
- A file that the server marks as binary adds nothing.
- When a listed file has no line count, or the list is incomplete, the total starts
  with `≥`. Its tooltip says that the total is a minimum. The "Limits" sub-section of
  this section names the files without a line count.
- Without changed files, the total is `+0 −0`. Outside Git, the header has no total.
- After a new choice in the scope menu, the numbers are hidden until the changes of
  that choice arrive. They keep their space, so the header keeps its height.
- When the pane is narrower than 560 pixels, the total has its own row at the bottom of
  the header. Thus the numbers do not change the height of the header.
- In a wider pane, the total has a minimum width. The other controls move only when the
  total is wider than that.

#### Session base

- The session base is the recorded commit of a ready managed worktree.
- Other sessions use the merge base of `HEAD` and the default branch. The default
  branch is the target of `origin/HEAD`, or else `main`.
- A session has no base without such a branch, without a merge base, or when `HEAD` is
  the merge base.
- `HEAD` is the merge base when it has no commit that the default branch does not have,
  for example on `main` without local commits.
- Local commits on `main` that `origin/main` does not have, such as commits that are
  not pushed, get `origin/main` as their base.

#### Scope menu

- The scope button shows the selected changes. A click opens the scope menu. A click
  outside the menu, or Escape, closes it.
- The width of the button comes from the pane width and not from its label. Thus the
  other controls do not move when the label changes.
- **All changes** is at the top of the menu when the session has a base. It is the
  default when the session has a base.
- Below it, a timeline lists **Uncommitted changes** and the commits since the base,
  newest first.
- Each commit row shows its short ID, its subject, and the number of files that it
  changes in the session workspace. The tooltip has the full subject.
- A click on the text of a row shows only that change and closes the menu. The focus
  then goes to the scope button.
- When the focus is in the Changes view, `[` steps to the older row and `]` to the
  newer row. From a range or **All changes**, a step goes to its end in that direction.
  A field, such as the filter box, keeps the keys.
- The labels do not claim that one session made the changes, because other sessions and
  tools can share a workspace.

Each choice compares two sides:

| Choice | Old side | New side |
| --- | --- | --- |
| **All changes** | The session base. | The current files. Thus it includes the commits since the base and the uncommitted changes. |
| **Uncommitted changes** | `HEAD`. A repository without commits uses the empty tree. | The current files. |
| One commit | Its first parent. A root commit uses the empty tree. | Its own tree. |
| A range | The first parent of the oldest selected commit. | The newest selected commit, or the current files when the range has **Uncommitted changes**. |

A diff that ends at a commit has no untracked files. In it, **View file** shows the file
at that commit. Files always shows the current files.

#### Commit ranges

- Each row of the timeline also has a dot. Rails join the dots. The dots are for
  ranges.
- One selected row is highlighted, and its dot stays empty.
- A click on a dot selects its row and puts a ring on the dot.
- A click on a second dot selects all changes between the two dots. Their dots fill,
  and a thick line joins them.
- Before the second click, the pointer over a dot shows that range.
- A click on the same dot, or Escape, cancels the range.
- A range of every row stays a range. It can differ from **All changes**, for example
  when a commit merged the default branch.
- The menu stays open after a dot or **All changes**, so that the line stays in view.

#### Commit list

- The commit list follows the first parent from `HEAD`, up to 30 commits. It stops at
  the base. Without a base, it lists the latest commits of `HEAD`.
- A shallow clone does not have the parent of its last commit. The list omits that
  commit.
- The menu shows "Older commits are not listed." when the list omits commits, even when
  the list is empty.
- When a rebase or a reset removes a selected commit, or the session loses its base,
  the next refresh uses the default changes.
- When a file read finds this first, the pane reads the list again. If that read fails,
  the pane shows no file until a later refresh succeeds.
- A refresh cancels the file request of the earlier list, so a late file reply cannot
  change a newer choice.

#### Diff layout and colors

- **Split** shows the old and new file side by side. **Unified** shows one column with
  removed and added lines.
- When the editor area is narrower than 520 pixels, the pane shows Unified and marks it
  as pressed. Split keeps a dashed border until the pane is wide enough.
- Unchanged regions fold into bars. Click a bar to show its lines.
- Both layouts use green for added lines and red for removed lines. Stronger fills mark
  changed text.
- Git finds the changed lines on the server, with the commits and paths of the line
  counts. Thus they agree with the counts, except in the cases of
  [Server rules](#server-rules). The browser then finds the changed text inside each
  block of changed lines.
- Two blocks with only a short unchanged line between them, such as an empty line,
  show as one block. Thus a block can include a few lines that Git did not change.
- Split shows a gutter marker for each changed line. Unified shows one `−` per block of
  removed lines and one `+` per added line.
- Syntax colors, line numbers, and folded regions follow Appearance. The file view uses
  the same syntax colors.
- Markdown files use GitHub Flavored Markdown colors. Headings, links, code, and quotes
  have their own colors. Markup characters, such as `#` and `**`, are muted.
- A fenced code block gets the colors of its language when the first word of its info
  string names a language that the pane supports, such as `go`, `ts`, or `bash`.

#### File list of Changes

- The **Changes** view lists the changed files with Git status letters A, M, D, R, and
  T.
- An untracked file has A. After `git rm --cached`, the path has one row with M. An
  untracked nested repository shows as one folder row.
- The filter box matches any part of a path without case.
- A long path keeps its file name in view and shortens its folder.

#### Tree of Files

- The **Files** view shows the workspace folder as a tree. Click a folder to open or
  close it. The pane reads a folder when it opens.
- The tree puts folders first and sorts names without case. It omits `.git`.
- The tree includes the entries that Git ignores, in a muted color.
- A changed file shows its status letter. A folder with a change below it shows a dot.
  A deleted file is not in the tree.
- An open folder without entries shows "Empty folder".
- With text in the filter box, **Files** shows a list in place of the tree. The list has
  the paths that match, from the paths that Git tracks or does not ignore, and from the
  deleted files.

#### File view

- A file that you select in **Files** shows its current text. A file that you select in
  **Changes** opens as a diff. A symlink opens as a file with its target text.
- In Changes, the file header shows the path and the line counts. **View file** and
  **View diff** change between the current text and the diff.
- In Files, the file header shows the path only. For a changed file, **View diff**
  opens the diff of that file in the Changes view.
- In both views, a ⋯ button at the right end of the file header opens the
  [file menu](#file-menu).
- In a narrow pane, the line counts, **View source**, **View file**, and the ⋯ button
  go to a second row of the file header. The path and **Preview** keep at least 200
  pixels.
- The ⋯ button stays at the right end of the second row, so its tooltip opens to the
  left. The tooltip is at most 280 pixels wide, so it stays in a pane of 320 pixels,
  the width of a small phone.

#### Images

- PNG, JPEG, GIF, WebP, and SVG files show as images in both views. The server reads
  the raster format from the first bytes of the file, not from its extension.
- The file view shows one image. The diff shows the old and the new image. **Split**
  puts them side by side, and **Unified** puts the old image above the new image.
- An added file shows only its new image, and a deleted file only its old image.
- A text side without an image, for example the text side of a type change, shows its
  text in place of the image. Another side without an image shows a note.
- Each image fits in its side and never gets larger than its actual size. A click on an
  image shows all images at their actual size, with scroll bars when necessary. The
  next click fits them again.
- An SVG file without its own width and height has no actual size, so it fills its side
  in both cases.
- A checkerboard shows transparent pixels.
- A caption above each image shows **Old** or **New** in a diff, the format, the pixel
  size, and the file size. An SVG file shows no pixel size.
- An image that the browser cannot decode shows "The browser cannot show this image."
- Images show only in `img` elements, from `data:` URLs. There, an SVG file cannot run
  scripts or load other files. The page policy also allows images only from the page
  and from `data:` URLs.

SVG files have these additional rules:

- An SVG file shows as an image only when its root element is `svg` in the SVG
  namespace, `http://www.w3.org/2000/svg`.
- The XML parser of the browser reads the text, as for an `img` element, so the text
  must be well-formed XML. The parsed document stays detached, so it runs no scripts and
  loads no files.
- Other text in an SVG file, such as the pointer text of Git LFS or an `svg` element in
  a comment, shows as text.
- The old side of a rename uses its old path, so a rename from an SVG file to another
  file type shows the old image.
- **View source** shows the text of an SVG file, or the diff of its text. **View
  image** shows the image again.
- Next to a raster image or a side without text, such as a binary side, the SVG side
  shows its text in place of its image. The other side keeps its image or its note.
- The choice of **View source** applies to all SVG files in both views of the browser
  tab. A reload resets it.

#### Markdown preview

- For a Markdown file (`.md` or `.markdown`), **Preview** shows to the right of the
  path in both views.
- **Preview** opens a dialog with the file path, a close button (✕), and the rendered
  current text.
- The button is not shown for a deleted file, a binary file, a file above 1 MiB, or a
  symlink.
- The dialog keeps its text while it is open. Use **Refresh**, then **Preview** again,
  to see a later change.
- Preview uses markdown-it with CommonMark, GitHub tables, strikethrough, and task
  lists.
- Raw HTML shows as text.
- Images do not load. The dialog shows "Image not loaded" with the alternative text and
  the source.
- Task list checkboxes are disabled. In forced colors mode, they use the checkbox of
  the browser. An escaped marker, such as `\[x]` or `&#91;x]`, stays text.
- A fenced code block gets the syntax colors of the file view when the first word of
  its info string names a language that the pane supports. Other code blocks show as
  plain text.
- Only `http:`, `https:`, and `mailto:` links open, in a new tab. Other links, such as
  relative paths, show as text with the target in their tooltip.
- `javascript:`, `vbscript:`, `file:`, and most `data:` links stay Markdown source
  text.

#### File menu

The ⋯ button of the file header, **More file actions**, opens the file menu. It shows
when a file is selected, in Changes and in Files. The menu has these items:

| Item | Effect |
| --- | --- |
| **Copy path** | Copies the absolute path of the file. The page joins the workspace path of the session and the path of the file relative to that workspace. |
| **Copy relative path** | Copies the path relative to the workspace. This is the path that the file header shows. |
| **Show in Finder** | Asks the server to show the file in a Finder window. Finder selects the file and does not open it. |
| **Open in browser** | Asks the server to open the file in the default browser of the user. It shows only for an HTML file (`.html` or `.htm`). |

A line separates the copy items from the other items. The menu has the keys of the
[More actions](#session-status) menu.

**Show in Finder** and **Open in browser** have these rules:

- They show only for a current file that is in the workspace now. They are not shown
  for a deleted file, a symlink, or a diff that ends at a commit.
- They go away when Changes selects such a scope, before the file reply.
- The server also rejects a path through a symlink.
- For **Show in Finder**, the page sends `workspace-reveal`, which accepts the same
  paths as `workspace-open` without the HTML rule. On macOS, the server runs `open -R`
  with the absolute path.
- For **Open in browser**, the page sends `workspace-open`. The server asks macOS for
  the application that opens `https` links. Then it runs `open -a` with that browser and
  the file, so an editor that owns HTML files does not open the file.
- A file above 1 MiB can open in the browser.
- The browser loads the file from the disk as a `file:` page. Thus relative styles,
  images, and scripts load, and external scripts load too. To see a later change,
  reload the page in the browser.
- A `file:` page has an opaque origin. The server rejects its WebSocket connections, so
  a report cannot control bbflow.

The tooltip of the ⋯ button shows the result of a choice:

- After a choice, it shows **Path copied**, **Relative path copied**, **Shown in
  Finder**, or **Opened in browser** for 1.8 seconds.
- An error shows there for 6 seconds. It names the action, then gives the reason from
  the server or the browser, for example
  `Cannot show the file in Finder: exit status 1: …`.
- A screen reader reads the result from a status element.
- Only the result of the latest click shows. A change of the selected file or of the
  session ends the result at once. A reply that comes after such a change does not
  show.

#### File list width

- A vertical divider between the file list and the file view changes the list width.
  Changes and Files use the same width.
- Drag the divider with a mouse or touch. Or focus it and use Left/Right to resize. Use
  Home/End to reach the limits.
- A double-click restores the default width, 24% of the pane but at least 140 pixels.
- The list stays at least 140 pixels wide, and the file view keeps at least 280 pixels.
- In a narrower pane, the list gets narrower and keeps the selected width for a wider
  pane.

#### File list in a narrow pane

A view of Changes or Files that is narrower than 560 pixels cannot hold the list and a
file view of a usable width. It shows them one at a time, and the divider is not
available. The file view then has the full width of the pane.

- The view starts with the file list.
- A click on a file shows the file view in place of the list.
- **← Back** in the file header shows the list again and gives the focus to the row of
  the file.
- **View diff** from Files shows the diff of the file in Changes.
- A change between Changes and Files, or a change of the session, shows the list again.
  The two views have different lists.
- Session and Terminal keep the state of the view. A return to Changes or Files shows
  the same file view or list as before.
- A wider pane shows the list and the file view side by side again, with the same file.

This applies to a narrow pane next to the session and to the
[mobile layout](#mobile-layout). A pane that the [view switch](#view-switch) shows in a
main area of 560 pixels or more keeps the list and the file view side by side.

#### Refresh

- The pane reads its lists when it opens, on **Refresh**, on a change of the view, and
  when the window gets focus. It does not watch files.
- A refresh reads each open folder again. It closes a folder that is gone.
- A refresh keeps the shown file when its content is the same.
- Only the latest request for a folder changes its entries. A reply or a failure of an
  earlier request does nothing, even after the folder closes and opens again.
- The keyboard focus stays on its row when the list changes, so Tab moves from an opened
  folder to its entries.

A folder read can fail or reach a limit:

- The open folders of a refresh share the entry limit of one reply. When the limit cuts
  the list of a folder, the pane keeps the shown entries of that folder. It then reads
  the folder again in a request of its own.
- A failed request for one folder shows its error. A folder with shown entries stays
  open and keeps them. A folder that opened without entries closes.
- After a failure, a refresh continues with the other folders that need a request of
  their own. The pane keeps the first error of that refresh in view.
- When the request of the refresh fails, the pane reads each open folder that has no
  entries yet in a request of its own. Thus no folder stays on "Reading…" without a
  request.
- When the first read of the workspace folder fails, the tree shows "Cannot read this
  folder. Click Refresh to try again." in place of "Reading…".

#### Folders outside Git

- In a folder that is not a Git repository, the Changes view shows "Not a Git
  repository. Files shows the workspace." The scope button and the filter box are off
  there.
- Such a folder has no changes and no filter.
- The Files view shows the tree and the current files.
- When the server has no Git executable, Files works in the same way, and Changes shows
  the error.

#### Browser tab state

- The selected changes, the open folders, the filter text, and the selected file of
  each view belong to the browser tab. Other browser tabs keep their own state.
- A visit to Settings or the home page keeps this state. A different session or a
  reload resets it.
- The layout and the list width also belong to the browser tab. A different session
  keeps them. A reload resets them.

#### Server rules

The server finds the workspace and reads the files with these rules:

- The server resolves the workspace and the baseline commit from the session ID. It
  never accepts a workspace path from the client.
- A repository subfolder session sees only its own folder, with paths relative to it.
- The server reads current files through `os.Root`. `..`, absolute paths, and symlinks
  that leave the workspace are refused.
- A symlink shows its target text on both sides, as in Git, and is not followed.
  Special files are not opened.
- A folder list has a symlink as one entry. The server does not list a path that is a
  symlink or that goes through a symlink.

The server runs Git with these rules:

- Git runs with `GIT_OPTIONAL_LOCKS=0`, so it does not take `index.lock` from a live
  agent.
- Git also runs with literal pathspecs, `core.fsmonitor=false`, `--no-ext-diff`,
  `--no-textconv`, and a 10-second timeout.
- A client disconnect cancels the Git work, and the scan of untracked files stops at
  the file limit.
- Clean filters from the repository configuration, such as Git LFS, still run when Git
  compares work files.
- Git messages use the C locale. Only a "not a git repository" message from Git shows
  "Not a Git repository." Other failures, such as a missing Git executable or a
  `safe.directory` refusal, show their error.
- When both sides of a file are text, the server finds their changed lines with `git
  diff -U0 --inter-hunk-context=0`. It uses the commits and paths of the line counts.
  Thus the file attributes apply, such as an `eol` setting.
- The server reads the hunk headers while Git writes its output, and it keeps no other
  output. Git repeats a line of the file after each hunk header, so a patch can be
  much larger than the file. Thus the size of the patch has no limit.
- The changed lines must fit the two sides of the reply. The blocks must follow each
  other, and the lines between them must be equal. Only the CR of a CRLF line end does
  not count.
- When the changed lines do not fit, the server writes copies of the two sides to a
  temporary folder. It compares them with `git diff --no-index`. This happens when a
  file changes between the reads. It also happens when Git compares other sides, for
  example after `git rm --cached` or a change of the file type.
- The file attributes do not apply to the copies. Thus the changed lines of the copies
  can differ from the line counts.
- Both comparisons use the Git configuration of the workspace, such as
  `diff.algorithm`. When a comparison fails, the file shows the error.

The server gets the ignore marks of the tree with these rules:

- The server runs `git check-ignore` in each listed folder, so a submodule and a nested
  repository use their own ignore rules.
- This command does not support literal pathspecs. The server sends each name with a
  `./` prefix through standard input, so that Git reads it as a path.
- When this command fails, the tree shows the entries without ignore marks, and the
  pane shows the error.

#### Limits

| Item | Limit | Above the limit |
| --- | --- | --- |
| Text side of a file | 1 MiB | A note shows instead of its content. |
| Image side of a file | 5 MiB | A note shows instead of its content. |
| Changed list | 5,000 files | The list shows a note. The line total is a minimum. |
| Filter list of **Files** | 20,000 paths | The list shows a note. |
| Entries in one reply of folder lists | 20,000 | The folder shows a note and an arbitrary part of its entries. |
| Folders in one request | 200 | A refresh closes the open folders above this number. |
| Reads for the line counts of untracked files, for each list | 32 MiB | Later untracked files show no count. The line total is a minimum. |
| Commits in the commit list | 30 | The menu shows "Older commits are not listed." |
| Blocks of changed lines in one file | 10,000 | The server joins the blocks with the shortest gaps, and the first ones of equal gaps, until 10,000 blocks remain. A joined block includes the unchanged lines between its parts. |
| Block for marks of changed text | 4,000 characters on each side | All text of the block has the stronger fill. |
| Time for marks of changed text, for each file | 0.5 seconds | All text of each later block has the stronger fill. |

File content has these limits:

- An SVG file is text, so the limit of a text side applies to it.
- The limit of an image side lets two image sides in base64 fit in one 16 MiB protocol
  message.
- A side with a NUL byte in its first 8000 bytes, or with invalid UTF-8, is binary. A
  binary side that starts with the signature of a PNG, JPEG, GIF, or WebP file is an
  image.
- Text stays text, even when it starts like an image, so text above 1 MiB is too large.
- The pane shows a note instead of the content of other binary sides.
- Other image formats, such as AVIF, HEIC, TIFF, BMP, and ICO, show as binary files.
- An untracked file above 1 MiB has no line count. When its first 512 bytes are binary
  data with a PNG, JPEG, GIF, or WebP signature, it counts as binary.
- These files have no line count, so the line total is a minimum when the list has one:
  - An untracked file above 1 MiB that is not a PNG, JPEG, GIF, or WebP image. This
    includes other binary files.
  - An untracked path that is not a regular file, such as a nested repository.
  - A path that is deleted from the index and also untracked, for example after
    `git rm --cached`.
- In a Git LFS repository, Git gives the LFS pointer text for a committed side. Then
  the diff shows that text in place of the old image.

The views have these limits:

- The pane shows one file at a time.
- Unified shows all lines of a removed block at once. For a block of many lines, such
  as a deleted file of 1 MiB, the page can wait for some seconds.
- The **Uncommitted changes** row has no file count.
- The filter of **Files** does not find ignored files.
- The tree has no arrow key navigation. Use Tab and Enter.
- Git detects a rename only between tracked files with similar content. An untracked
  new file and its deleted original show as two changes.

**Show in Finder** and **Open in browser** have these limits:

- They need the browser and the server on the same computer.
- Only macOS has these two openers now. On other systems, a click shows an error.
- **Open in browser** uses the default browser, which can be different from the browser
  of the bbflow tab.
- Browsers can block module scripts and `fetch()` in a `file:` page. A report that must
  work in all browsers keeps its scripts and data in the HTML file or in classic
  `<script>` files.
- bbflow does not confine the browser to the session workspace. A `file:` page can load
  any local file that the browser can read, for example as a style sheet or an image.
- The server checks the path, and then the browser reads the path again. A process that
  changes the path between these steps can make the browser show another file, also a
  file outside the workspace.
- The browser does not run the file as a program. By default, a script in a `file:`
  page cannot read another local file.

### Side terminal

The side terminal is a shell for ad hoc commands in the session workspace. It is the
Terminal view of the [workspace pane](#workspace-pane), so the session terminal keeps
its full height. Drafts have no side terminal. Ended sessions have one while their
workspace exists.

- When you click the terminal icon, the server starts `$SHELL -i` in the session
  workspace. When the session already has a live side terminal, the view joins it.
- Each session has at most one live side terminal. All views of a session share it.
- The server does not record the side terminal. SQLite has no events, run, or screen of
  it. Search history, the handoff folder, and `bbflow query` cannot read it. The view
  shows no status text while the shell runs. It shows when the shell ended, or when no
  shell runs.
- The side terminal does not change the session status, the view count, or the session
  order.
- Type directly in the view. The message editor sends only to the session terminal.
- A finger drag scrolls the view. See
  [touch scroll in a terminal](#touch-scroll-in-a-terminal). The view keeps its PTY
  size while an [on-screen keyboard](#on-screen-keyboard) shows.
- Another view, the pressed terminal icon, and **×** hide the terminal. The shell
  continues, and the browser tab stays connected. A hidden terminal keeps its PTY size.
  **Stop shell** ends the shell and its foreground job for every view. When the shell
  ends, the view shows its exit code and **Start shell**.
- Each shell has an ID. A view reconnects and stops only the shell that it showed. When
  another view started a new shell after that shell ended, the view shows "The shell
  ended." It does not join or stop the new shell.
- After the shown shell ended, a click on the terminal icon connects again. The view
  joins the live shell of the session, or it starts a new shell.
- Only a click moves the keyboard focus to the side terminal. A reconnection keeps the
  focus where it is.
- Stop session ends only the session terminal. Archive stops the side terminal. Server
  stop ends it as well. A managed worktree cannot be removed while a side terminal uses
  it.
- When you select a session that showed its Terminal view, the view shows again. It
  joins the shell of that session, but it does not start one. Click **Start shell** to
  start a shell there.

After a lost connection, the view rejoins the same shell. It never starts a new shell on
reconnection. When the shell ended during the disconnection, the view shows
**Start shell**.

#### Limits

- The side terminal keeps its screen only in server memory.
- Its output is lost when it ends, and no history can read it.

## Terminal runtime

Each session terminal is a shell in its own PTY and process group. The server records
the input and output of a session terminal before it delivers or shows them. A closed
view never stops the work. A session terminal ends when its shell exits, on an explicit
stop, or when the server stops. The [side terminal](#side-terminal) is not recorded.

### Launch and recording

Before launching a shell, bbflow records its resolved command, arguments, workspace, and
terminal size. The server launches it in a new PTY and process group. Commands retain
their normal authentication, terminal interface, and permissions. The one exception is
the folder trust of Antigravity in a managed worktree. See
[Tool types and models](#tool-types-and-models).

Input bytes are committed before PTY delivery. Output bytes and derived text are
committed before updating the server emulator. Input records describe attempted
delivery. They do not prove application acceptance. Terminal replies, control bytes,
escape sequences, and redraws are retained.

### Signals and exit

Resize controls update the PTY and append a resize event. Ctrl+C bytes reach the child
terminal. The protocol's SIGINT control signals its foreground process group.

Normal exit drains output, stops the launched process group and foreground shell job,
records final state, and sends the exit status to connected views. Signal exits use 128
plus the signal number. Explicit session stop and server shutdown send SIGHUP and
escalate to SIGKILL after two seconds. Capture failures stop the process and report an
error. After a capture failure, the server reads the rest of the output without a
record. On macOS, a process that ends with unread output in its PTY waits for a reader,
so the terminal would not end. Server shutdown allows five seconds for view completion
before closing stalled connections.

Closing a view or losing its connection leaves work and capture running. Server
stop/restart cancels every run, including sessions without viewers, and waits for
cleanup and recording. Other shell background groups and deliberately detached processes
are outside the shutdown guarantee.

### Terminal scrollback

The limit of normal-buffer history rows depends on the terminal width. A terminal keeps
about 1,000,000 history cells (rows × columns), with at least 10,000 rows and at most
50,000 rows:

| Columns | History rows |
|---|---|
| 20 or fewer | 50,000 |
| 40 | 25,000 |
| 80 | 12,500 |
| 100 or more | 10,000 |

#### Reason for the limit

The emulator allocates all cells of a row, including blank cells, so rows × columns sets
its memory, not the length of the text. A narrower terminal wraps the same text into
more rows, so the limit keeps about the same amount of wrapped text. The 10,000-row
minimum keeps the row count of earlier releases at every width. The 50,000-row maximum
limits the fixed memory cost of each row.

#### Resize

The emulator itself allows 50,000 rows. After a resize or a terminal reset, the server
decreases the buffer to the limit of the width. Thus a resize to fewer columns reflows
all rows before the server drops the oldest rows. The emulator makes the new rows of
that reflow at the earlier width. After the reflow, the server releases the extra cells
of each row. Short lines do not join when a terminal gets wider, so a wider terminal can
drop the oldest rows above its smaller limit.

The emulator widens all history rows before it joins wrapped rows. Before a resize to
more columns, the server thus keeps at most 5,120,000 history cells: 10,000 rows at 512
columns. A resize from a very narrow to a very wide terminal can thus drop wrapped rows
that the new limit could keep.

A resize keeps the bottom row of the normal screen in place, as native terminals do.
This also applies when rows are below the cursor, such as the status rows of Claude
Code. The emulator alone moves rows only while no row is below the cursor.

- A resize to more rows moves history rows back to the top of the screen.
- A resize to fewer rows moves the top rows of the screen into the history, up to the
  row of the cursor. The rows below the cursor stay on the screen when the screen has
  enough rows above the cursor.
- A screen that never scrolled first drops its empty rows at the end. Thus its first
  rows stay, for example the first prompt of a shell.

Claude Code erases its screen after a resize and draws again the rows that it expects
there. When the screen has other rows, its text shows twice or a part of it is lost.

A resize keeps the row of a saved cursor in the buffer, so the cursor returns to its
text after a restore. The alternate screen saves the cursor of the normal screen.

#### Limits of a resize

- When a resize to fewer rows removes more rows than the screen has above the cursor,
  the emulator removes the other rows from the end of the screen. These rows go to
  neither the history nor the [row log](#row-log).
- A change of the width makes the application wrap its text again. The rows in the
  history keep the earlier wrap, so the application can show some text twice.

#### Views and saved screens

Each view keeps the limit of the terminal width. The 8 MiB budget of rendered rows can
keep fewer rows. Before the browser parses a full frame, it sets the xterm.js scrollback
to the limit of the frame width. A saved final screen keeps the rows of its terminal. When the server
reads a saved screen, it keeps the newest rows within the limit of the saved width.

## Session views

Several views can show one session at the same time. All views are equal: each view can
send input, and no view is a controller. A session terminal keeps the size of its start
until a user chooses **Fit to this view**. A closed view never stops the session.

### Shared views

The server holds a registry of live sessions. Each run owns its PTY, terminal emulator,
controls, and durable capture independently of clients. Multiple views share the run.
Every view can send input and signals. There is no controller role or Take control
button.

### Terminal size

A session terminal keeps the size of its start. A change of the window, of a pane, of
the message editor, or of the on-screen keyboard does not resize it. A join from
another view, typed input, a message, a report, and a signal do not resize it either.
Each resize of the PTY makes the application draw its screen again, and the recording
keeps that output. Claude Code also leaves a copy of its screen in the scrollback after
each resize.

- The start request has the size of the terminal area. See
  [Size of a session view](#size-of-a-session-view).
- **Fit to this view** in the **More actions** (⋯) menu resizes the PTY to the terminal
  area of this view. It sends one `resize`. The item shows only while the PTY size
  differs from the size that fits the area.
- A socket closing only removes that view. The PTY keeps its size. Stop ends work for
  all views. There is no Detach button.
- A [side terminal](#side-terminal) does not keep its size. It takes the size of each
  view that joins it, and of each size change of its pane.

A report is a focus report or a mouse report that the application turned on. The server
writes the report to the PTY, as it writes other input. A frame causes no input, see
[Frames](#frames). The page marks its reports. See
[Reports of a view](#reports-of-a-view) for the exact rules.

### Viewport of each view

Each view shows the terminal at the PTY size. Each frame has that size. A smaller
terminal area scrolls in both directions. A larger area shows blank space at the right
and below the terminal. The blank space is outside xterm.js, so a click there makes no
mouse report. The overview ruler of the terminal is at its right edge, beside the last
column.

- The area shows the part with the cursor row, with the rules of the
  [on-screen keyboard](#on-screen-keyboard).
- A finger drag or a trackpad moves the shown part in both directions.
- A vertical mouse wheel first moves the shown part. At the end of the part in that
  direction, the wheel scrolls the history of the terminal.

A web view asks for at least 20 columns and 5 rows, for the session terminal and the
side terminal. When the terminal area of the view is smaller, the terminal scrolls in
the view. Thus a narrow view does not make an agent redraw and hard-wrap its output at
a few columns.

#### Size of a session view

- Before the first fit, the row above the terminal shows the
  [message bar](#message-bar), and the hint of the earlier view goes. The size in the
  request thus includes these rows.
- **Continue in new terminal** gives the session two or more terminals. Thus its view
  shows the [terminal selector](#terminal-selector) before the first fit, with the
  label of the new terminal, such as `Terminal 2 of 2 · Shell · running`, until the
  list of terminals arrives. In a narrow window, the width of the label decides whether
  the selector takes a row of its own, so the request counts that row.
- A new terminal starts at 20 columns and 5 rows, so that it does not overflow the
  terminal area. Then one fit sets its size. A hidden terminal does not fit. It joins
  with the size that the [view switch](#view-switch) gives.
- The on-screen keyboard makes the terminal area lower for a short time. A terminal
  keeps the size of its start, so the start must not get that lower size. Thus an open
  of a session terminal first takes the focus from the control that has it, so that the
  keyboard goes away. The first fit waits until the page has its full height again, for
  at most 1 second. This applies to a start, a new terminal, and a join.
- A fit measures the terminal area without its padding. It counts the
  [message editor](#layout-and-size) at its lowest height. It gives the largest number
  of columns and rows that xterm.js draws in that area. xterm.js draws n cells in
  Math.round(n × cell / ratio) CSS pixels. The cell is the unrounded cell size in
  device pixels, and the ratio is the device pixel ratio. The fit compares whole pixels,
  so its result does not depend on the current size of the terminal. The side terminal
  uses the same count of cells.
- A fit of a live session terminal sends no `resize`. It only tells whether
  **Fit to this view** shows. Each frame and each size change of the area fits again.
- **Fit to this view** first makes the on-screen keyboard go away, for at most
  1 second. Then it fits and sends the size at once, with no wait.
- The side terminal sends its sizes after the size stayed the same for 500
  milliseconds. A drag of a window edge or of a pane divider gives many sizes. Each size
  that reaches the PTY makes the application draw its screen again, so the view sends
  only the last one. Typed keys and a paste send a size that still waits at once, before
  the input. A report does not do this.
- A view sends each size once on a connection. The frames keep the old size until the
  server applies the `resize`. A fit with the same size in that time sends nothing. The
  size of the request counts as sent.

#### Limits

- The fit reads the unrounded cell size from private renderer state of xterm.js 6.0.0.
  The fit addon of xterm.js reads the same state. A new version of xterm.js can change
  the state or the size that the renderer draws. Then the fit can overflow the area or
  leave an unused column or row.
- A full frame resizes the view in a parser handler, during the parse of the frame.
  xterm.js 6.0.0 allows this. In xterm.js master, a resize first parses the waiting
  writes, which includes the write in progress. Check the [frames](#frames) of a view
  again before an xterm.js upgrade.
- When the on-screen keyboard still shows after 1 second, the start request has the
  rows that fit above the keyboard. **Fit to this view** then gives the terminal the
  size of the full area.
- A session that starts on a wide desktop window keeps that width on a phone. The phone
  view scrolls sideways until a user chooses **Fit to this view** there.
- The terminal area has no visible horizontal scroll bar while the terminal is wider
  than the area. A finger drag and a horizontal movement of a trackpad or a wheel move
  the shown part sideways.
- The side terminal fits once from the default size of xterm.js, and its scroll bars
  take space from its area. Its first fit does not wait for the on-screen keyboard.

### Reports of a view

The page marks each focus report and each mouse report that it sends, with the `report`
field of the input. A paste can have the same bytes as a report, so the bytes do not
identify a report. The page marks input only when both conditions are true:

- xterm.js emits the data while the browser dispatches a focus, blur, mouse, or wheel
  event. Typed keys and a paste come in other events. Composed text comes from a timer,
  after its event. When a handler starts another event, the page uses the innermost
  event that is still in dispatch.
- The data is one focus report or one mouse report, and the view has that mode on.

The server accepts marked input as a report only when a frame of the view makes it a
report. A view makes a report from the frame that it shows. Thus the server uses the
frames of the view, not the current modes of the application. It uses the frame that
the view acknowledged last. If that frame does not make the input a report, it uses the
frame that the view did not acknowledge yet.

| Mode of the application in the frame | Marked input that is a report |
| --- | --- |
| Focus reporting is on. | `ESC [ I` and `ESC [ O`. |
| Mouse tracking is on. | A mouse report in the default encoding or in an SGR encoding. |

All other input is user input. The server writes and records its bytes with no change.
This includes input without the mark, marked input with other bytes, and marked input
while the mode is off. The `id` of an input does not change these rules.

Each view shows the terminal at the PTY size. A view can still report a cell outside
the terminal, for example from a frame that it showed before a resize. The server checks
the position of each mouse report against the terminal size of the frame:

- The server does not write a report outside the terminal to the PTY.
- A press on a terminal cell starts a gesture. While that button is down, the server
  writes a motion or a release outside the terminal with the nearest terminal cell.
  Thus the application gets the end of the gesture.
- A motion with no button down ends each gesture of the view. So does a frame that
  makes xterm.js stop the reports of a gesture, after the view acknowledged it. See
  the limits.
- The server records a report with the bytes that the PTY gets.
- A report with an `id` gets its receipt, also when the server does not write it.

#### Limits

- In the SGR pixel encoding (mode 1016), a report gives pixels, and the server does not
  know the size of a cell. The server writes each pixel report with no change.
- The default mouse encoding has no byte for a row or a column after 223. The server
  does not write such a report to the PTY.
- A release in the default encoding does not name its button. It ends the gestures of
  all buttons of the view.
- A full frame and a frame with another mouse tracking mode make xterm.js stop the
  reports of a gesture. The application then gets no release for that gesture. A resize
  of the PTY gives a full frame.
- A client that does not mark its reports gets the earlier behavior: each input is user
  input.

### Input and output order

Each resize from a view reaches the shared emulator and PTY. The server orders the
accepted controls of all views. A resize reaches the PTY before input that a view sends
after it. The server sends receipts to their original view. Input that two views send at
the same time can interleave.

Committed output and size events update the emulator in order. Terminal query responses
are recorded as `terminal-response` before PTY delivery. One notification combines
render requests. There is no per-client queue of raw output. Each attachment has its own
immutable render baseline and one outstanding frame.

### Emulator panic

An emulator panic does not stop the server. Live updates and the replay of a stored run
recover the panic for that terminal only. The server writes the session, the event
sequence, the event kind, and the stack to `server.log`. It then starts a blank emulator
at the size of the event, and views get a full frame. The process and the archive do not
change. The rendered screen and history before the panic are lost from that view.

### Frames and reattachment

After its acknowledgment, the server computes changes from the latest state, at most 20
times per second. Final output is acknowledged before exit. Input receipts use a
separate bounded queue.

A new attachment always starts with a full frame at the PTY size. A join or a reconnect
does not change the PTY size of a session terminal. A side terminal takes the size of
the view that joins it.

The runtime records each resize that it accepts, and the emulator applies the record.
Then each view gets one full frame of the new size, with the output before the resize.
The runtime ignores a resize to its PTY size.

Reattaching at the same size uses the saved screen without requesting an application
redraw. An ended view never starts another process or invokes native provider resume.
Only an explicit `session-continue` starts a new terminal in an ended session.

### Session list order

The server orders families by the [recency](#recency) of their most recent member in
the collection, newest first. Only the start of a terminal and input move a session.
Output, such as a recap or a notice of an agent CLI, does not move it. The end of a
terminal does not move it either: an exit, **Stop session**, **Stop family**, or a
server stop. A family lists its top-level
session first, then its sub-sessions in creation order. The UI requests 101 to display
100 entries and detect another page.

#### Listing

- Normal listing excludes archived sessions. Archived listing includes only archived
  sessions, and the parents of archived sub-sessions as context.
- Timestamps compare in whole milliseconds. For equal timestamps, the higher sequence of
  the recency event comes first. A session without a recency event sorts after a session
  with one at the same time. Remaining ties use creation order, newest first.
- The order is deterministic, so offset pages do not overlap while the list is
  unchanged.
- Summaries contain ID, title, project ID (empty for standalone), parent ID (empty for
  a top-level session), workspace, update time, status, archive flag, view count, and a
  context flag. The update time is the recency of the session.

#### Recency

- A recency event is the `start` event of a terminal, or an `input` event that is not
  [quiet](#quiet-events). Typed input, a paste, a key such as Esc, a message from the
  message editor, and the startup command of a draft are such input.
- The recency of a terminal is the time and the sequence of its latest recency event.
  The writer saves them in `runs.recency` and `runs.recency_seq`, in the transaction of
  the event.
- The recency of a session is the latest recency of its terminals. A terminal without a
  known recency gives its start time. A session without terminals gives its creation
  time.
- Output, `run` and `notice` events, drafts, attachments, terminal replies, and saved
  screens are not recency events. Viewing, resizing, focus changes, and renaming do not
  change the recency either. The [side terminal](#side-terminal) records nothing, so it
  does not change the recency.
- [Compaction](#compaction) moves the input events of a terminal into blocks. The
  recency stays in `runs`, so the order does not change.
- The upgrade from format 30 reads the recency of each terminal without blocks from its
  events. After the start, the server reads the recency of each other terminal from its
  blocks, newest first, in the background. Until then, such a terminal gives its start
  time. See [Database upgrades](#database-upgrades).

#### Quiet events

The server sets the derived `events.quiet` flag for these events:

- A focus report or a mouse report of a view. The server sets the flag when it records
  the input.
- Output that is not [application output](#activity-detection): output that changes
  nothing on the screen, the output of a burst that leaves the screen as it was, and
  output in the 300 milliseconds after a view action. The server records output before
  it compares the screen. It sets the flag just after, or when the burst ends. A
  `bbflow query` read can see the output with `quiet` 0 for up to 2 seconds before the
  server sets the flag.
- No other event. Only `input` and `output` events can be quiet. Events from before
  format 21 are not quiet.

If the server cannot write a quiet flag when a burst ends on its own, it tries again
with the next output of the terminal or at the end of the next burst. A failed write
while the server handles new output stops the terminal, as a failed record does. A
flag that is not written when the terminal ends stays 0.

#### Limits

- The end of the reply of an agent does not move its session. The
  [status](#session-status) shows whether the terminal is `running` or `idle`.
- A turn that an agent starts without input, such as after a background task, does not
  move its session.

## Concurrency and recovery

Sessions can share a workspace, and bbflow uses no workspace locks. One server owns
each data directory. A panic in the work of one terminal or one job ends only that
work. After a crash, the next start marks the open runs as interrupted. It never
replays input and never stops a process from a stored PID.

### Shared workspaces

Workspace paths are canonicalized without locking. Multiple live or detached sessions
can use the same workspace, symlink aliases, or parent and child directories. Each
session has its own PTY, run state, history, and stop operation. Sessions share file
changes. bbflow does not serialize writers or isolate filesystem changes.

### SQLite access

SQLite uses WAL, full synchronization, and a busy timeout. Concurrent opens serialize
schema creation and upgrades. Switching journal mode retries lock contention for up to
five seconds because SQLite can skip its busy handler during this lock upgrade. The
server owns the live connection. Reading history does not reset active state. An
exclusive archive lock prevents two servers from owning one data directory, even on
different ports.

Each status change of a run saves its `runs` row and appends its `run` event in one
transaction. Thus a reader never sees an ended run without the event of its end.

Terminal events, quiet flags, and row log updates go through one writer. Writes that
wait during a commit share the next transaction, and a failed write undoes only its own
changes. A caller gets its result after the commit.

### Panics

A panic in one goroutine of a Go process ends the process. The server owns the process
of each live terminal, so the end of the server stops all of them. Thus the server
contains a panic in the place where it occurs:

| Place of the panic | Result |
| --- | --- |
| A call on a shared connection | The call gets an error. The connection and its other calls continue. |
| An operation on a connection of its own | The connection closes. |
| A write of the history writer | The write gets an error. The other writes of its transaction and later writes continue. |
| The emulator | The view starts again blank. See [Emulator panic](#emulator-panic). |
| The start, the capture, or the control of a session terminal | The terminal ends. Its process groups get SIGKILL, and its run gets the status `failed`. |
| A step at the end of a session terminal, such as the saved screen or the row log | The terminal leaves the live sessions. Its views get the exit message with an error. |
| A side terminal | The side terminal ends. |
| The reader of a view | The view closes. |
| The start of a session from a draft, before its terminal | The start statuses stop, and the connection closes. |
| A release check | The check fails. The state shows the internal error and no check in progress. The check job continues. |
| An update | The update fails. The offer is available again, with the internal error as the failure. |
| Another background job | The job ends. |

The other background jobs are the replay of row logs, the compaction of ended
terminals, and a title request.

- After a panic in the start or the control of a terminal, the server also sends
  SIGKILL to the foreground process group of the PTY. It then closes the PTY and waits
  for the reader of the PTY and for the process. Only then does it record the run, so
  no event of the terminal comes later.
- A terminal that panics before the emulator gets its start event sends an exit
  message without `status` and `run`, as each terminal that fails before that event.
- A panic while the server publishes an event can come after the emulator gave rows
  and before the row log has them. The server then marks the row log as not complete.
  The end of the terminal builds the log from the recorded events, so search finds
  those rows.
- The server writes the task, the panic, and its stack to `server.log`.
- The error for a view or for a run names the task and `server.log`. It does not show
  the cause.
- `internal/guard` has the functions for this: `Run` calls a function, and `Go` starts
  a goroutine. Each goroutine that bbflow starts in the server process uses `guard.Go`.
- `make check` rejects a `go` statement in `internal/server` and `internal/runtime`.
- Code that holds a mutex while it calls the emulator, the store, or Git unlocks the
  mutex in a deferred call. Thus the mutex is free after a panic.

#### Limits of panic containment

- Containment does not repair data. The data of the goroutine stays as the panic left
  it.
- A background job that ends after a panic does not start again before the next server
  start. This applies to the replay of row logs and the compaction.
- Go cannot recover each failure. A concurrent write to a map, a stack overflow, and
  memory exhaustion still end the server.
- A section that only reads or writes fields under a mutex unlocks without a deferred
  call.
- The CLI commands and the menu process do not contain panics. A panic there ends only
  that process.

### Crash recovery

After server SIGKILL or a host crash, startup marks saved `starting` and `running` runs
as `interrupted` and appends a notice. These changes use one SQLite transaction.
Repeated startup does not change those records or add more notices. An interrupted
record means there was no recorded exit. It does not prove that its processes stopped.

Interrupted history does not block new sessions. There is no manual recovery step or
persistent workspace block. Processes left behind by a crashed server are not tracked or
controlled. bbflow never treats a stored PID as authority to kill or revive a process
and never replays terminal input. Stopping a session with no process owned by this
server is a no-op.

## History and storage

All durable bbflow data is in one SQLite database, `history.sqlite`, in the instance
directory. SQLite also keeps committed data in its write-ahead log (WAL) file, so the
main database file alone is not a consistent copy while writes are active. Events are
append-only and have stable sequence numbers. The original terminal bytes are
authoritative, and the readable text is derived from them.

### Archive contents

The build sets the default instance directory. Plain `go build` and `go run` use the
development default. `make release` sets `main.instanceDirName=.bbflow` through Go's
linker. See [instance directory](COMMANDS.md#instance-directory) for the defaults and
the selection order. bbflow creates SQLite (`history.sqlite`) under the selected
directory with private permissions.

The archive stores projects, sessions, runs, settings, preparation choices, worktree
metadata, append-only events with stable global sequence numbers, the
[row log](#row-log), and the blocks of [compacted terminals](#compacted-terminals). New runs set
`BBFLOW_SESSION` and canonical `BBFLOW_DIR` for CLI retrieval, overriding inherited
values. `BBFLOW_SESSION` is a value the caller can use in SQL, not an automatic filter.
No retrieval prompt is automatically added to the agent's conversation. An agent can
run `bbflow skill` to get the retrieval guide.

Original terminal bytes are authoritative. The `text` of an output event is derived
text of that event alone. It strips terminal escapes and handles split UTF-8 sequences.
This text conversion is not a screen emulator or message parser. Redraws can duplicate
text. The [row log](#row-log) has the rows of the screen without the redraws.

An ended terminal keeps its recording events in compressed blocks. Its output events
then have no stored text. `terminal_events` derives the text again from the bytes. See
[compacted terminals](#compacted-terminals).

In the text of an event, cursor movement can omit spaces. SQL predicates such as `LIKE`
match individual event chunks, so phrases spanning chunks may be missed. There is no
semantic message search. A read of a fork does not add its inherited history. SQL reads
that history from the source, with `fork_source` and `fork_cutoff` of the
[fork](#session-forks).

### Row log

The row log holds the text rows that left the screen of each terminal, in the
`terminal_rows` table. [History search](#history-search) reads it. The log is derived.
The output events stay the authoritative record, and a replay of them gives the same
rows.

#### Rows of the log

- The server emulator gives the rows. A row enters the log when it moves from the screen
  into the scrollback of the normal buffer. An application cannot change a row after
  that.
- An application can draw a row again while the screen shows it, for example a status
  line, a progress bar, or a spinner. The log gets only the last text of such a row.
- The end of a terminal adds the rows that the screen still shows, without the empty
  rows at its end.
- A row is plain text, without styles and without spaces at its end. A row that
  continues a wrapped line has the `wrapped` flag. A row before a wrapped row keeps its
  spaces. Thus the rows of one line join to the text of the line.
- The log keeps a row after the scrollback limit of the terminal drops it.
- A terminal leaves the last cell of a row empty when a character of two cells does not
  fit there. That cell is not a space of the row.
- Each row has a number that counts the rows of its run. A number is not used twice.
- Each row has `seq`, the sequence of the output event that moved it out of the screen.
  A row from the end of a terminal has the last start, resize, or output event of the
  run.

#### Erase of the scrollback

An application can erase the scrollback of its terminal (`CSI 3 J`) or reset the
terminal (`ESC c`). Codex and Antigravity erase the scrollback before they print their
output again, for example after a change of the width. The log then removes the earlier
rows of that run, and the row numbers continue. Thus the log has one copy of the output,
as the terminal has. An erase of the screen alone keeps the log, and so does an erase in
the alternate screen.

#### Resize and the row log

A resize moves rows between the screen and the scrollback. A change of the width also
joins or splits wrapped rows. The emulator counts the lines above the first text that
the log does not have, because a resize keeps the lines. When the top of the screen
splits a line, it also counts the characters of that line that the log has. Thus a
resize adds no text twice and drops no text. After such a split, the log can get a row
with only the last part of a terminal row.

A resize to more rows can move rows of the scrollback back to the screen. The
application can write such a row again. Thus the log removes each line from the line of
the first screen row. The rows of that line in the scrollback enter the log again at
once, and the other rows enter it when they leave the screen. They get new numbers.

The scrollback limit can drop the start of a very long line. The emulator cannot give
that line again. Thus the log keeps the rows of that line, also the rows that a resize
moves back to the screen. It counts the characters of such a line from the first row of
the scrollback.

#### Live terminals and replay

- A live terminal adds its rows after the server records each event. The changes of
  one event are one transaction: an erase, the lines that a resize removes, and the new
  rows. A failed write of a quiet flag for the same event does not prevent this.
- A failed write of the log does not stop the terminal. The log of that terminal then
  gets no more rows, and search does not read it. The end of the terminal builds the
  log from the recorded events.
- `runs.row_log` is the format of the complete row log of a run. It is 0 for a live
  terminal and for an ended terminal without a complete log. The current format is 2.
  Format 2 has the rules of a [resize](#resize) that keep the bottom row of the screen.
- After its start, the server builds the log of each ended terminal without a complete
  log of the current format, from the oldest. These are the terminals from before
  format 25, the terminals that a server stop interrupted, and the terminals with a log
  of an earlier format. The server serves requests during this work. Search
  does not read a log that is not complete.
- The replay applies the recorded start, resize, and output events in order to a new
  emulator. It gives the rows and the row numbers of a live terminal. It skips an event
  with an unsupported size.
- The replay reads the events in pages of 64 and releases the database between pages.
  One transaction replaces the rows of a run and sets `runs.row_log`.
- A server stop ends the work. The next start continues with the terminals that remain.
- The replay of one real archive of 1.0 GB, with 116 terminals and 244 MB of output,
  took about 5 seconds on an Apple silicon laptop. It gave about 152,000 rows with
  7 MB of text.

#### Limits of the row log

- The log has no text that an application erased or wrote over before the row left the
  screen. `bbflow query` reads the output events for such text.
- The log has no row of the alternate screen, except the rows that this screen shows
  when the terminal ends.
- A command that erases the scrollback, such as some versions of `clear`, also removes
  the earlier rows of that terminal from the log.
- A row has the width of the PTY at the time that it left the screen. An application
  that prints its output again at another width gives other rows.
- The scrollback limit can drop the start of a line. A resize can move a row of that
  line back to the screen. The log keeps the earlier text of that row, also when the
  application writes the row again.
- A resize that drops rows at the scrollback limit can skip rows.
- One event that scrolls more rows than the scrollback keeps loses the rows that the
  limit dropped.
- The row log does not replace the output for `bbflow query`. The
  [`terminal_events`](#reading-compacted-terminals) function gives the output of a
  terminal, also of a compacted terminal.

### Compacted terminals

After a terminal ends, the server moves its recording events into a few compressed
blocks. One block replaces up to 4,096 event rows. The archive keeps every original
byte, sequence number, time, and quiet flag. Every reader reads the blocks and the rows
of a run together. Most of an archive is terminal output, and redraws repeat it, so a
compacted archive is much smaller.

#### Blocks

- The `terminal_blocks` table has the blocks. One block has consecutive events of one
  run in sequence order. A block is complete at 256 KiB of data or 4,096 events.
- The blocks hold the `output`, `input`, `resize`, and `terminal-response` events. The
  `start`, `run`, and `notice` events stay rows. The terminal list, search, and the
  recency fill read the `start` event from its row. Session events, such as drafts and
  attachments, stay rows.
- `first_seq` and `last_seq` are the first and the last event of a block. `events`
  counts its events, and `bytes` counts their data bytes before compression.
- `meta` holds the kind, the quiet flag, the sequence, the time, and the data length of
  each event. Sequences and times are differences from the event before. A time is in
  Unix nanoseconds. `data` holds the data bytes of the events, one after another. Both
  values are compressed with zlib, from the Go standard library.
- The derived `text` of an output event is not stored. A reader derives it again from
  the bytes of the run, with the same rules as at record time.
- `runs.blocks` is the format of the blocks of a compacted run. It is 0 for a live
  terminal and for an ended terminal that waits. The current format is 1.

#### Compaction

- The server compacts a run after its terminal leaves the server, that is, after the
  server set its last quiet flags and saved its screen. The runtime saves the ended
  status of a run before that, so a compaction leaves each run of a session that still
  has a terminal in the server.
- The server start compacts each ended run that waits, before the server serves. These
  are the runs from before format 26, the runs that a server stop interrupted, and the
  runs of a crash. This work stops after one minute, because `bbflow server start` waits
  two minutes for the server. The server then compacts the other runs in the
  background, after it serves.
- The start compacts before the server serves, because the `VACUUM` of the file needs a
  time without live terminals, and it is short after the compaction. See
  [file size](#file-size).
- An event stays a row when a block cannot give it back exactly. These are an event with
  more than 64 KiB of data, a time that does not come back as the same RFC 3339 text,
  and an event of another session than its run. Thus a run can have rows between its
  blocks.
- Each block moves in one transaction. The transaction reads the stored block again,
  decodes it, and compares each event with its row. Then it removes the rows, and it
  checks that it removed one row for each event. A failure rolls back that block. The
  terminal keeps its rows, the compaction continues with the next run, and a later
  compaction tries again.
- A server stop ends the compaction between blocks. The next start continues.
- The last transaction of a run compresses each saved screen that an earlier version
  stored as plain JSON. Then it sets `runs.blocks`.

#### File size

- SQLite keeps freed pages inside the database file. Thus the server turns on
  incremental auto-vacuum, and returns free pages to the system.
- At its start, after the compaction, the server rewrites an archive without
  incremental auto-vacuum once with `VACUUM`. This needs free disk space of about the
  size of the file. A failure leaves the file as it was, and the server starts.
- A start whose compaction stopped after one minute does not rewrite the file. SQLite
  then uses the free pages for new data, and a later start rewrites the file.
- After a later compaction, the server frees the pages in steps of 2,048 pages. Each
  step is a short transaction, so live terminals record between steps.
- At its start, the server truncates the write-ahead log after the work.
- A stop signal during this work interrupts the compaction or the `VACUUM`, and the
  server exits without serving. The file keeps each block that was complete, and the
  next start continues.

#### Reading compacted terminals

- The replay of a terminal reads its rows and its blocks in sequence order. A page has
  at most 64 rows, or the events of one block. The display of an ended terminal, the
  row log, and the handoff transcripts use this replay.
- The terminal list reads the first and the last event of a run from its rows and its
  blocks.
- A search result reads the time of its event from the `meta` of its block.
- `bbflow query` has the table function `terminal_events(run_id)`. It returns the
  `seq`, `kind`, `created`, `quiet`, `data`, and `text` of the recording events of one
  run, from its rows and its blocks. It needs a run ID. Constraints on `seq` with a
  number skip blocks, and SQLite checks each constraint again. A constraint with
  another value, such as text, reads the whole run. A query that reads `text` reads the
  output of the run from its start, because the text of an event depends on the output
  before it.
- A row with more data than the 1 MiB value limit of the connection fails only a read
  of its `data`, as the same row of `events` does.
- The function exists only on the connections of `bbflow query`. It cannot be used in
  a view or a trigger.

#### Limits of compacted terminals

- `SELECT ... FROM events` does not return the recording events of a compacted terminal.
  Read them with `terminal_events`.
- The `sqlite3` shell and other SQLite tools cannot expand the blocks.
- A search of the output of many terminals with `terminal_events` and `text` reads each
  terminal from its start. It can reach the time limit of a query.
- A live terminal keeps one row for each event until it ends.
- The first start after the upgrade to format 26 takes longer, at most about one minute
  and the `VACUUM`. On an Apple silicon laptop, an archive of 1.1 GB with 127
  terminals and 3 million recording events took 14 seconds to compact, and its file
  became 55 MB. A larger archive finishes its compaction in the background, and a
  later start makes its file smaller.

### Database upgrades

The server upgrades the database by itself at start, in one transaction. A failed
upgrade changes nothing and stops the start. The current format is 33. Formats 3
through 33 are supported. Format 3 shipped in v0.0.1.

#### Upgrade transaction

`internal/history/migrations/*.sql` is embedded in development and release binaries. The
server opens the archive after acquiring its exclusive instance lock, before
interruption recovery or serving requests. A pinned SQLite connection uses
`BEGIN IMMEDIATE` to serialize the version read and all pending migrations.

`PRAGMA user_version` tracks the last applied format. Scripts and version changes commit
as one transaction after column, index, and foreign-key checks. Any failure rolls back
the entire upgrade and stops startup. A failed SQL step reports its migration number.
WAL is enabled after the schema transaction commits.

SQLite 3.54.1 and later remove the JSON type from a subquery value. Thus the runner
wraps the `json_group_array` subqueries of migrations 9 and 17 in `json(...)` when it
loads them. The embedded files stay as released.

#### Formats

- Empty databases run the format 3 baseline, then migrations 4 through 33. In the same
  transaction, a new database sets `worktree` to true in the settings JSON, so new
  installations select **Use worktree** by default. Upgrades keep the saved value.
- Format 3, shipped in v0.0.1, gains projects and a nullable session project reference.
  Existing sessions remain standalone, with their original workspace and history.
- Format 4 gains settings, preparations, and managed worktree tables. Defaults use
  Shell, no worktree, base `HEAD`, and an empty tool list. Existing projects and session
  memberships remain intact.
- Format 5 gains the `sessions.archived` flag through migration 6. Existing sessions
  start unarchived so normal listing and restoration preserve their prior visibility.
- Format 6 gains indexes on run event sequences, nonempty output sequences, and start
  events through migration 7. Existing records and allocated sequences remain unchanged.
- Format 7 gains `appearance: "system"` in the settings JSON through migration 8.
  The upgrade preserves the settings revision and existing values.
- Format 8 removes the obsolete `continueCommand` field from saved tools through
  migration 9. The upgrade keeps tool IDs, order, startup commands, and the settings
  revision.
- Format 9 gains the `sessions.auto_title` column through migration 10. Existing
  sessions keep their titles as user titles, with an empty derived title. The upgrade
  does not guess which old titles were defaults. Sessions with an empty derived title
  never get automatic titles. It also adds `titleTool: "none"` to
  the settings JSON, so automatic titles start off. The settings revision stays.
- Format 10 gains the `server` table through migration 11. Its one row keeps the last
  port of the server, with `0` for no saved port. The first start after the upgrade
  saves a new port.
- Format 11 gains `updateCheck: true` in the settings JSON through migration 12. Thus
  the daily release check starts on, even after an upgrade. The settings revision and
  the other values stay.
- Format 12 gains the nullable `sessions.parent_id` column and its index through
  migration 13. Existing sessions stay top-level sessions.
- Format 13 gains `port: 0` in the settings JSON through migration 14. Port `0` selects
  the automatic port, so the server keeps its last port. The settings revision and the
  other values stay.
- Format 14 gains `titleCommand: ""` in the settings JSON through migration 15. The
  custom title tool runs this command. The upgrade saves no command and keeps the
  selected title tool, the settings revision, and the other values.
- Format 15 gains `remoteHost: ""` and `remoteLogin: ""` in the settings JSON through
  migration 16. Thus remote access starts off, also after an upgrade. The settings
  revision and the other values stay.
- Format 16 gains tool types, built-in tools, and title models through migration 17:
  - Each tool gains a type, a default model, and a default thinking effort. The type
    comes from the first word of the command, without its folder: `codex`, `claude`,
    `agy`, and `code-puppy` keep that name, and other commands are `custom`. The model
    and the effort start empty, so each launch submits the same command as before.
  - A saved tool becomes the built-in tool of its type when its command is the command
    of the built-in tool, with the CLI name or a [CLI path](#tool-program) as the first
    word. A path of more than 500 bytes or a relative path is no CLI path. The path
    becomes its CLI path, and the tool keeps its ID and name. Only the first such tool
    of a type does. Other saved tools stay tools of the user, with the type `custom`
    and an empty `path`. Every saved tool stays on, and each launch submits the same
    words as before.
  - A type without such a tool gets a new built-in tool that is off. Its ID is
    `builtin-` and the type, or a random ID when a saved tool has that ID. A new name
    that another tool has gets the suffix ` (built-in)`, and a random suffix when that
    name is taken too. The built-in tools then come first in the list: the saved ones
    in their order, then the new ones. The other saved tools follow in their order.
  - The migration sets `checkTools`, so the next start runs the tool check.
  - The settings gain `titleModel` and `titleEffort` with the model and the effort of
    the earlier command of the saved title tool.
  - Each preparation gains `toolType`: the type of its tool when that tool is a
    built-in tool, `custom` for other tools, and an empty type for Shell. Its `model`
    and `effort` start empty.
  - The upgrade keeps the settings revision and the preparation revisions.
- Format 17 gains `remoteOn`, the switch of [remote access](#remote-access-settings), in
  the settings JSON through migration 18. The switch starts on only when `remoteHost`
  and `remoteLogin` are both saved, because remote access was on there before.
  Elsewhere it starts off. The settings revision and the other values stay.
- Format 18 gains the nullable `sessions.pinned_at` column through migration 19. It
  keeps the time of a [pin](#pinned-sessions). Its check allows a pin only on a
  top-level session that is not archived. Existing sessions start without a pin.
- Format 19 gains `prompts: []`, the [saved prompts](#saved-prompts), in the settings
  JSON through migration 20. The settings revision and the other values stay.
- Format 20 gains the `events.quiet` column through migration 21. It marks the
  [quiet events](#quiet-events). Existing events are not quiet. The column has no
  `CHECK` constraint, so the addition of the column does not read the existing events. The foreign-key check of the upgrade transaction still
  reads all events, as in each upgrade.
- Format 21 gains `permission: ""` on each tool in the settings JSON and on each
  preparation, through migration 22. The empty [permission mode](#permission-modes) adds
  no option, so each launch submits the same command as before. The order of the tools,
  the settings revision, and the preparation revisions stay.
- Format 22 gains `promptGroups: []`, the groups of the
  [saved prompts](#saved-prompts), in the settings JSON through migration 23. Each saved
  prompt gains `group: ""`, so it stays at the top level of the ＋ menu. The order of
  the prompts, the settings revision, and the other values stay.
- Format 23 gains `codeMode: false` on each tool in the settings JSON and on each
  preparation, through migration 24. This value adds nothing, so each
  launch submits the same command as before. The order of the tools, the settings
  revision, and the preparation revisions stay.
- Format 24 gains the empty `terminal_rows` table of the [row log](#row-log) and the
  `runs.row_log` column through migration 25. Each earlier run gets `row_log` 0, so the
  server builds its log after the start. The migration removes the index on nonempty
  output sequences, because search no longer reads it. The events stay unchanged.
- Format 25 gains the empty `terminal_blocks` table of the
  [compacted terminals](#compacted-terminals) and the `runs.blocks` column through
  migration 26. Each earlier run gets `blocks` 0. The upgrade transaction moves no
  events. After the upgrade, the server start compacts each ended run, in its own
  transactions. Then it rewrites the file once. See [file size](#file-size).
- Format 26 removes built-in Code Puppy support and normalizes built-in tool names
  through migration 27:
  - Any built-in tool with type `code-puppy` leaves the tool list. If it was the default
    tool, Shell becomes the default tool when Shell is on, else the first remaining tool
    that is on, or Shell turns on when none is on. Custom tools stay.
  - A saved `code-puppy` title tool resets to `none`, with empty `titleModel` and
    `titleEffort`.
  - Each preparation with `toolType` `code-puppy` becomes `custom`, clears `model`,
    `effort`, and `permission`, and keeps `command` unchanged when no model or permission
    option is saved. When options are saved, it trims only trailing ASCII spaces from
    `command` before appending the options.
  - Each remaining built-in tool gets the standard name of its agent type: **Codex**,
    **Claude Code**, or **Antigravity**. If a custom tool uses that name, the built-in
    tool gets the suffix ` (built-in)`, or keeps an existing free random suffix, or gets
    the first free numbered suffix (` (built-in 2)`, ` (built-in 3)`, and so on) when
    that name is taken too.
  - Tool IDs, commands, options, order, the settings revision, and preparation revisions
    stay.
- Format 27 changes the tools in the settings JSON and each preparation through
  migration 28:
  - Each tool and each preparation loses `codeMode`. bbflow no longer adds the Code
    Mode variable of Claude Code to a command. A tool or a draft that had Code Mode on
    then starts Claude Code without that variable. The user can set
    `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1` in the shell or in the settings of Claude
    Code.
  - Each tool gains `firstMessage`, the choice of the
    [message at the start](#message-at-the-start). A built-in tool gets `argument`, and
    a Custom tool gets `manual`.
  - The order of the tools, the settings revision, and the preparation revisions stay.
- Format 28 gains `sessions.fork_source` and `sessions.fork_cutoff` through migration
  29. Existing sessions are not [forks](#session-forks): they get no source and the
  cutoff 0.
- Format 29 converts tool origin metadata and adds external plugin storage through
  migration 30:
  - Each saved tool replaces `builtin` with `origin` (`builtin` when `builtin` was true,
    else `custom`).
  - Settings gains `plugins: []` for the manifests of installed external CLI plugins.
  - Existing tool IDs, names, commands, options, order, settings revision, and
    preparation revisions stay unchanged. Title-only built-ins (such as Apple) have no
    row in `tools`.
- Format 30 gains `runs.recency` and `runs.recency_seq`, the [recency](#recency) of each
  terminal, through migration 31. Each terminal without blocks gets the time and the
  sequence of its latest `start` event or `input` event that is not quiet. Each other
  terminal gets `recency_seq` 0, and the server reads its blocks after the start. The
  events do not change.
- Format 31 replaces the default model, effort, and permission mode of each tool with
  profiles through migration 32. Each tool loses `model`, `effort`, and `permission`,
  and gains `profiles: []` and `defaultProfile: ""`. The upgrade makes no profile, so
  these three tool defaults are lost. The preparations keep their own choices.
- Format 32 becomes format 33 through migration 33, which changes no data. From format
  33, a saved plugin manifest can have `title.prompt`. A bbflow that supports only
  format 32 or earlier thus rejects the database before it can save the settings
  without that field.
- Format 33 opens without running scripts or rewriting history, settings, or metadata.

#### Preserved data

The upgrade preserves IDs, timestamps, event sequences, original blobs, text, drafts,
and attachments. It also preserves the highest allocated event sequence. Migration
starts no agents and replays no input. Startup interruption recovery still runs
afterward. Repeated or concurrent opens see the committed version and skip completed
steps.

#### Rejected formats

Formats 1 and 2 have no known migration path in this repository. They, nonempty
unversioned databases, and formats newer than the
[current format](#database-upgrades) are rejected without changing their schema or
records. A newer format error asks for a newer executable. There is no
downgrade path, external migration command, or automatic backup.

### Read-only SQL

`bbflow query` runs one read-only SQL statement on a separate connection. SQLite
enforces the read-only rule. bbflow has no SQL parser.

Each query opens a separate `mode=ro` connection with `query_only` enabled and
`trusted_schema` disabled. The SQLite authorizer permits only reads, selects, recursion,
and functions. It rejects file and extension functions, which bbflow does not install.
The connection has one function of bbflow, the table function
[`terminal_events`](#reading-compacted-terminals).
All other operations, including PRAGMAs, transactions, schema changes, and ATTACH, are
denied. SQLite prepares the SQL and its remaining text before execution.

The server rejects a second statement. The result must be read-only and have columns. No
SQL parser or prefix-only write check is maintained in bbflow.

The connection uses a five-second cancellation context that applies during preparation
and row stepping. It does not share the terminal capture connection. See
[COMMANDS.md](COMMANDS.md#query-sqlite) for the result format, the size limits, and the
`truncated` flag.

### Storage report

The `storage-report` operation returns the storage use of the archive. `bbflow storage`
prints it as Markdown. See [COMMANDS.md](COMMANDS.md#storage-report) for the report
sections.

#### Read method

`Store.StorageReport` uses its own `mode=ro` connection and one read transaction, so the
page counts and the event totals come from one snapshot. It does not block capture. A
long read can keep the WAL from a full checkpoint until the read ends. The read stops
after 10 minutes, or when the client closes its connection.

The report reads every event row once with one plain table scan, and Go adds up the
rows. The scan reads the byte lengths of `data` and `text` from the record headers. Thus
SQLite does not copy the payloads, and an attachment larger than the 1 MiB value limit
of the read connection does not stop the report. A `GROUP BY` is not used, because its
sort records copy the payloads. Only start events return their data, for the tool names.
A synthetic archive of 1.4 GB with 6 million events took about 2 seconds on an Apple
silicon laptop.

#### Reply size

The reply lists only the sessions that the report shows: the 10 largest sessions with
events, and the 5 largest sessions with events in each of the 3 largest projects. Counts
of all sessions, archived sessions, sessions with no events, and terminals are separate
fields. Thus the session lists have a fixed limit for any number of sessions or events.

Three lists have no limit. `projects` has one entry for each project with sessions,
`days` has one entry for each UTC day with events, and `kinds` has one entry for each
event kind. A project entry uses about 120 to 300 bytes of JSON, and a day entry about
100 bytes. If the reply is larger than the 16 MiB protocol limit, the server sends the
error `the result exceeds 16 MiB` in its place. `bbflow storage` then prints that error
and no report, and exits with code `1`. This needs tens of thousands of projects with
sessions, or more than 100 years of days with events.

A start event from bbflow 0.0.4 or earlier has no tool. As in the terminal list, the
first terminal of a session then uses the tool of the session preparation.

#### Estimates

Event counts and the bytes of each events column are exact. The events of
[compacted terminals](#compacted-terminals) count too, with their data bytes before
compression. The report reads their kinds, times, and data lengths from the `meta` of
each block, and it does not expand `data`. The embedded SQLite build has no `dbstat`
table, so the report cannot measure each table or index. SQLite also does not record
which pages belong to a session. Thus each size for a session, project, kind, or day is
an estimate:

- An event row counts its data and text bytes, plus the average overhead for each event
  row.
- An event of a block counts its share of the compressed bytes of its block. The share
  of an event follows its data bytes. The shares of a block add up to its bytes.
- The average overhead is the used space, less the data and text bytes of the rows and
  the bytes of the blocks, divided by the number of event rows. The used space includes
  the [row log](#row-log), so the overhead has its bytes too.

The estimates add up to about the used space. The totals give the events and the data
bytes of the compacted terminals, and the stored bytes of their blocks.

### Data handling

Input/output and launch arguments can include secrets. No redaction or encryption is
implemented. The local archive is not isolated from other processes running as the same
OS user. bbflow implements no telemetry or cloud storage.

All durable bbflow data is in `history.sqlite`:

- Session and run metadata.
- Original terminal input and output blobs, as rows or in the compressed blocks of
  compacted terminals.
- Command and resize events, and interruption notices.
- Draft revisions, attachment bytes and metadata, derived text, and the row log.
  Reopening SQLite is enough to read this data without transcript sidecars or in-memory
  caches.
  `server.json` holds only disposable connection information.

The server log is diagnostic output. Lock files coordinate live processes and do not
hold history. SQLite manages its own WAL and shared-memory files. The main database file
alone is not a consistent copy while writes are active. Workspace contents, provider
credentials, and live process memory are outside this store.

There are no backup or restore commands, snapshot/export helpers, or cloud replication
integrations in this version.

## Limitations

Each feature section has its own Limits sub-section. This section has only the limits
that apply to bbflow as a whole.

- Native session mapping/resume, a fork from an earlier point of a session, imports,
  native agent attachments, and Windows support are absent.
- Recording bytes does not preserve hidden agent state or guarantee complete semantic
  messages.
- Host crashes and server SIGKILL can lose uncommitted bytes and prevent cleanup.
- Provider-owned daemons retain their lifecycle.
- bbflow stops the launched group and a shell's foreground job. It does not track other
  background groups.
- A session has at most one live session terminal, and at most one live side terminal.
- Linux runtime behavior and large archives are unverified.

## Validation

This section records the checks of each feature. The groups follow the order of the
feature sections. A fixture is an automated test. A browser check or a live check was
one run by hand or by an agent, and its text states what it used.

### Checks of builds and the core workflow

The UI-only workflow passes `CGO_ENABLED=0 go test ./...`, `go vet ./...`,
`go test -race ./...`, `make build`, and `make web-check` on macOS. A browser smoke test
used a compiled binary to create a shell and type a command. It opened a second view and
closed that view. Then it reconnected, stopped the session, and
reloaded its readable final screen. The test used a temporary instance and workspace,
with no real agent CLI.

A clean frontend dependency install and bundle build also pass. The bundled UI was
checked with direct terminal input, message submission, automatic reconnect after
pausing the server, and stopped-session reload. The browser reported no
errors. The temporary server and shell exited after validation.

- `make check` passes with `go vet`, staticcheck, exhaustive, and nilaway on the Go
  code. `make race` passes. A switch on `RunStatus` without two of its values failed
  the exhaustive check in a manual run.
- Fixtures of `internal/guard` check that `Run` returns a panic as an error, writes the
  panic and its stack to the log, and runs the deferred calls. They also check that a
  panic in a goroutine of `Go` does not end the process.
- A runtime fixture panics in `publish` for a real shell: at the start event, in the
  reader of the PTY, and in the control loop. Each time the run gets the status
  `failed` with the internal error, and `publish` gets no event after the return. At
  the start event, no process starts. In the other cases, the process of the shell
  ends. In the control loop case, a foreground job with a process group of its own
  ignores SIGHUP and writes output, and it ends too. Without the SIGKILL to the
  foreground group, this case failed.
- Before the server read the rest of the output after a capture failure, that fixture
  did not end in about 1 of 150 runs under load. The shell had its prompt in the PTY.
  With the read, 600 runs under load passed with the race detector.
- A server fixture panics in the write of a quiet flag of a real terminal. The view
  gets the exit message with the internal error and the status `failed`. The session
  leaves the live sessions, and the session list still answers.
- A row log fixture panics in the write of a row that left the screen. The log then
  gives no rows to search. After the end of the terminal, the log has the row from the
  recorded events, and search finds it. Without the mark, this fixture failed.
- A release fixture panics in an update and in a check, with a fake provider. The
  update shows as failed with the offer available, and a second update starts. The
  check shows the internal error and no check in progress, and the next request runs a
  check. Without the recovery, this fixture failed.
- A start fixture panics in the preparation of a start. The view then gets no start
  status for ten intervals. Without the stop in a deferred call, this fixture failed.
- Go integration tests use temporary instances, real server processes, synthetic shell
  commands, and WebSocket views. They cover raw bytes, arguments, resize, Ctrl+C, exit
  status, closed views, and background capture. They also cover reconnect to the same
  PID, explicit stop, foreground job cleanup, shared workspaces, and SQL scope.
- They verify interrupted runs without input replay. They also verify that input from
  either of two views moves the real PTY size to that view.
- Two draft watches on a real server receive each save and a pending send, and a stale
  save gets the latest draft back.
- Server fixtures check the [shared connection](PROTOCOL.md#shared-connection). Each
  reply has the ID of its call, and `ping` gets `pong`. A stream operation, a nested
  `calls`, and an unknown operation get an error with the ID. A request without an ID
  closes the connection. So does an ID that is not larger than the ID before it: the
  same ID at once after its reply, a smaller ID, a leading zero, zero, and a word. A
  failed write of a reply closes the connection. A result above 16 MiB gets an error,
  and the connection stays usable. A sent message keeps `&`, `<`, and `>` without
  escapes. A panic of an operation gets an error with the ID,
  the log gets its stack, and the server and the connection continue. A slow usage
  check does not delay a later call. A cancel ends
  the process of that check without a reply, and the connection stays open. A close of
  the connection ends the process too. A server stop closes an idle shared connection at
  once. During a server stop with a running call, a new call gets `server is stopping`.
  The running call still sends its reply, and then the connection closes. A remote save that changes the login gets its reply, and then its shared
  connection and another remote connection close.
- Web fixtures check the client of the shared connection. Calls before the greeting
  wait, and then follow the `calls` request. Replies in any order settle their calls,
  and an error reply rejects only its call. A cancel sends `cancel`, and a call canceled
  before the greeting is never sent. A lost connection fails the pending calls without
  a resend, and the next call opens a new connection. A restarted server fails each
  waiting call with the restart message. A call times out alone while the server
  answers pings. A connection that sends nothing for 10 seconds after a call or a ping
  counts as lost, also after the last call timed out. The next call then opens a new
  connection and does not send the failed call again. A canceled call without a ping
  leaves the connection open. A file view and an upload use connections of their own.

Earlier browser checks with synthetic terminals verified creation, direct input,
multiline composition, file selection, and clipboard images. They also verified saved
drafts, session changes, stopped-screen reload, and reconnection after a paused server.
Two-tab checks verified shared output and stop for all views. Those
checks do not establish compatibility with real agent approval flows or untested agent
CLI versions.

- `TestDemo` builds `bbflow` and `bbflow-demo`, then starts, seeds, restarts, and cleans
  real servers in temporary instances. It starts the demo server with `bbflow-demo
  start` and synthetic agent variables. It checks that `restart` refuses an instance
  without the demo marker and that its server keeps its PID.
- `TestServerEnv` checks the environment of `bbflow-demo start` and `restart`. It
  removes the session variables of Claude Code, Codex, and bbflow, and `GIT_EDITOR=true`.
  It keeps `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `GIT_EDITOR=vim`, and other variables.
- A live check started a temporary instance with `bbflow-demo start` from a Claude Code
  2.1.333 session. It added a synthetic `CLAUDE_CONFIG_DIR`, `GIT_EDITOR=true`, and
  `CODEX_THREAD_ID`. `ps -E` on the server showed `CLAUDE_CONFIG_DIR` and none of the
  session variables. macOS `ps` did not show the environment of the session shells, so
  this check did not read it. `bbflow-demo restart` then refused the instance, which
  had no demo marker.
- Codex 0.172.0 `codex sandbox -- /usr/bin/env` printed `CODEX_SANDBOX=seatbelt` and
  `CODEX_SANDBOX_NETWORK_DISABLED=1`. A review in a live Codex session found
  `CODEX_SESSION_ID`, `CODEX_THREAD_ID`, and `CODEX_TOOL_CALL_ID` in its commands. The
  list of Codex variables comes from these two checks.

### Checks of release and update

- Release check fixtures use a fake curl, a synthetic release, and this test binary as
  bbflow 0.0.1 and 0.0.2. They verify that a server start offers the release without a
  download, and that `update-start` installs it and starts a new server. They verify a
  restart without a download when the executable already has the release, the reason of
  a failed download, and an unchanged server after it.
- A server stop during a hanging check ends at once and leaves no temporary files.
- A failed server check gives the installer message as its reason, not the exit status.
- An in-process server fixture with a fake release source verifies a single check across
  setting changes, the offer in the status watch, rejected versions, a second update,
  and a failed restart. The offer stays when the setting changes to off.
- The fixture verifies that the status watch shows a running check, the check time, and
  a failed check, which keeps the earlier offer.
- `update-check` runs a check while the setting is off. A request during a running
  check starts no other check. A view can start the offer of that check.
- Quick checks with the same result change the status watch by their count, also when
  the watch does not see them run.
- The checks that end during an update apply after the update fails. The failure
  stays with its release when a check finds the same release, a newer release, or no
  newer release. A failed check keeps the offer of a successful check before it, and
  a successful check after a failed one applies. Until the failure, the state keeps
  the update in progress and the earlier check time. At most two held results remain.
- A development build sends its version and no check state. It rejects `update-check`
  and `update-start`.
- A newer save can reply first, and an earlier save does not then apply.
- A stale offer starts a check at once.
- A release fixture changes the executable back to 0.0.1 after a restart offer: the
  confirmed restart downloads nothing, and the server offers the download.
- A second confirmation of the restart then fails.
- A check of the same release and action keeps the revision.
- Web fixtures verify the text of the **Updates** card, the check times, the dialog
  text, and the session warning.
- A fake DOM fixture verifies that the open dialog counts the live sessions of the
  latest status message and shows the titles of the current list. It also verifies that
  a new offer closes the dialog, that the view confirms the revision of the shown offer,
  and that a lost status watch hides the offer.
- The fixture verifies the dot on **Settings** and its accessible name. A failure stays
  when the offer changes or goes, and the red dot shows it. **Check now** shows
  **Checking…** until the status watch reports the check. A status message from before
  the request does not end it. A new count of checks ends it, also with the same check
  time. A failed request shows its reason until a later check.
- A lost watch during a pending start that then fails allows no other attempt.
- A failed start without a change allows one.
- A failed settings update in migration 12 rolls back and keeps format 11.

### Checks of the server and the menu bar

Menu fixtures cover repeated start, restart, server crashes, shutdown with an active
session, and protection against stopping a replacement instance. A manual macOS check
confirmed Open UI and Quit bbflow from the standalone executable. `web/logo.test.mjs`
verifies the SVG source, its light and dark colors, and the fixed-color README copies.
Visual inspection checked the rendered light and dark logo SVGs, the built 44-pixel
menu bar PNG (transparent background, 31 by 26 pixel mark), and the built 180-pixel
home screen PNG. A unit test verifies that the page links the apple-touch-icon, and
that the icon is a 180-pixel PNG with only opaque pixels. It also verifies the mid-gray
tile and the dark colors of the logo. The updated native companion also launched and
exited with its server.

The automated checks of [remote access](#remote-access) use no Tailscale Serve proxy.
Each check sends the requests of such a proxy to the loopback port:

- A test of a real temporary server sets `remote`, `remote-host`, and `remote-login` with
  the CLI, and it checks the printed status. It verifies status 403 for a page request
  and a WebSocket upgrade while remote access is off, with one value only, and with both
  values while the switch is off.
- While the switch is off, it verifies the body `remote access is off` for the saved
  host and `invalid host` for another host.
- With the switch on and both values, it verifies the page, the policy with the remote
  WebSocket origin, and the unchanged policy of a local page.
- It verifies status 403 for no login, another login, two login headers, a request with
  only the Funnel header, another host, a longer host, and the remote host with a port.
- It verifies status 403 for a remote upgrade with a foreign Origin, the HTTP origin of
  the remote host, another port, and no Origin.
- It verifies status 403 for a page request and an upgrade with a loopback Host and the
  headers of a proxy. The cases are remote access off, the saved login, another login,
  no login, and the Funnel header. It verifies that each proxy header alone has this
  effect, and that a direct local request still gets the page.
- It verifies that a change of a value closes a remote status watch and keeps a local
  one, and that a save of another setting keeps the remote one. It verifies that the
  switch closes a remote status watch too when it turns off, and that it keeps the login.
- It verifies that the saved switch and values apply again after a server restart.
- It verifies that a saved host with a port admits that Host and rejects the host
  without the port.
- Server tests apply settings of revisions 3 and 2 in that order and verify that the
  switch that revision 3 turned off stays off. A table test verifies the body of each
  failed check, in the order of the Host, the switch, and the login. Other tests cover
  the proxy headers and the remote Origin rule. One test changes the remote host between
  the check and the upgrade of a request, and verifies that the Origin of the new host
  fails.
- Store fixtures cover the rules of the two values, a save of one value alone, and a
  title tool change that keeps them. They also cover a switch without the values, a
  switch that keeps the values when it turns off, and a save of the values that keeps
  the switch off.
- Migration fixtures upgrade a frozen format 15 archive with a saved custom title
  command. The upgrade keeps it and adds the two empty values. A blocked settings update
  rolls back migration 16.
- Migration fixtures upgrade a frozen format 17 archive with both values saved, and the
  switch turns on. Fixtures with one value, the other value, and no value keep the switch
  off, with the same values and revision. A blocked settings update rolls back migration
  18. Four concurrent opens upgrade a format 17 archive once.
- Web fixtures cover the **Remote access** card. A field saves alone on blur and on
  Enter, and Enter with the blur after it sends one save. An input during the save makes
  the blur save again, for a saved value and for a rejected value. The fixtures also cover the
  saved lower case host name, the status texts, a rejected value, Escape, and a
  rejection before and after **Done**. A protocol fixture verifies `wss://` on an HTTPS
  page and `ws://` on an HTTP page.
- Web fixtures cover two views: one view removes the login, and a save of the host in
  the other view applies to the latest settings. The login stays removed.
- Web fixtures cover the switch: a save at once with the saved values, field saves that
  keep it off, the status of a switch without both values, and a switch that keeps the
  host name when it turns off. After another view changed the login, a click sends no
  save, the field shows the new login, and a second click turns remote access on for
  it. A failure after **Done** gives a toast.
- Web fixtures cover a click on the switch while a field still has focus: the field saves
  first, then the switch. With a rejected login, two clicks send no save of the switch,
  and the error of the field stays. After Escape, the click turns remote access on for
  the saved login.
- Web fixtures cover the order of a press: the press keeps the focus, and Off saves
  before an edited login. A host save at the click that takes a login from another view
  sends no save of the switch, and a second click turns access on for the login in view.
  A save of the login keeps the error of a rejected host, and **Done** repeats that
  error in a toast.
- Model fixtures verify that a field save before the switch in the queue is no conflict,
  and that a click that turns the switch off needs no check.
- `curl` requests to that demo server, with the Host and the login header of a proxy,
  gave status 200 for the page and 101 for the WebSocket upgrade. They gave 403 without
  the login, with another login, and after remote access went off.
- A browser check of a demo instance clicked the switch before any value was saved. The
  status told that remote access needs both values. After a save of a sample host name
  and login, the card showed that remote access is on. `curl` requests with the headers
  of a proxy then gave status 200.
- After `bbflow settings set remote false`, the same request gave status 403 with
  `remote access is off`. A request for another host gave `invalid host`. The login
  stayed saved. In the page that still showed **On**, a click read the new settings,
  sent no save, and showed **Off**. A second click turned remote access on. The card
  also fit a view 375 pixels wide.
- In the card without **Save**, Tab from **Tailscale host name** saved the host name in
  lower case, and Enter in **Tailscale login** saved the login. The status then showed
  **All settings saved**. A save of the host name while the switch was off kept it off.
  Escape in the login field restored the saved login.
- In the browser pane of the desktop app, a mouse click on the switch kept the focus in
  the login field with an edit. With access on, the click saved Off first, and the saved
  login stayed the earlier login. A second click saved the edited login, then turned
  access on for it. No check used Safari.

A manual check used a real Tailscale Serve proxy of Tailscale 1.104.7 on macOS, with
`tailscale serve --bg PORT` for a demo instance:

- While remote access was off, the HTTPS address gave status 403 with `invalid host`,
  from the Mac and from an iPhone in the tailnet.
- After a save of the host name and the login in the **Remote access** card, `curl` on
  the Mac got status 200 and the policy with the remote WebSocket origin.
- A WebSocket upgrade through the proxy got status 101. An upgrade with a foreign Origin
  got status 403.
- A request with a `Tailscale-User-Login` header of another user got status 200. Thus
  the proxy replaced the header of the client with the login of the device.
- The iPhone then loaded the web UI in its browser. The check did not record the
  operations that the user tried there.
- Before the local request rule had the proxy headers, a request with the Host
  `localhost:PORT` through the proxy got status 200. With the rule, a page request,
  `GET /client-config`, and a WebSocket upgrade with a loopback Host got status 403. A
  request that named the forwarding headers in its `Connection` header also got 403.
- With the remote Origin rule, an upgrade through the proxy got status 101 for the
  HTTPS origin, and 403 for the HTTP origin of the same host and for no Origin. The
  policy of the remote page named only the `wss://` origin.
- A direct request to `localhost:PORT` still got the page and the upgrade.
- After a rebase onto the mobile layout and a server restart, the same address gave
  status 200 and 101 again, with the saved values.
- `tailscale serve --bg --https=8443 PORT` for a local test server gave the Host
  `my-mac.example.ts.net:8443`, with the real host name, and a login header. Remote
  access of bbflow was not used on that address.
- The same address for a port with no server gave status 502.

### Checks of the sidebar and archive

Archive fixtures cover more than 100 saved drafts, search before pagination, and literal
wildcard characters. They cover restoration after project removal and preservation of
draft revisions and original attachment bytes. They also verify rejection of active runs
and unfinished launch claims.

A real temporary server test creates two drafts in a project and saves independent
messages. It archives one draft, restarts the server, then finds and restores that
draft. It starts a synthetic shell and verifies rejection of an archive request while
the shell is active. Then it stops the shell, archives the session, and replays its
output. Restoration starts no process.

Web fixtures check that the default sidebar width in `style.css` stays inside the divider
limits for every window width from 951 to 3000 pixels. They also check the default width
at window widths of 1200, 1600, and 1920 pixels.

- Browser checks with a temporary instance verified separate sidebar drafts and saved
  session names and multiline messages before launch. They verified session changes,
  exact draft reload, archive and restore, and disabled launch for archived drafts. They
  also verified preservation of the unsent editor after launch and stop. They also
  verified archived search, page 2 with over 100 synthetic archived items, search for an
  item outside page 1, and narrow-layout search.
- No browser errors were reported.
- The tests used synthetic shells, not a real agent CLI.
- Web fixtures check the open of a session. A close of a session connection ends a
  connect that still waits for its session message, and it does not change a connect
  that got that message. The draft form stays hidden when a close comes during its open.
  When two opens of the form overlap, the form shows the draft of the later open, also
  when the settings of the earlier open arrive last. A stopped open leaves the form of
  the earlier draft, shows no new form, and reads no workspace. The open of a
  sub-session draft changes no part of the form before the reply about its parent, also
  when that read fails. The open of the form ends before the reply about the workspace,
  and **Start session** is off until that reply. A flush without an edit does not wait
  for that reply, and a save of an edit does. The form hides when the view selects
  another session, and it stays for its own session.
- A browser check used a demo instance at a width of 390 pixels. A TCP proxy added 150
  milliseconds in each direction. It added 600 milliseconds more before the first
  request of each new connection, as the time of a TCP and a TLS handshake. After a click
  on a row, the session rows were never off, and the other buttons were off for 1.5
  seconds.
- The same check clicked a second row during the open of the first one, at once and
  after 450 milliseconds. It also did this from a draft to a session, from a session to
  a draft, and with five rows in a row. Each time, the view showed the session of the
  last click with its terminal or its draft form, its draft in the message editor, and
  no error. A second click on the same row gave the same view.
- The check also ran at a width of 1300 pixels, with and without the proxy. A jump from
  the Messages view to an earlier terminal, **Back to live terminal**, Settings and
  **Done**, a row of Home, **Start session**, and **Continue in new terminal** each
  showed their view without an error. A change of the window size after an open sent
  one `resize`.
- A second browser check held chosen replies in the page and released them in a set
  order. It replaced the open of the page address before the first `session-config`
  reply. Home stayed hidden and sent no read until the later open ended. When the later
  open failed, Home showed with the error toast.
- That check replaced the open of a draft while its `settings-get` reply waited. The
  draft form did not show, and the page sent no `workspace-inspect`, also when the later
  open failed.
- That check clicked the row of the shown session while its `session-terminals` reply
  waited, and then changed the window size. The view sent no `resize` until the reply
  arrived, and then one, as without the second click.
- That check also went from one draft to a second draft, replaced that open with the
  open of a session, and failed the `session-config` read of the session. The form of
  the first draft was hidden from the selection of the second draft, and no form showed
  after the failure. Without a replacement, the form of the second draft showed.
- That check failed the replacement of the open of the page address while the reply to
  the first open still waited. Home showed with the error toast at once.
- That check held the `workspace-inspect` reply of a draft. The form showed with
  **Start session** off, and the other buttons were on. A click on the row of a live
  session showed that session while the reply still waited.
- The checks did not use a phone or Tailscale Serve.

### Checks of Home

- Web fixtures check the parts of Home that need no browser. They check the two groups
  from the session list and the pushed statuses, a live session outside the list, and
  the order of each group. They also check the unsent draft, the latest sent message,
  the time spans, the place line, and the text without a project.
- Web fixtures check the reads of the row data with simulated replies. A row reads
  again only after a status change. It reads its terminals until one reply gives them,
  also when a newer read replaces the first reply and when the first read fails. A row
  keeps its data after a failed read. Home reads each row again when it opens. A
  session that ends leaves Home. A live session outside the list reads its session
  data first. A row reads its top-level session when no list holds that session.
- Web fixtures run the view of Home with a small page of simulated elements. They check
  the rows of a removed project with **＋ Project** in place of **＋ New session**, the
  text without a project and without a live session, and both headings with **0**. They
  check that a hidden Home starts no read when a reply arrives. They check that the
  buttons are off while an action runs, also on new rows, and the text of an
  unavailable server. They check that the rows stay on during an open of a session, also
  new rows, while the other buttons are off.
- Web fixtures check that a live session keeps its row when it leaves the list, before
  a read replies. They check that a change of the rows keeps the button of each
  session, and that one row that changes its place moves only its own button.
- A browser check used a demo instance at widths of 1280 and 390 pixels. It checked the
  two groups, the New session menu, a draft from the menu, and a click on a row. It
  checked **Unsent message** after a saved draft, and the latest message after a send.
  It checked that Home shows with the drawer closed in the mobile layout.
- The same check entered a sidebar search without a match, and then opened Archived.
  Home kept its four live sessions, without idle times.
- A browser check with a new instance showed the text without a project. **＋ Project**
  on Home opened the Add project dialog.
- Headless Chrome 158 used a demo instance with 16 live sessions. A script created a
  draft and clicked **Archive** in the toolbar. The archive and the return to Home sent
  61 calls on the shared connection and opened no connection. The buttons were off for
  22 to 44 milliseconds in four runs. The longest time between two frames was 17
  milliseconds in each run. A session page then opened one
  shared connection, its terminal, the status watch, the draft watch, and one
  connection for each file view. The page had no errors. The check did not use Safari
  or remote access.
- A browser check at a width of 390 pixels blocked `/client-config`. Home showed the
  failed connection, for the address of Home and for the address of a session. A
  second check stopped the server of a demo instance while Home showed. In 16 seconds,
  Home showed the failed list refresh above its dimmed groups.
- The browser console had no errors.
- After the removal of the status notes and of the other secondary text, a browser
  check at widths of 1280 and 390 pixels showed Home with four live sessions. It showed
  both headings with **0** after a server restart, and **No projects yet.** with
  **＋ Project** in a new instance.
- A browser check with a demo instance started a sub-session, stopped its top-level
  session, and opened Archived. The row of the sub-session kept **↳** with the title of
  the top-level session. The check then removed both projects while four sessions were
  live. Home showed the four rows with their workspaces, and **＋ Project** in place of
  **＋ New session**.
- Safari in an iPhone 18 Pro simulator with iOS 27.2 showed Home of the demo instance
  with the drawer closed. That check only loaded the page.
- Safari in an iPhone 17 simulator with iOS 27.2 showed Home of a demo instance with 12
  live sessions in one project. A script scrolled the main area to its end. Output in
  a terminal then changed the status of a session, four times. The main area stayed at
  its end after each status change and each list refresh, and Home kept its 12 rows.
  That check scrolled with a script, not with a finger. It did not use a Home Screen
  web app.
- The checks used simulated agents and a mouse. They did not use a phone, touch input,
  or a real agent CLI. Only the scroll check used a project with more than five live
  sessions.

### Checks of session families

- Family fixtures verify family order by the latest member, paging by family, an
  included sub-session that brings its family, search context, and context parents in
  Archived. They verify family archive and restore, live members that block an archive,
  and the rules of a sub-session draft.
- Server fixtures create sub-session drafts with a Git repository. They verify the base
  from the parent branch, a start in the parent worktree, a new worktree from the parent
  commit, and the rejection of a parent draft workspace.
- A failed index creation in migration 13 rolls back and keeps the earlier format.
- Web fixtures verify the families of the list, context families, the place labels, and
  the merge of pages without a repeated family.
- A browser check of a demo instance with the Demo agent verified a start in the parent
  workspace, the family archive dialog, Home after the archive of a selected
  sub-session, restore of the family, and search context.
- No real agent CLI was used.
- Web fixtures also verify the status icons and texts and the first 5 sub-sessions of a
  family.
- Family fixtures verify a rejected archive when the confirmed sub-sessions differ.
- Server fixtures verify the base from a parent worktree after a branch switch and on a
  detached commit, and the rejection of a parent workspace before the first terminal of
  the parent.
- Server fixtures verify that a family stop ends only the listed members. A live
  sub-session that the request does not list continues, and so does another family. A
  member of another family, a sub-session in place of the top-level session, and a
  missing session stop nothing. Members without a live terminal are skipped.
- Web fixtures verify the sessions that Stop session and Stop family list, when each
  item shows, when a stop asks first, a member that creates its worktree, and the
  dialog text.
- A browser check of a demo instance stopped a family with three live members and one
  draft. It used the Demo agent and the Busy agent. The dialog listed the live members
  with their status, and not the draft. The members ended with the run status
  `stopped`. Live sessions outside the family continued. A stop with the keyboard only
  ended a selected sub-session and returned the focus to the ⋯ button of the row.
- A second browser check used **Stop session** on a top-level session without
  sub-sessions, and on a family parent with a live sub-session. Each dialog named one
  session. Only that session stopped, and the sub-session continued. The menu of the
  parent then showed **Stop family** below its line, and it stopped the sub-session.
- A third browser check used the row menus of a family. While only the parent was live,
  its menu had **Stop session** and no **Stop family**. With a live sub-session, the
  parent had both items, and the sub-session had **Stop session** with no line above
  it. **Stop session** on the sub-session stopped only the sub-session. The parent
  continued, and its menu then had no **Stop family**. Other live sessions continued.
- A fourth browser check simulated another view with separate WebSocket requests. It
  chose **Stop session** with the keyboard in these cases:
  - After a cancel and after Escape, the focus returned to the ⋯ button of the row.
  - When another view had stopped the session, no dialog opened, and the focus returned
    to the ⋯ button.
  - When another view had stopped and archived the session, no dialog opened.
  - When another view had removed the project of the session, the dialog still opened.
  - After the stop, the focus returned to the ⋯ button.
- A fifth browser check used shells that ignore SIGHUP, so each stop took the 2 seconds
  before SIGKILL. It chose **Stop session** with the keyboard in these cases:
  - Escape and the ✕ button during the stop left the dialog open. The ✕ button was
    disabled. After the stop, the focus returned to the ⋯ button.
  - A second Escape closed the dialog during the stop. After the stop, the focus
    returned to the ⋯ button.
  - With the server stopped, a submit and a close in the same task showed the error in
    a toast, and the focus returned to the ⋯ button. Without the close, the error
    showed in the open dialog and no toast showed.
  - When the dialog opened, the ✕ button was enabled and had the focus.
- A sixth check used real taps in Safari on an iPhone 18 Pro simulator with iOS 27.2.
  An XCUITest bundle sent the taps. Before the fix, a tap on any item of a row menu
  only closed the menu. The focus moved to the sidebar before the click, and the click
  reached the row below. After the fix, taps on **Stop session**, **Stop family**,
  **Pin**, and **Edit** of a project ran the item. Each stop dialog then stopped its
  sessions after a tap on its submit button. A tap outside an open menu still closed
  it.
- The six checks above ran when each stop from the sidebar asked first, also for idle
  sessions.
- A seventh check used headless Chrome 158 on a demo instance. It sent pointer and key
  events through the DevTools protocol.
  - **Stop session** on an idle session stopped it at once, without a dialog. This
    applied to a choice with the pointer and with the keyboard. After the keyboard
    choice, the focus returned to the ⋯ button of the row.
  - **Stop session** on the running Busy agent session opened **Stop this session?**
    with the summary **“Build tide chart” is running.** **✕** kept the session
    running. **Stop session** in the dialog stopped it.
  - **Stop family** on an idle parent with a new running sub-session opened **Stop
    this family?**. Only the line of the sub-session ended with **Running**. After both
    members were idle, **Stop family** stopped them at once.
  - Each stopped session showed **Ended · stopped**.
- A web fixture verifies that a focus move to the sidebar keeps a row menu open, and
  that a focus move to a control outside it closes the menu.

### Checks of pinned sessions

- Pin fixtures verify the Pinned group: the newest pin first, also for pins in quick
  succession and after the clock moved back, an order that recency does not change,
  families that leave their project group, sub-sessions, search context, paging, and an
  included session. They verify that Archived ignores pins, that
  an unpin returns the family to its project group, and that a pin stays after project
  removal.
- Pin fixtures verify the rules: a sub-session, an archived session, and a missing
  session cannot get a pin. A repeated pin keeps its time. Archive removes the pin, and
  restore does not add it again. The table check rejects an invalid pin. The 21st pin
  fails, and an unpin allows a new pin.
- A real temporary server test pins a family through `session-pin`, lists it in
  `pinned` and not in its project group, and finds the pin after a restart. An archive
  then removes the pin.
- Web fixtures verify the Pinned group first, a pinned session without a saved project,
  search in Pinned, Archived without Pinned, and a merge of pages in which pins do not
  count against the step of their project.
- `TestDemo` verifies the two pinned sessions of the demo.
- A browser check of a demo instance with the Demo agent verified **Pinned** above the
  projects, with the project name of each row. It verified a pin and an unpin from a row
  menu and from the More actions menu. It verified the focus after a pin with the
  keyboard, a pin of a live session, a pin that expands a collapsed **Pinned**, and no
  **Pin** for a sub-session. It also verified search context in **Pinned**, Archived
  without **Pinned**, an archive that removed the pin, and the phone layout. The browser
  reported no errors. No real agent CLI was used.
- A second browser check with two views verified that an open draft shows **Pin** after
  the other view unpins it. It also verified that a keyboard unpin expands a collapsed
  project group, with the focus on the ⋯ button of the row. After an unpin of a family
  behind **Show more**, the focus moved to the nearest later row.
- A third browser check collapsed **Pinned** and the project group. **New sub-session**
  of a pinned session, and the restore of a sub-session of a pinned family, expanded
  **Pinned** and showed the selected row there. In a window 420 pixels high, a keyboard
  pin from the end of the scrolled list, and a keyboard unpin from its top, scrolled the
  list to the focused ⋯ button.

### Checks of projects and launches

- Project fixtures cover a new instance without projects, launches in two projects,
  name order, canonical folder uniqueness, renaming, removal while a session runs, and
  restart persistence.
- Draft fixtures cover concurrent creation of independent drafts, preserved tool
  snapshots, Shell selection, attachment persistence, and starting a fresh draft after
  launch.
- Browser checks verified that project names are plain text without click actions. They
  verified that separate arrows expand or collapse groups and **＋** creates draft
  entries. They also verified that a new project leaves the current view unchanged. They
  also verified draft restoration after switching, reload and server restart, Shell
  launch in a worktree, and separate drafts for subsequent sessions.
- A headless Chrome check with the demo instance verified the project menu with the
  mouse and the keyboard. It verified the order of the items, the line above **Remove
  project**, the arrow keys, Escape, and a click outside the menu. It also verified that
  no later row covers an open project menu or session row menu.
- The same check renamed a project in **Edit** and saw the list sort it again. It saw
  the folder path on the clipboard and the confirmation of the ⋯ button. It ran
  **Search this project** with the scope **This project**. It removed a project with the
  keyboard while one of its sessions was open. The sessions then showed under
  Standalone, the pin stayed, and no error toast showed.
- A second check stopped a session in another view while a project menu was open. After
  **Copy folder path**, the list refresh replaced the ⋯ button, and the new button
  showed the confirmation. A rename moved the first of eight projects to the end, and
  the list scrolled to its focused ⋯ button.
- The second check also removed a project while Settings was open. Settings stayed
  open, and after **Done** the session was standalone. In a 390-pixel window, a keyboard
  removal of the project of the selected draft kept the drawer open and moved the focus
  to the search box.
- Web fixtures check the order of the project menu items, the line above **Remove
  project**, and a copy confirmation that stays on the new ⋯ button after a list refresh,
  including upward placement near the bottom of the list.

No real agent CLI was used for these project checks.

### Checks of settings, preparation, and worktrees

Launch fixtures cover persistent defaults, stale settings and configuration saves,
command snapshots after preset removal, and interrupted launch claims. They cover Git
subfolder and linked-checkout detection, clean creation, and rejection of removal for
active or dirty worktrees. Synthetic sh, bash, and zsh runs verify one startup input,
shell availability afterward, reconnect without replay, and an untouched composer draft.
These shell fixtures do not establish model availability or agent CLI compatibility.

Worktree fixtures verify the Antigravity trust option. An Antigravity launch in a
managed worktree trusts the project subfolder. A sub-session without its own worktree
trusts the same subfolder in the worktree of its parent. The data folder name has single
quotes, double quotes, and a backslash. sh reads the option as one JSON argument, and the
quoted text has no `\\` and no `'`. A new terminal adds the option only for
Antigravity and only in a managed worktree. A command near the length limit stays
unchanged. A manual check with Antigravity CLI 1.5.18 and zsh verified that the option
stops the trust question, also for such a folder name, and leaves the settings file of
Antigravity unchanged. It also verified that a trusted parent folder does not cover a
subfolder. fish was not available for a live check.

Title model fixtures verify that the default models give the commands of earlier
releases and that a chosen model goes between the fixed start and end of a title
command. They verify that Apple and Custom reject a model, that a settings save keeps
the title model, and that a stale title change saves nothing. A server fixture changes
the CLI path of Claude Code during a title test and verifies that the title tool does
not save. CLI fixtures cover `title-tool set --model` and its errors. Web fixtures
verify that a selection of an agent title tool waits for **Save and test** with its
default model, that a failed test keeps the selection and the model, and that a model
change waits for **Save and test**. They verify that a model edit goes when its test
fails after a close, and that a newer model from another view is no edit.

Upgrade fixtures verify that 100 custom tools still save after the upgrade adds the
built-in tools, and that a 101st fails. They give new built-in tools free IDs and names
when a saved tool has `builtin-codex` or `Codex (built-in)`. They leave a relative or
an overlong program a custom tool. Web fixtures verify that a refresh in one model
picker updates a picker of the type that is in view, with its chosen model, that the
later of two overlapping refreshes reaches every picker, and that the browser waits 35 seconds
for a model list.

Tool menu fixtures verify the order of the menus: the built-in tools and Shell by name,
then the custom tools in their saved order, with a line between the groups.

Shell fixtures verify that Shell that is off cannot be the default tool, that the
fallback default skips Shell and tools that are off, and that a draft and a new terminal
cannot choose Shell that is off. CLI fixtures cover `settings set shell`, and web
fixtures cover the switch of Shell and the menus without Shell. A web fixture verifies
the command that a draft shows for each choice, also for Shell before a save.

Built-in tool fixtures cover the migration of saved tools to built-in tools, the
presets that start off, and the suffix of a name that another tool has. Store fixtures
verify that a save keeps the built-in tools first, keeps their type, starts a new tool
on, turns a tool of the user off, and rejects a default tool that is off. They verify that the tool check turns on only installed tools, once,
and keeps the revision. Server fixtures verify the check at start, a failed check, and
that a draft and a new terminal cannot choose a tool that is off, while a draft keeps a
tool that turned off later. CLI fixtures cover `tool enable`, `tool disable`, the `on`
and `off` column of `tool list`, and the refusal to remove a built-in tool. Their
server finds no CLI, so the result does not depend on the computer. Web fixtures cover
the tool table and its columns, the switch of each tool, the **NOT FOUND** mark, the
moves among the tools of the user, and the **Default tool** menu without tools that are
off.

CLI path fixtures cover the accepted and the rejected paths and the command of each
built-in tool. A server fixture saves a built-in tool with the path of a synthetic CLI.
It verifies that the check finds that file, that the model list and the title command
run it, that a change of the path runs the list again, that the session command takes
the path, and that a tool of the user takes no path. Store fixtures verify that a save
keeps the name and the command of a built-in tool, and that a tool of the user is a
Custom tool. The migration fixture has saved tools with the
command of a built-in tool, a path, other options, and a quoted program. Only the first
two become built-in tools. The others become Custom tools. A web fixture verifies that the editor of a built-in tool
shows only the CLI path, that its save keeps the profiles of the tool, and that a saved
path starts the check and the title commands again.

Model fixtures cover the options of each tool type, the inferred type of a command, and
the rejection of model and effort names that are not safe in a shell line. They parse
synthetic output of `codex debug models` and `agy models`, including hidden Codex
models, Antigravity efforts in model IDs, and progress
lines. Server fixtures verify that a draft copies the defaults of its tool, saves its
own model and effort, and launches with their options. They verify that a new terminal
launches with the model and the effort of its request, and that it rejects the choices
that a draft rejects and a model or an effort for Shell. They verify that a model list
runs once until a refresh, that a failed list command keeps no list, and that a
missing CLI says so. Web fixtures cover the model and effort menus of each type, a
model without efforts, the efforts of a model of a static list, and the merge of a tool
edit. Interface inspection of Codex 0.171.0, Claude Code 2.1.330, and
Antigravity 1.5.15 found the list commands and the options. A
live run of each list command confirmed the output formats. No fixture starts a real
agent with a chosen model.

Permission fixtures cover the options of each mode, the order of the options after the
model and effort options, and the rejection of a mode of another type and of a mode for
Shell or a Custom tool. Store fixtures save a mode in a profile of a built-in tool and a
mode on a draft, and keep both after a reopen. Server fixtures verify that a draft
copies the mode of the default profile of its tool, and that a draft and a new terminal
launch with the options of their mode. They also verify that both reject the modes that
the store rejects. Web fixtures verify the menu of each type, the command in the profile
editor, and the saved mode.

Profile fixtures cover the [profiles](#profiles). Store fixtures save, check, and
reopen the profiles and the default profile. Plugin update fixtures cover invalid
profiles and their reset. Server fixtures check the choices of a new draft. Web
fixtures cover the **Profiles** card, profile changes against newer settings, and the
**Profile** row of a draft.

A live run of Codex CLI 0.172.0 in a PTY showed `Workspace (Ask for approval)` without
options, `Workspace (Approve for me)` with `--approve-for-me`, and `Read Only (Ask for
approval)` with `--sandbox read-only` in `/status`. Its `/permissions` menu listed the
four Codex choices. The menu described **Approve for me** as "Only ask for actions
detected as potentially unsafe." The other modes were checked only in the help of each
CLI. No check verified what a mode does inside its CLI, and no fixture starts a real
agent from a bbflow session with a mode.

Fixtures of the [message at the start](#message-at-the-start) verify the choice of each
tool: the default of each type, a save without a value, a Custom tool with `argument`,
and an unknown value. They verify the text that each type adds to the command, and
that a Custom tool and Shell add none. A server fixture starts a draft with a message through `/bin/sh`
and a PTY, with a stand-in program as the Claude Code CLI. The message starts with
`-` and has single quotes, double quotes, `$HOME`, backticks, `$(id)`, and two lines.
The program gets `--` and the unchanged message as its two arguments. The fixture also
verifies these points:

- the startup command, and the confirmed entry of the sent messages inside the run
- the clear draft, and the title event
- the rejected start for a draft revision that is not the latest
- the mode of the message file, its removal after the terminal, and the removal of all
  message files at a server start

Server fixtures verify that a start with a message fails for Shell and for a tool that
keeps the message in the editor, and that the draft stays. A message with an escape
character, a delete character, or a C1 control character also fails before the launch
claim. A fixture saves a draft from a second view after the server accepted the start.
The stand-in program then gets the message of the start, the sent messages have it as
confirmed, and the latest draft is the draft of the second view. Another fixture
unlocks the pending draft and saves a newer draft before the write of the command
ends. That newest draft stays, and the session still has its title event. A store
fixture verifies that a save after the latest draft fails when the draft has a later
revision.

Web fixtures of the message editor verify a start. The button and the description of
the text name the start on a draft. The text is off from the click, and a draft of
another view during the save does not replace the message. The start passes the saved
revision of the message. A send from another view during the save stops the start. For
a tool that keeps the message, the start names no message, and the message stays. A
start that fails, with the form open again or with an error before its request, turns
the text on again and shows the status of the saved draft. A
fixture of the draft form verifies that the choice of a tool that is off applies, and
the default for a tool that Settings removed. Web fixtures verify the
field of the tool editor, that a custom tool has none, the saved value, and an edit of
the choice that keeps the latest values of the other fields.

A manual check on macOS passed messages of 64 KiB, 200 KiB, and 900 KiB through `sh`,
`zsh`, and `bash` to a stand-in program, as `program -- "$(cat 'FILE')"`. The messages
had quotes, backticks, `$`, `\`, tabs, line breaks, and non-ASCII text. Each message
arrived unchanged, as one argument.

A manual start of Codex 0.172.0 from a draft in a demo instance, in an interactive zsh,
passed the message `"hello, world"` in the startup command. No live start of Claude Code
or Antigravity with a message was run. Their prompt arguments come from the help text
of Claude Code 2.1.336 and Antigravity 1.5.24. fish was not available for a check.

A manual check of Antigravity 1.5.24 without a terminal verified its option. With
`--prompt-interactive --version`, it printed its version and ended. With
`--prompt-interactive=--version`, it reported that it took `--version` as the prompt,
and it refused that prompt.

Headless Chrome checks on a demo instance, at 1400 by 1000 pixels and at 390 by 800
pixels, verified the layout of a draft:

- The message editor of a draft had the same position and size before and after a
  start, 1068 by 77 pixels on the desktop. Its button read **Start session**, then
  **Send**. The description of the text named the start on the draft and the send after
  the start.
- The tool box and the workspace box were side by side above the editor on the desktop,
  and their borders and fields were at the same height. They were one column on the
  phone, without horizontal scroll of the page.
- An edit of the name field in the toolbar saved the title of the draft. Settings,
  opened from that draft, showed its **Settings** heading and no name field. The return
  from Settings showed the draft with its name again.
- A start of Claude Code with an escape character in the message failed before any
  process started. The form showed the error, the editor showed **Draft saved**, and
  its text was on.
- A sub-session draft showed **Workspace** and its two choices in the workspace box.
- A draft with the simulated agent, a Custom tool, started with its message still in
  the editor and not in the terminal. **Send** then delivered the message.
- The editor of the Claude Code tool in Settings saved **Keep in the message editor**
  and then the default again. The editor of a custom tool had no such field.

Web fixtures cover settings comparison, edits that preserve fields changed by another
view, and repeated add requests. View fixtures run the Settings view on a small fake DOM
and send each server reply at a chosen time. They cover a tool save, a port, a default,
and a custom title command that fail after **Done**, each with its toast and no entry
left. They cover a corrected port that saves after **Done** without a toast, and a
removal that asks again. They cover the status text with the names of the
entries that are not saved, and the check for a tool name that another tool has. They
cover that check after a revision conflict, and a removal that asks again after the
tool became the default tool. They cover a rejected default that the page discards, and
a default whose save runs during the discard. They
cover the range check of the Port field and a reset of that field during a save. They
verify that the page has a pane for each category, one tool table with its columns,
the tool editor with the tabs of **Add tool** and the manifest form, the Remove dialog,
and the session defaults before Tools. They verify that a new tool is a Custom tool
without model fields, that **＋ Add tool** waits while the editor dialog is open, that
Escape closes it, and that **Edit** opens it with the saved values and without the
tabs. Protocol fixtures verify that a server error reply is
marked apart from a transport failure.

- CLI fixtures run `bbflow tool` and `bbflow settings` against a temporary server. They
  verify that a repeated `tool add` updates the same tool, that removal of the default
  tool selects Shell, and that duplicate names stop `add` and `remove`. They verify that
  a tool named `shell` can be the default tool, and that only an empty value selects the
  built-in Shell.
- They verify the text of `tool list`, also for an empty list, and the error for
  `--default` after `NAME`. They verify that `--` before a name `--default` adds that
  tool, and that `settings get default-tool` fails when two tools have the name of the
  default tool.
- They verify that `settings set` prints the saved value, and that `settings get KEY`
  prints one value in the form that `set` accepts. They verify that the restart note
  prints only for a changed port, that only `true` and `false` are on and off values,
  and that the `title-tool` key names the `title-tool` command.
- They verify that server validation errors change nothing, and that a change applies
  again after a revision conflict.

Fixtures in `internal/plugin` and `internal/plugin/builtin` verify:

- Manifest decoding: manifests with sessions, titles, or both; and the rejection of a
  manifest with neither, of `usage` without `session`, of unknown fields, of trailing
  JSON, of reserved namespaces, of IDs over 93 bytes, of single quotes and backslashes in
  tokens, of a name with a space at the start or the end, and of a repeated effort.
- The `format` fields: the known formats, and the rejection of an unknown format, of a
  usage format in `models`, and of a format for a static list.
- Command building and quoting for `sh`, `bash`, `zsh`, and `fish`, including tokens
  with `~` or a leading `=`.
- The commands of the built-in plugins, unchanged from the earlier Go code, and the
  title commands of Codex, Claude Code, and Apple.
- That each built-in manifest file is valid as an external manifest with a namespaced
  ID.
- The parsers of each format with synthetic outputs: hidden Codex models, Antigravity
  efforts in model IDs, Codex errors and missing limits, Claude Code limit lines with a
  model, reset times in the next year and on December 31 seen on January 1, unknown
  lines, Antigravity groups without limits, and a failed Antigravity status.
- The runners of model and usage commands: the variables, the output of a format, the
  input that the Codex usage format keeps open, and a failed command that printed a
  valid output. A usage window without a number in `used` is an error, and an explicit
  `0` is valid.
- A model list with an `efforts` key for each model, also a model without efforts.
- A CLI path with `~` in a folder name.
- That the trust option of a managed worktree is only for the built-in Antigravity
  plugin.

Server fixtures verify:

- `plugin-list`, `plugin-check`, `plugin-add`, and `plugin-remove`: a new plugin tool
  that starts off, `--enable` that a title-only plugin rejects, an update without a
  restart, each saved setting that an update makes invalid, and the reset of each.
- An update that removes `session` from a plugin tool that is on or is the default
  tool, which needs the reset. The same update fails at once for the only tool that is
  on, because a reset cannot remove that tool.
- A plugin tool name that a collision shortens to 200 characters, and an update that
  fails because its startup command with the saved CLI path passes 1,000 bytes.
- `plugin-check` with the saved CLI path in its session and title commands.
- A saved manifest of about 128 KB, with `&` in its names and without its optional
  fields, such as the `efforts` of a model and the `args` of a permission. It encodes to
  the bytes of its file and passes `plugin-check` again.
- An update that makes the title command of the title tool too long with its saved
  model, which needs the reset. The reset gives a command that fits. With a long CLI
  path, the same kind of update fails, also with the reset.
- A title model that makes the title command pass 1,000 bytes, which fails in
  `tool-preview`, in a test, and in `title-tool-set`.
- The commands of plugins with `/bin/sh` while `$SHELL` names no program, the output
  limit of a command that prints more, and the check of 60 CLIs with long IDs and of a
  program named `-v`.
- The messages of a removal of a built-in plugin, of the title-only Apple plugin, and of
  an unknown ID.
- `tool-preview` for session and title commands, and its refusal of a title-only plugin.
- `settings-save` that keeps the installed manifests, and `status-watch` that sends
  `pluginsRevision` in its first message and after each change.
- Apple as a title-only built-in plugin, pinned to `/usr/bin/fm`, without a plugin tool.
- External plugins with titles only and with sessions and titles: the model choice, the
  shared CLI path, and the guard of `title-tool-set` against changes during the test.
- Start of a draft: the refusal of a missing plugin and of a choice that the plugin no
  longer has, and the options of the current manifest.
- Launch inputs: the manifest rules, the place of the flags in the command, a value
  that reaches a stand-in CLI through a real shell, and the values in the start event
  and in the terminal list. A start and a new terminal without a value or with an
  unsafe value fail on the server. A draft saves without a value, refuses an input of
  another plugin and an input for Shell, and keeps a value of an input that an update
  removed. The preview shows only the values that the form has.
- The built-in model lists and usage checks with fake CLIs: the run of the program, the
  input of Codex that stays open, and the message of a missing CLI.

CLI fixtures verify `bbflow plugin list`, with its capabilities column and `—` for
title-only plugins. They verify `add` with `--enable`, the hint that names the plugin
tool after a name collision, and an update that needs `--reset-invalid-defaults`. They
verify `remove` with the reset of automatic titles, and the messages of a built-in
plugin and of an unknown ID. They verify `validate` with `--test-commands`, also with a
format and with a CLI that fails after a valid output, and `bbflow title-tool
list|set|show` with an external title-only plugin. `title-tool set` with a model that
the server rejects prints no **Testing** line. A manifest of about 128 KB with 8,000
`&` characters passes `validate` and `add`. HTML escapes or a new encoding would make it
larger than 128 KiB.

Web fixtures verify:

- The controls that a plugin descriptor declares, the **PLUGIN** mark, and the
  namespaced ID. A saved model, effort, or permission mode that the plugin lost stays in
  the choices and shows its control. A saved Antigravity effort without a model, or for a
  model without efforts, shows after **CLI default**.
- `tool-preview` updates, the delay of a preview, and a late reply.
- `plugin-list` and `pluginsRevision`: one read for a revision, an older reply, a failed
  read, and one notification after the descriptors load. A settings reply after the reply
  of a newer revision is dropped.
- The draft form: a missing or title-only plugin that blocks Start, the reason of a
  failed start that a preview keeps, and the same choices for the preview and the save.
  A saved permission mode that the plugin lost shows, stays in a save of another field,
  and keeps Start off until the user selects **CLI default**. A field for each launch
  input keeps Start off until it has a value, and the save and the preview send the
  value without the spaces at its ends.
- The **Continue in new terminal** dialog and the title panel, which show the error of a
  preview.
- Settings: the categories and **Manage prompts**, the groups and marks of the tool
  table, **Set default** and **Use for titles**, and the title panel with its note,
  **Save and test** for each tool, also for Custom with a saved command, and **Cancel**.
  A new selection of the saved Custom shows it again, with nothing to save.
- The title tool list, which names external plugins with their ID and a missing CLI.
- The manifest editor: the wait for a pause in the typing, the JSON error, the preview
  from `plugin-check`, **Install plugin** with **Turn on for new sessions** and the
  descriptors of the new plugin before the saved settings show, **Update plugin** that
  waits for **Reset invalid defaults**, a new reason that clears the selection, and the
  Remove dialog with the default tool and the title tool that change.

Controlled live CLI checks on macOS 27 verified:

- `bbflow title-tool set apple` against the installed on-device `/usr/bin/fm` (producing
  a title from the sample message), and absence of Apple from `bbflow tool list`.
- `bbflow plugin validate --test-commands` and live `plugin add`, `plugin add --enable`,
  `plugin list`, `tool list`, `title-tool list|set|show`, and `plugin remove` against a
  temporary server with a session external manifest (`community/code-puppy` calling
  `code-puppy` 0.0.969 via `"$BBFLOW_PROGRAM" --setup model list --json | jq ...`) and a
  title-only external manifest.
- Auto-detection of built-in `codex` (0.174.0), `claude` (2.1.337), `agy` (1.5.25), and
  title-only `apple` (`/usr/bin/fm`) at first server start. No interactive session was
  started against a remote provider model.

A headless Chrome check of the demo instance verified Settings at 1440 × 1000 and
390 × 844 pixels: the categories, the two cards of **Sessions**, the groups and marks of
the tool table, and **Set default** under the pointer. At 390 pixels, the tool table
scrolled in its box, the page stayed 390 pixels wide, and **Add tool** was centered.
Through the manifest editor, it installed a session+title manifest, with the preview
from `plugin-check`, and removed it. **Use for titles** selected Claude and started no
test, and **Cancel** showed Apple again. The editor of an external plugin tool opened
its manifest with **Update plugin**.

A headless Chrome check of a demo instance opened **Continue in new terminal** with an
external plugin tool whose command was `/bin/echo first`. While the dialog stayed open,
`bbflow plugin add` changed the command to `/bin/echo second`, and the dialog showed the
new command with the same tool. After `bbflow plugin remove`, the dialog selected the
default tool, and the menu no longer had the plugin tool.

Browser checks with a temporary instance verified settings, project drafts, saved
preparations after refresh, and startup in a timestamped worktree. They verified
preservation of the message draft and worktree after stop. No browser errors were
reported.

Appearance fixtures verify the System default, successful Dark saves, and rejection of
an invalid value. The migration tests preserve other settings and verify rollback and
concurrent opens. A Chrome check with a synthetic Shell session verified Light, Dark,
and System, saved appearance on reload, terminal replay, dialogs, and both diff layouts.

A headless Chrome 158 check of the field focus used the demo instance. It used the dark
and light appearances, and emulated forced colors:

- A click in **Starting branch or commit** of a draft and of Settings, **New branch**,
  the name of a draft, and the sidebar search field gave the field a border in the
  accent color and no outline. The name of the draft kept that border while the pointer
  was over it.
- In Settings, the focused fields of **Add tool**, including **Manifest**, and the
  **CLI path** of a plugin tool had the same border.
- The tool menu of a draft had the same border after Shift+Tab, and no outline.
- **Use worktree** kept its focus outline. The message editor kept the accent border on
  its card, and its text had no outline.
- With forced colors, each field had a highlight border with a highlight outline next
  to it.
- The browser console had no errors.

A browser check with the demo instance verified that tool fields do not save on blur.
**Add tool** and **Save** saved the requested changes. **Cancel** discarded an edit.
A rejected command stayed in the editor, and a session default saved during the edit.
After a reload, the tool and the default showed their saved values. A move changed the
tool order. A new terminal started the Demo agent. The handoff prompt went into the
message editor, and **Send** delivered it to the simulated agent.

A later browser check with the demo instance verified the saves in Settings:

- The status bar stayed at the top of the page while the page scrolled.
- A second tool with the name Codex did not save, and the status showed
  **Not saved: New tool**.
- **Remove** opened the dialog. For the default tool, the dialog named Shell as the
  next default tool. **Remove tool** removed a tool, and focus went to **Edit** on the
  nearest row.
- Port 80 showed the range message of the page. Escape restored the saved port.
- **Done** with the port text 99 showed the toast that the port did not save.
- **Done** with a name in the new tool editor and an open Custom field discarded both.
- **Test** did not show for None or for a Custom that is not saved.
- With the CLI as a second client, a tool name that the CLI added stopped the add in
  an open page. A removal asked again after the CLI made the tool the default tool.
- A starting branch of 270 UTF-8 bytes, which the server rejects, went away on Escape.
  **Done** discarded it with a toast, and a later appearance save passed.
- A click on **Done** with port 6000 in the field gave one toast.
- A custom title command that failed after **Done** gave a toast. The hidden page then
  had no entry, and the browser did not warn at a close of the tab.

### Checks of usage limits

- Usage fixtures parse synthetic outputs in the formats of Codex 0.172.0, Claude Code
  2.1.332, and agy 1.5.17. They verify the windows, the plan, and the reset times. They
  also verify a reset in the next year, a reset on December 31 seen on January 1, a
  reset without a date, the order of the Antigravity windows, and an Antigravity group
  without limits.
- Usage fixtures verify the errors: a JSON-RPC error, missing rate limits, an
  unanswered request, an unknown `Current ` line, an unknown reset time, an output
  without limits, a failed Antigravity status, and an external plugin usage report with
  `used` outside `0..100` (rejected rather than clamped).
- Server fixtures with scripts in place of the CLIs verify the cache: reuse within 1
  minute, a new check after a refresh or after 1 minute, one check for requests that
  wait together, and a new check after a change of the CLI path. They verify that a
  failed check keeps the last report with the error, and that a canceled check saves
  nothing. They verify the rejection of a tool that is off and of a type without a
  check.
- A server fixture with a script that acts like `codex app-server` verifies that
  standard input stays open until the answer. The same script gives no answer when its
  input closes at once. Other fixtures verify the time limit, a command that ends without
  an answer, a missing CLI, a command that runs after its answer, a command that fails
  after its answer, a reply line that arrives in parts, and a canceled request that
  starts no command.
- Web fixtures verify the tools of the dialog, the part that is left, the levels, the
  names of the limits, and the reset texts. An open dialog takes the tools of a plugin
  change, checks them again, and drops the replies of earlier requests.
- A live check ran the commands of the built-in manifests with the real Codex 0.174.0,
  Claude Code 2.1.337, and agy 1.5.25, through `bbflow plugin validate
  --test-commands` on copies with namespaced IDs. Each usage check returned the limits
  of the account, and each list command returned its models.
- A browser check of a demo instance opened **Usage** with the real Codex and Claude
  Code CLIs. It verified the centered dialog in the dark and light appearances,
  **Checking…** before each answer, **Check now**, an error for a missing Antigravity
  CLI path, and the phone layout without a side scroll. It also verified the bottom row
  on one line at the default sidebar width of a 1200-pixel window, and **Usage** and
  **Settings** together on a second line in a 900-pixel window.
- A browser check of a demo instance verified that **Usage** is hidden at load without
  a tool that has a check, and shown with one. In Settings, a switch of Codex showed and
  hid **Usage** without a reload. A tab that loaded before a change in another client
  hid **Usage** when its dialog opened. The close of that dialog moved the focus to
  **Settings**. With a tool on, a close with **Close** or Escape after a mouse click or
  Enter on **Usage** moved the focus to **Usage**. Without **Usage**, the bottom row was on one line in a 900-pixel
  window.
- A browser check of a demo instance delayed the reply of the read of the Usage dialog
  by 2 seconds. A switch of Codex to off saved while the read waited. The late reply,
  with the older revision and Codex on, did not show **Usage**, also after Settings
  opened again. Without the revision check, the same steps showed **Usage**.
- A browser check opened the Usage dialog, then hid the sidebar with ⌘B, or narrowed
  the window of Settings to 600 pixels. The close of the dialog moved the focus to the
  sidebar button of the toolbar.
- A Settings fixture verifies that the sidebar gets the saved tools at the open of
  Settings and the tools of the reply after a tool switch.
- A second browser check used a temporary server and a script in place of Claude Code,
  at a CLI path of 226 characters. After one good check, **Check now** failed. The
  warning with the long error wrapped in the dialog, without a side scroll.

### Checks of the session status and toolbar

- Session status fixtures use fixed times and a real PTY.
- Time fixtures cover the start of a terminal, background output, the idle delay, a
  burst that ends with an older change, and the echo window.
- A server fixture covers `draft`, worktree creation, a launch without a process, a
  starting terminal, recent and old output, each stored end status, and a new terminal
  in an ended session.
- A PTY fixture starts an application that writes on a trigger file. It checks `running`
  and `idle` in the list and on the stream, that typed input keeps `idle`, that a later
  view gets the current status, and `ended` after stop.
- A status watch in the same fixture gets each change and then loses the session after
  stop.
- A second PTY fixture sends an unchanged size and then triggers output. It checks that
  the application got no size change and that the session shows `running`.
- Screen fixtures check which output changes what a view shows. New characters, a
  style, a color, an underline style, new history rows, an erase of the history, a
  notice, the removal of the notice, a switch of the screen buffer, and a reset are
  changes. A frame that only puts the cursor back, a cursor move, a title, a bell, input
  modes, a query, text that the same output erases, a color in another SGR form for a
  row or for one cell of a row, protected cells, and an erase of an empty history are
  not changes. The comparison of
  an unchanged screen makes no allocation.
- Mark fixtures check the comparison with the screen before a burst. A cursor move, a
  bell, a notice and its erase, a color that is changed back, and a menu on the
  alternate screen that closes leave the screen as it was. A notice, a color, a new
  row in history, and a size change do not. A mark and a comparison of an unchanged
  screen make no allocation.
- A server fixture checks that output without a change keeps `idle` and is quiet. It
  also checks that the reply to a focus report and the echo of typed input are quiet.
- A server fixture uses the frames of the update notice of Claude Code 2.1.332. The
  notice and its erase keep `idle`, and they become quiet 1 second after the erase. A
  notice that stays and a blink for 1 second show `running`. Two changes 900 milliseconds apart show `running`
  1 second after the first change. Each of these three shows `running` until 10 seconds
  after its latest change, and `idle` from then. An echo after an erased notice ends the burst as
  quiet. An echo during a change ends the burst as activity, and the echo stays quiet.
  The end of the terminal ends a burst at once.
- A server fixture sends an input that the application does not echo. The input ends
  the burst of a notice that still shows, and the notice counts. An input after a
  notice and its erase ends the burst as quiet.
- A server fixture fails the write of one quiet flag at the end of a burst. The next
  output writes the flag.
- A third PTY fixture starts an application that turns focus reports on. It writes a
  frame without a change ten times each second. The session becomes `idle`. The frames
  and a focus report of a view are quiet and do not change the list order. List reads
  without a pause for 3 seconds never put the session first. Output that changes the
  screen then shows `running`, and the session keeps its place in the list.
- A fourth PTY fixture shows a notice in the footer and erases it 200 milliseconds
  later. The session stays `idle`, both frames are quiet, and list reads never put the
  session first.
- A server fixture checks that only input that the server accepts as a report reaches
  the runtime as a report.
- A server fixture checks the same rule and a changed size with fixed state.
- A PTY fixture with three shells checks that a view that did not stop a terminal gets
  `stopped` with code 129, and `exited` with code 3. It also checks that each `exit`
  message carries the ID of its run.
- Web fixtures cover the status text, the continue rule, the terminal rule for **Stop
  session**, the priority of a pushed status, the status line of a list entry, the end
  reason and its run, and the reconnection of a watch stream.

The next three live checks used the earlier idle delay of 3 seconds.

A live check used a temporary instance and a Shell session in the browser UI. A shell
loop that wrote a line each half second showed `running` from 0.6 seconds after Send
until 3 seconds after its last line. Claude Code 2.1.312 at its folder trust question
and Codex CLI 0.160.0 at its background server question both showed `idle` for 14
seconds. Stop session showed **Ended · stopped**. The check sent no prompt to a model,
so `running` during agent work is not verified.

A second live check used a temporary instance and two browser tabs. A shell loop wrote
one line each 7 seconds in a session that no tab showed. Its sidebar dot showed
`running` for 3.0 seconds after each line, in three cycles. One tab then stopped the
session, and both tabs showed **Ended · stopped**. Stop session during worktree
creation has fixture coverage only.

A third live check used a temporary instance and the same shell loop. The keyboard
focus was on the sidebar button of a session that the tab did not show. In 30 seconds,
nine pushed status changes updated the dot without new buttons. Six list refreshes
replaced the buttons, and the focus stayed on the button of that session.

In the same check, one tab showed **Ended · exit 3** for the first terminal. A second
tab continued the session and stopped the new terminal. Both tabs then showed
**Ended · stopped**.

- A browser check of the session toolbar used a temporary instance, a fixture
  repository, and a Shell session. It checked the draft, running, and ended states, the
  tooltips, the pressed pane icon, and the **More actions** menu with its keys. It also
  checked a 700-pixel window and an empty browser console.
- A later check verified that Tab and Shift+Tab from each menu item close the menu and
  move the focus out of it. It also verified that the Rename dialog returns the focus to
  the menu button.
- A review check with a temporary Shell session verified that **Reconnect** restored the
  live view after a connection loss.
- No real agent CLI was used.

- A web fixture covers the send shortcut of the message editor.
- A live check of the simplified layout used a demo instance and headless Chrome.
- A live view had no hint and no row above the terminal. Its subtitle line showed the
  tool.
- A Shell session that continued with the demo agent showed **Shell** for terminal 1 and
  the demo agent for terminal 2.
- Command-Enter sent the saved draft, and the terminal printed the reply of the demo
  agent.
- An earlier terminal showed the selector, the hint, and **Back to live terminal**.
- An ended session showed **Continue in new terminal** in the toolbar.
- The home page, a draft, Settings, and two dialogs also showed correctly.
- With the Files pane open in a window 1,152 pixels wide, the action row of the message
  editor wrapped, and **Send** stayed inside the editor.
- A dropped `session-terminals` request left the subtitle line without a tool.
- During a continue with another tool, a delayed list left the line without a tool until
  the new list arrived. Then the line showed the new tool.
- After Command-Enter, the keyboard focus was in the editor again. The check did not use
  a pointer, so tooltip display on hover is not verified.

- A browser check of **Stop session** in the More actions menu used a demo instance.
- At a width of 1,280 pixels, the toolbar of a live session had no **Stop session**.
  The menu had **Stop session** as its last item, and the focus went to the first item
  when the menu opened.
- **Stop session** in the menu ended the session with **Ended · stopped**. The focus
  went back to the menu button. **Continue in new terminal** then showed in the
  toolbar, and the menu no longer had **Stop session**.
- A view of an earlier terminal had no **Stop session** in the menu.
- At a width of 375 pixels, the menu of a live session had **Stop session** last. The
  menu of an ended session had **Continue in new terminal** first.
- The browser console had no errors. The check used a desktop browser with a mouse.
- A web fixture checks the visibility rules of **Copy workspace path** across draft,
  creating, running, idle, ended, removed worktree, and empty workspace states.
- A headless Chrome check with a demo instance verified the aligned sidebar and toolbar
  menus and the subtitle line. A draft had no subtitle line and listed **Unpin**,
  **New sub-session**, and **Archive** with no line. A live worktree session showed
  `Demo agent · ⑂ demo/refactor-orbit`. Its toolbar menu listed **Fit to this view**,
  **Rename**, **Unpin**, **New sub-session**, **Fork session**, **Copy session ID**,
  **Copy workspace path**, a line, and **Stop session**. **Copy workspace path** copied
  the worktree path and showed **Workspace path copied**. An ended session showed
  `Demo agent` and had no line in its menu. In a 520-pixel-tall window, **Copy session
  ID** in the row menu of the last row copied the ID of that session without switching
  views. The ⋯ button stayed visible and opened **Session ID copied** upward. The
  browser console had no errors.

### Checks of session titles

- Title fixtures verify the separate user and derived titles, search on both, and the
  title tool values.
- A failed settings update in migration 10 rolls back the new column and keeps format 9.
- Synthetic title commands verify standard input, path masking, the temporary folder,
  the marker rule, failures, cancel, and a missing CLI.
- Send fixtures verify that only the input receipt of the first send with text runs the
  command, with the text of that send.
- An autosave, a send without a receipt, a receipt for another revision or for other
  bytes, an emptied draft after a failed send, and later sends do not run it.
- A session without a derived title, as after an upgrade, starts no request after the
  user clears its title.
- Byte fixtures reject text inside another submission, text only in an attachment path,
  a missing attachment, and a missing final Enter. They accept valid sends with
  attachments and with several lines.
- A fixture turns titles on between two accepted sends, and the second send runs no
  request.
- A fixture reopens the archive after a request with a lost receipt, and a second send
  then runs no second request.
- Live checks used Claude Code 2.1.312 and Codex CLI 0.160.0 with synthetic messages.
- A message that named a local canary file did not give its content to the hardened
  Claude and Codex commands.
- Fixtures verify that terminal escape sequences do not stay in a title or an error.
  They also verify that a marker which only escape sequences break does not reach the
  request, so an echoed request gives no title.

- Title tool change fixtures verify that a tool saves only after it passes a test with
  the sample message.
- A failed test, a canceled test, and an unknown tool save nothing and keep the
  revision.
- None saves without a run of the command.
- A built-in tool with a command is rejected.
- Custom saves its command with the choice, keeps it across a change to another tool,
  and needs its command in each test and change.
- A first send then runs the saved custom command.
- Custom without a command, with a second line, or with more than 1,000 bytes is
  rejected.
- A settings save keeps the saved title tool and custom command, and a save from before
  a title tool change fails.
- Migration fixtures upgrade a frozen format 14 archive with a saved port and title
  tool.
- The upgrade keeps them and adds an empty custom command.
- A blocked settings update rolls back migration 15.
- Server fixtures hold a test open while another change saves.
- A passed test then saves nothing, a failed test names the tool that is saved now, and
  a change of another setting does not block the save.
- Store fixtures reject a change from an earlier title choice and an empty title tool.

- A CLI test runs a real test server with synthetic Claude, Codex, and custom CLIs
  on its PATH. It verifies `bbflow title-tool list`, `show`, `set`, and `test`: the
  exact commands, the configured and not configured messages, exit status 1, argument
  errors, and unchanged settings after each failure.
- Web fixtures verify the title control states and the 100-second wait of
  `title-tool-set`. They also verify that a late reply of an earlier settings save, or a
  late settings read after a conflict, does not undo a title tool change. They verify
  that **Test** waits for an edit of the custom command to save.
- A browser check of a demo instance used synthetic title CLIs on the
  PATH of the server, before the Custom choice.
- A selection of Codex showed the test state, then the list showed None again with the
  error.
- A selection of a passing tool saved it with its title.
- A later appearance save from the CLI and from the page kept the saved title tool.
- No real agent CLI or model was used in these checks.

- A later browser check of a new instance tried Custom.
- A selection of Custom without a saved command showed the empty field and **Changes not
  saved**.
- A failing command showed the spinner, then the not configured error, with the command
  kept in the field.
- A passing command saved and showed its title.
- Apple then passed its test with `fm`.
- A change to None kept the custom command, and a new selection of Custom tested it at
  once.
- A restart of a demo instance with the new build upgraded format 14 to 15. It kept the
  settings revision, the selected title tool, and the port.

- Live checks of the Apple command used `fm` of macOS 27.0.1 with the FM1 terms, version
  1.0. Before the terms were accepted, `fm` ended with exit status 69 and a colored
  notice on standard error. After acceptance, 11 synthetic messages each gave a marker
  line and a title in 0.2 to 0.8 seconds.
- The messages were in English, Chinese, Japanese, and German. They included paths,
  process and SQL injection words, and a 3,480-byte message that the server cut at 2,000
  bytes. No message triggered the guardrails.
- Three runs of one message gave the same title.
- A message that told the model to reply with a fixed title got that title, so the first
  message can choose its own title.
- In a demo instance, **Test** passed, and a first send in a new session set the derived
  title and recorded the `title` event. With the full path, the command also ran with
  only `/bin` on the PATH. There, the bare name `fm` ended with exit status 127.

### Checks of the message editor

A Chrome check with a temporary shell verified the preservation of the editor text
across a project draft change. Reloading a stopped session restored its draft. Touch
devices and real agent CLIs were not used for this check. The temporary shell and
server were stopped.

Web fixtures check the extra height of the editor that the session terminal holds: the
lines of the text after the first line, the attached files with the space above them,
and the height of the action row above the height of **＋** and **Send**. A hidden
editor has no extra height.

Headless Chrome checks of the editor size used a demo instance. The page counted the
`resize` messages that it sent, and `terminal_events` gave the `resize` events of the
archive:

- At 1440 by 900 pixels, the empty editor had 77 pixels, with 21 pixels of text. Six
  typed lines in the session of the Detail agent made the editor 182 pixels high, and
  the terminal area 105 pixels lower. The terminal kept 30 rows. Its area showed the
  part with the cursor row. The page sent no `resize`, and the archive recorded none.
- With those six lines, **Earlier message** showed the row of the message at the top
  of the area, with its highlight. **Latest output** showed the cursor row again.
- In that width, Search history takes the place of the session. With six lines in the
  editor, a click on a result showed the session with the row of the result at the top
  of the area, with its highlight. The row stayed after the area got its height.
- The Demo agent does not turn on bracketed paste, so a multiline Send showed its
  error. A message of one line that took two lines of the editor was sent. The editor
  then had 77 pixels again, and the terminal kept 30 rows with no `resize`.
- A file dropped on the editor made it 111 pixels high, and its removal made it 77
  pixels high again. The terminal kept its rows, and the page sent no `resize`, at
  device scale factors of 1, 1.1, 1.25, 1.5, 1.75, and 2.
- At 1100 × 902 pixels, the error of a multiline Send had two lines, and the action
  row grew from 31 to 33 pixels. The terminal kept its rows, and the page sent no
  `resize`, at device scale factors of 1, 1.25, and 2.
- A second connection saved the draft with `pending: true`, as a send from another
  view does. The page showed **I checked the terminal · edit draft**, and the action
  row grew from 31 to 33 pixels. A click on the button made it 31 pixels again. The
  terminal kept its rows, and the page sent no `resize`, at 1100 × 902 pixels with
  device scale factors of 1, 1.25, and 2, and at 1440 × 900 pixels.
- A session that opened with four lines in its draft had 30 rows, as with an empty
  editor.
- In a session area of 456 pixels, 14 typed lines gave an editor of 182 pixels. That is
  40% of the area. The text showed six lines and scrolled.
- In the session of the Busy agent, four lines kept 30 rows during continuous output,
  and the area followed the cursor row.
- At 512 by 320 pixels with a device scale factor of 2.5, as at 250% zoom of a window
  of 1280 by 800 pixels, **＋**, the text, and **Send** were reachable.
- On an emulated phone of 393 by 852 pixels, the editor was hidden until **✎** opened
  the pop-up. The pop-up filled the session view, and the terminal kept 32 rows.
- The browser console had no errors. No check used a real agent CLI, so the checks do
  not show how Claude Code draws a lower view.

A headless Chrome check of the focus indicators used a demo instance, with and without
emulated forced colors. A click in the editor text gave the border of the editor the
accent color, or the highlight color with forced colors. The text had no other outline.
The browser console had no errors.

A browser check of live draft sync used a temporary instance and two tabs on one draft.
Text typed in either tab appeared in the other tab within two seconds, with no reload.
After a synthetic zsh session started, Send from one tab ran the message. The editor in
the other tab cleared at the same time. The archive held four draft revisions: two
edits, the pending send, and the cleared draft. No browser errors were reported.

A headless Chrome check of the [editor during an action](#editor-during-an-action) used
a demo instance. A `post-checkout` hook with a wait of 6 seconds made the worktree
creation slow. The check started the sub-session draft **Review the refactor** and
sampled the editor each 2 ms:

- The text stayed on and kept its saved message from the click on **Start session**
  until the terminal attached, 6.3 seconds later. Before the change, the editor was
  empty and off for this time.
- Text typed 1.5 seconds after the click went into the editor and saved as a draft.
  **Send** stayed off until the terminal attached.
- The focus stayed in the editor when the terminal attached. Text typed after that
  also went into the editor. A reload showed the same draft.
- **Continue in new terminal** in the ended session **Add orbit period endpoint** kept
  the text of the editor on, with its draft, until the new terminal attached.
- A switch to another live session loaded the draft of that session. The text was off
  for 74 ms.
- Real agent CLIs, a touch device, and **Reconnect** were not used for this check.

Fixtures check the [Add to message menu](#add-to-message-menu) and the
[saved prompts](#saved-prompts):

- Go fixtures check the prompt rules of a settings save. They cover the order, the
  trimmed names, names that differ only in letter case, the limits, and control
  characters. A format 19 archive upgrades to an empty prompt list with the same
  settings revision.
- Go fixtures check the group rules of a settings save: the order, the trimmed names,
  the IDs, names that differ only in letter case, the limit of 50 groups, and a prompt
  in a group that does not exist. A rename keeps the prompts of the group. A format 22
  archive upgrades to an empty group list, and each prompt gets the top level, with the
  same order and settings revision.
- Web fixtures check the insert at the cursor and in place of a selection, with and
  without the browser insert command. No text goes in while a send is pending.
- Web fixtures check the [editor during an action](#editor-during-an-action). The text
  stays on, a typed edit and a prompt save as a draft, **Send** and **Attach files…**
  are off, and a pasted file gives the note. They also check that the editor holds the
  draft of its session only while its draft watch is connected.
- Web fixtures delay the first save of a send. The text is off and no prompt goes in
  until the send ends, and the message has only the text from before the send. After a
  first save that failed, the text is on again with its draft.
- A web fixture delays the save of an attachment reference. The remove button of the
  new file is off until the action of the upload ends.
- Web fixtures check that the menu shows the prompts of the latest read, the items that
  are off with their note, and a failed read.
- Web fixtures check the groups of the menu: the prompts without a group first, a group
  without prompts hidden, the back item with the name of the group, the flyout with room, the group in place of the items without
  room, and the keys Right, Left, Up, Down, and Escape. They also check that a pointer on
  **Manage prompts…** closes the flyout, that a pointer in the flyout keeps it open, and
  that a pointer that leaves the menu or a close of the menu cancels a waiting open.
- Web fixtures check the Prompts card: the editor, a revision conflict during an edit,
  moves, removals, and the toast after **Done**.
- Web fixtures check the groups of the Prompts card: a new group, **＋ Add prompt** of a
  group, **New group…** in the editor, a move to another group, a move inside a group,
  a rename, and both choices of a group removal. A focus on the destination list
  selects the move. The model fixtures check that a retry
  after a lost reply adds a group once, and that a removal keeps a prompt that another
  view added to the group.

A check with headless Chrome 158 and the demo instance used the dark appearance at
1200 x 836 and the light appearance at 390 x 844:

- **＋** opened the menu above the button, outside the clip of the editor. The menu
  listed **Attach files…**, **Handoff prompt…**, the three demo prompts, and
  **Manage prompts…**. The menu fit the phone width.
- A prompt went in at the cursor after typed text, and in place of a selected word.
  Undo removed it, and the draft saved. The handoff prompt went in at the start of a
  draft, and the draft kept its text.
- **Manage prompts…** opened Settings with the Prompts card below the bar of
  Settings, and the page did not move. A name that differed only in letter case did not
  save. A new prompt saved at the end of the list. **↑** moved it and kept the focus.
  **Remove** asked first. The menu of another session then showed the new order.
- Escape closed the menu and returned the focus to **＋**. No browser errors were
  reported.

A check of the groups with headless Chrome 158 and the demo instance used the dark
appearance at 1200 x 836 and the light appearance at 390 x 844:

- At 1200 px, **＋** opened the menu with the focus on **Attach files…**. The menu
  listed **Summarize the branch**, then **Reviews**, **Checks**, and **Docs**.
- A mouse pointer that rested on **Reviews** opened its flyout 3 px at the right of the
  menu, inside the height of the menu, with **Review PR** and **Review for security**.
- At 390 px, a tap on **Reviews** replaced the items with **‹ Reviews** and the prompts
  of the group, and **Review PR** had the focus. The menu fit the width. Escape
  returned to the items of the menu.
- The Prompts card showed **Top level** and the three groups. At 390 px, the text of
  each prompt went below its name and buttons.
- **Remove** of **Checks** with **Remove its 2 prompts** showed the names and
  **Remove group** in the danger style. No browser errors were reported.

A later check with headless Chrome 158 and the demo instance found these results:

- A pointer that passed over **Reviews** and left the menu within 20 ms opened no
  flyout. A pointer on **Manage prompts…** closed an open flyout.
- Right on **Reviews** moved the focus to its first prompt in the flyout. Escape
  returned the focus to **Reviews**, and a second Escape closed the menu.
- In the removal dialog of **Checks**, a click on the destination list after **Remove
  its 2 prompts** selected the move. The list is not inside a `label`. No browser
  errors were reported.

A second check with headless Chrome 158 and the demo instance used a second connection
as another view:

- **Insert in message** replaced a selected word with the handoff prompt. The editor
  had the focus, and Undo restored the word.
- With the menu open, a pending draft from the other view turned off **Attach files…**
  and the four saved prompts, and the note told why. The menu stayed open. The release
  of the lock turned the items on again and hid the note.
- The lock turned off **Attach files…** while it had the focus. The focus moved to
  **Manage prompts…**, and Escape then closed the menu.
- With the lock, Down moved from **Handoff prompt…** to **Manage prompts…**, and Up
  moved back.

These checks did not use Safari or a real agent CLI. The pending drafts came from the
other connection. No send in these checks lost its receipt.

### Checks of sent messages in the terminal

- Fixtures in `web/message-marks.test.mjs` cover the search of the terminal rows: a
  prompt before a message, the prompt characters of Claude Code and Codex CLI, wrapped
  and indented text, several lines, a frame character, a later quote, a message that
  the rows do not show, short messages, a shortened message, a long shell prompt, and
  attached file paths.
- The same fixtures cover the message that the view reads, the steps to the earlier and
  the later message, the step keys, the terminal of a message, and the time label. They
  also cover the terminal of a message among several terminals, also with a terminal
  that is still starting.
- The same fixtures cover the pages of the sent messages: the read past the messages
  of a later terminal, the end of the read before the start of the terminal, the limit
  of 200 messages after a reload, and the limit of 1,000 read messages.
- The fixtures also cover an earlier copy of a message after the application draws its
  output again, a message that starts at the first character of the terminal text, and
  a newest page that does not reach the read messages.
- `web/message-nav.test.mjs` uses a real xterm.js terminal without a page. A step uses
  the new row of a message after the scrollback drops rows. **Earlier message** turns
  on when the view moves from the first message into its response. An earlier terminal
  gets its message when a later terminal fills the newest page. A jump target near the
  end does not return after the view scrolls away and back. A reload reports a change
  only when the newest sent messages differ. A view that leaves its session hides the
  bar, stops its search, and reads nothing more.
- In the same file, a jump to another terminal waits for the first frame of that
  terminal, then puts the row of the message at the top. It ends without a jump when the
  terminal does not show the message. A change of the terminal and a step cancel it.
  A failed read of the newest page or of an older page ends it with an error. A jump
  after a failed read reads the newest page again, and a later read does not complete
  a jump that ended.
- `web/terminal-picker.test.mjs` covers a view that names the latest terminal by its
  run. It is a view of the latest terminal until a newer terminal starts.
- `web/message-jump.test.mjs` uses a fake page with replies that the test releases.
  A jump reads the list again, then opens the run of the message, also for the latest
  terminal. An older click stops when a newer click opened its terminal first, or when
  another open came during its list read. A newer click during the open of an older
  click waits for that open, and only the newer click scrolls. A move stops a click
  that did not open its terminal yet. A jump without a terminal list reports it and
  opens nothing. The fixtures also cover the error toasts, another action of the page,
  and a change of the session.
- `web/message-nav.test.mjs` reports a jump, a step, and **Latest output** as moves of
  the user, and a seek as no move. A real `MessageNav` and a `MessageJump`, wired as in
  the page, show that a jump in the shown terminal stops a pending jump to another
  terminal.
- In the same file, a real `MessageNav`, a `MessageJump`, and the click of the
  **Messages** view go through a failed read during a jump. The button of the message
  stays on, and a click reads the sent messages again and jumps. Other fixtures retry
  a failed older page, and a failed reload of the newest page after an earlier read.
- `web/sent-history.test.mjs` also covers the button after a failed read and the choice
  of a click: a jump in the shown terminal, an open of another terminal, or a new read.
- `web/sent-history.test.mjs` covers the **Show in terminal** button: the label for the
  shown terminal, the label and the tooltip for another terminal and for the live
  terminal, and an off button. It also covers the text of a terminal heading.
- `web/composer.test.mjs` covers the report of a send to the list: one report after a
  send with a receipt, one report after a lost receipt with the draft still pending,
  and no report for a message that the editor rejects. A newer draft from another view
  gives one report, from a connected watch and from a watch that connects again, also
  while this view has an edit that is not saved. A save that the server rejects gives
  one report.
- `web/workspace-pane.test.mjs` covers the **Messages** view: its panel, its switch
  button, and the close of the pane for a jump.
- A second browser check verified the order of the view switch and the toolbar icons,
  the label of the bar without the message text, and the editor without a **Sent
  messages** button.
- A browser check used the demo session **Tune the orbit solver** with the simulated
  Detail agent at 1500 x 900 pixels. The bar named message 8 of 8. **Earlier message**
  and **Later message** stepped between the messages, and each jump put the message row
  at the top. The second of two messages with the same text was found on its own row. A
  message of two terminal rows was found on its first row.
- In the same check, **Show in terminal** in the **Messages** view scrolled to its
  message, and the list marked the message that the view read. Command+Down and
  Ctrl+Shift+Up in the terminal stepped between messages. A new message from Send got
  the position 9 of 9, and the list showed it.
- The mark of a message row and the marks in the scroll bar showed in the dark and the
  light appearance. After a full frame, the marks showed again.
- At 375 x 812 pixels, the view switch showed **Messages**. **Show in terminal** closed
  the pane, showed the session, and scrolled to the message. The terminal did not take
  the keyboard focus.
- At 375 x 812 pixels, the demo session with two terminals showed the terminal selector
  on one row and the message bar on a second row, with no overlap. The terminal list
  opened below both rows.
- In the demo session with two terminals, the earlier terminal showed the one message
  that was sent in it. The latest terminal showed its two messages. The ended demo
  session showed its two messages.
- A browser check at 1500 x 900 pixels used the demo session **Refactor orbit in a
  worktree**. The **Messages** view showed a heading for each terminal and **Shown** on
  terminal 2. **Show in terminal 1** opened the earlier terminal, and the bar named
  message 1 of 1. Then **Show in terminal 2** opened the live terminal, and the bar
  named message 2 of 2. The list kept its messages and its position.
- A second check stopped the demo session **Tune the orbit solver** and continued it in
  terminal 2. From terminal 2, **Show in terminal 1** on the fifth message put its row
  at the top of the saved final screen. The bar named message 5 of 8. At 800 x 600
  pixels, the same kind of jump to the seventh message closed the pane first. It put
  the row at the top, and the bar named message 7 of 8.
- The terminal headings stayed at the top of the list in the dark and the light
  appearance.
- A two-tab check with a custom tool `exit`, whose terminal ends at once: tab A showed
  the saved screen of the latest terminal 4. Tab B continued the session with that tool
  in terminal 5. Tab A then showed `Terminal 4 of 5 · Demo agent · stopped` and **Back
  to latest terminal**. The terminal list kept terminal 4 as the current terminal, and
  a click on terminal 5 opened it. A second continue to terminal 6, with the list opened
  in tab A one second later, gave `Terminal 5 of 6` in the same way.
- A two-tab check used **Refactor orbit in a worktree**. Tab A showed terminal 1 with
  the **Messages** view open. Tab B stopped terminal 2 and continued in terminal 3. Tab
  A then showed `Terminal 1 of 3`, and its heading of terminal 2 showed `stopped`.
  **Show in terminal 2** opened the saved final screen of terminal 2, and the bar named
  message 2 of 2.
- In the same check, a message that tab B sent in terminal 3 appeared in tab A under a
  heading of terminal 3. **Show in terminal 3** joined the live terminal, without **Back
  to live terminal**, and Send turned on for typed text. Then tab B stopped terminal 3
  and continued in terminal 4. Tab A showed `Terminal 3 of 4 · Demo agent · stopped`,
  the hint of an earlier terminal, and **Back to live terminal**.
- The error toast for a message that the opened terminal does not show was not checked
  in a browser. The fixtures of `web/message-nav.test.mjs` cover the end of that jump.
- A timing run in Node.js searched 10,000 rows of 100 columns for 20 messages in about
  21 milliseconds: 12 milliseconds to read the rows and 10 milliseconds to search.
- Recordings of Claude Code 2.1.330 and Codex CLI 0.171.0 showed the characters `❯ `
  and `› ` before a sent message.
- A browser check with a real Claude Code 2.1.330 session in a demo instance sent one
  message from the editor. The bar showed `Message 1 of 1`, and **Earlier message** put
  the row of the message at the top. A second view with a different terminal width made
  Claude Code draw its output again and leave an earlier copy of the message. The
  search then took the earlier copy. The search now takes the last copy.
- A session with Codex CLI was not used for these checks, so the positions in its
  output are not verified in a browser.

### Checks of continuation and earlier terminals

- Continuation fixtures cover per-run replay, where an interrupted second run does not
  show the saved screen of the first run. They cover handoff folders with three
  terminals, newest-first order, tool names from start events and preparations, and
  exact messages grouped by terminal. They also cover Sent and Not confirmed states,
  fenced text, read-only files, and rebuilds without leftover staging folders.
- Request fixtures reject live terminals, old run IDs, running records, archived
  sessions, removed worktrees, missing workspaces, and unknown tools. They also reject
  an effort or a permission mode for Shell, a model for a Custom tool, an effort that is
  not one word, and a permission mode of another type.
- A rejected request writes no handoff folder.
- Request fixtures verify the command, the tool name, and the tool ID of a new terminal,
  also with the model, the effort, and the permission mode of a built-in tool.
- Store fixtures read the tool ID of a start event, also the empty ID of Shell. An older
  first run without a tool ID uses its preparation, and an older later run has no known
  ID.
- Web fixtures verify the tool that the dialog selects: the tool of the latest terminal,
  then the tool of the first terminal, then the default tool, then Shell. When Shell is
  off, the first tool takes its place.
- A startup command can contain literal `{prompt}` text.

A temporary server test starts a worktree session with a synthetic tool and sends one
editor message. It stops the session and continues it with the same tool. It verifies
the startup command, absence of automatic handoff input, the worktree path, the handoff
files, and the rejection of a second continue request. A request with a model for its
Custom tool fails before the server writes the handoff folder. After a server restart,
it continues with Shell. The README lists both earlier terminals, newest first. The
terminal list then gives the tool ID of each terminal, with the empty ID for Shell.

Earlier-terminal fixtures cover the terminal list with tools from start events and from
the preparation, a `starting` terminal without a run record, and the change to its run.
They cover a resume of an earlier run while a later run is live. That view gets the
saved screen of its own run and `history-end`, and the live run gets no new view. A run
of another session is rejected before any frame. Browser fixtures cover the selected
run, steps at both ends, labels, local times, and a reconnect that keeps an earlier run.

- A browser check with a temporary instance and `/bin/sh` made three Shell terminals in
  one session.
- The selector was hidden for one terminal.
- The list showed three terminals in start order.
- Terminal 1 and terminal 2 showed their own output with input and Send off.
- The sidebar did not count those views of the live session.
- **Back to live terminal** joined the third terminal, and Send then reached it.
- After a server restart, the button was **Back to latest terminal**, and Escape closed
  the list.
- **Continue in new terminal** then started a fourth terminal.
- No browser errors were reported.
- No real agent CLI was used.

`codex sandbox` from Codex CLI 0.160.0, with default settings, read the handoff
`README.md` from outside its working directory. In the same sandbox, `bbflow query`
failed with "connect: operation not permitted". These checks ran no model.

Earlier live checks verified that Codex CLI 0.160.0 and Claude Code 2.1.312 could read
the handoff files. See the [v0.0.5 release notes](releases/0.0.5.md#validation) for the
agent versions, permission modes, and results.

### Checks of session forks

- Store fixtures verify the rules of a fork draft: a source without a terminal, an
  archived source, and a missing source are rejected. The cutoff is the latest event of
  the archive, also an event of another session, and later events do not change it. A
  fork of a sub-session is a top-level session.
- A store fixture reads the sent drafts through a sequence. A later draft revision does
  not count, also not as the receipt of the last message. A read through sequence 0
  returns no draft.
- A server fixture forks a session with one ended terminal and one live terminal. Then
  the source gets more output, a receipt, a message, an exit, and a third terminal. The
  handoff folder of the fork has the two terminals, and the transcript of the live
  terminal ends at the fork. It has no later output, message, receipt, exit status, or
  terminal. The same holds after a second write of the folder.
- In the same fixture, the source gets a new title after the fork, and the README of
  the fork does not have it. The message at the fork is newer than the last event of
  the live terminal. The first write of the folder puts it under that terminal, and the
  later write gives the same messages file.
- A server fixture forks a session with a live terminal. The terminal then exits, with
  no other later event. The README of the fork shows the terminal as **live at the
  fork**, without the exit status. A store fixture verifies that the save of a run adds
  one `run` event with a copy of the row.
- A server fixture forks a session whose first terminal has a row but no event. The
  cutoff is 0. After the source records output and a message, the folder of the fork
  has no inherited terminal and no inherited message.
- The same fixture forks the fork. The folder of the second fork lists the first fork,
  then the first source. Each ends at the cutoff of its own fork. The handoff folder of
  the source has no inherited history.
- A server fixture with a Git repository starts a fork in the source workspace and in a
  new worktree from the branch of the source. Each start writes the folder with its
  launch workspace and records the folder in the launch. A start in a source workspace
  that is gone fails, keeps the draft, and writes no folder. A session without a project
  is rejected.
- The same fixture blocks the handoff path with a regular file. A start in the source
  workspace then fails and keeps the draft with its cutoff, and a second start works
  after the file is gone. A start in a new worktree fails as an interrupted launch with
  its worktree record.
- The fixtures verify that the prompt is available in the draft of a fork before the
  folder exists, and that it names the source, the fork, and the README path.
- A web fixture opens the draft of a fork. The form shows **Source workspace** with the
  workspace of the source, in place of the worktree checkbox. Another web fixture
  verifies that **Fork session** shows for a session with a live terminal and for an
  ended session with a run. It does not show for a draft, a session that creates its
  worktree, or an ended session without a run.
- A check with headless Chrome used a demo instance at a width of 1,280 pixels, with
  the Demo agent. The row menu of an ended session had **Fork session**, and the menu
  of a draft did not. The action opened the draft **Fork of Add orbit period endpoint**
  with **Source workspace** and **New worktree**. **Handoff prompt…** put the prompt
  in the message of the draft. No folder existed before the start. The start in the source
  workspace wrote the folder with the terminal and the messages of the source. The
  message stayed in the editor, because the Demo agent is a Custom tool, and Send
  submitted it.
- The same check then forked that live fork into a new worktree. The folder listed both
  inherited sessions. The terminal of the first fork showed as **live at the fork**,
  and the README said that the second fork works in another folder.
- The demo instance had format 28 before these checks. The restart with the new build
  upgraded it to format 29 and kept its sessions.
- These checks ran no real agent CLI and no model. No agent has read the handoff folder
  of a fork yet. Safari and the mobile layout were not checked.

### Checks of history search

History search fixtures cover scope, archived sessions, older terminals, terminal
order, literal wildcard characters, Unicode folding, and **Match case**. They cover a
match across wrapped rows, no match across two lines, one result for each line, and a
line with more than 256 wrapped rows. A line of more than 512 rows with a match in each
row gives one result, also when the byte limit ends a page inside the line. Context
fixtures cover the rows on each side, the row limits, a match that continues in a
wrapped row, a row that an erase removed, and an anchor with another text than its row
has. Invalid requests and canceled reads fail explicitly.

Limit fixtures cover the byte limit with a continued scan, and a deadline that gives no
unchanged continuation cursor. Query plans verify that row reads use the primary key of
the row log, and that run reads use the run indexes without a session event scan.
Unused-run fixtures keep unrelated oversized metadata outside a search. Legacy tool
fixtures verify the first-terminal fallback. Disconnect fixtures verify cancellation and
cleanup after a reply.

Live-screen fixtures verify that search reads the rows of the screen after the log, that
a line can start in the log and end on the screen, and that a row that left the screen
after the read is not read twice. A fixture changes a row of the screen between the
scan and the snippet read. The result keeps the text of the scan, and its context read
fails. Another fixture verifies the report of earlier terminals without a row log, in
the scope only. A fixture with a part of a log from an interrupted terminal verifies
that search does not read it before the replay.

Frontend fixtures verify oldest-first page appends, plain-text rendering of markup, the
headings of the terminals, and explicit scope changes. They verify that the project
menu selects its project also on a page without a session, that **This session**
follows the selected session, and that a hidden view keeps its results and searches
when it shows. A return to the session of the results keeps them, their scroll
position, and their mark. Other scope fixtures verify that only a shown view changes
**This session** to **All sessions** on a page without a session, that the next session
returns the scope, and that a selected scope or **Show in terminal** keeps it. Fixtures
verify that the project option follows a rename and a removal of its project, and when
the view has the keyboard focus. Fixtures also verify rejection of stale search replies
and of stale reads of recorded rows, and the status for terminals that are not ready.

Fixtures for **Show in terminal** verify the line and the nearest lines that the view
gives, the mark of the result, the names of other terminals, and the recorded rows after
a jump that did not find its row. They also verify the count of the copies of a result
below it, in its own terminal only and also from a later page. Other fixtures verify the
search of the terminal rows: another width, an indent, a line that the terminal shows
more than once, and a missing line. They verify that a line is not found inside a longer
line, and that a side that the snippet cut has no such rule. Fixtures for copies verify
the place of each copy, the next form for a copy that has too few places, no place for a
copy that the scrollback dropped, and the comparison of the text without spaces. Jump
fixtures verify a result of the shown terminal, an open of another terminal or session,
the wait for the first frame, a second scroll after a full frame, each way to stop a
jump, and a newer click that waits for the open of an older click.

A real temporary server check searches two synthetic shell terminals while the latest
terminal remains writable. Its second result is on the live screen. It reads the context
of both results, archives the session, restarts the server, and searches the same
terminals again. No real agent CLI is used.

A browser check with a demo instance and headless Chrome verified the Search view at
widths of 1600, 1100, and 390 pixels:

- In the wide layout, **Show in terminal** kept the list beside the terminal and marked
  the result. A result of an ended session in **All sessions** opened that session with
  the Search view.
- Home and Settings showed the view beside the page. A result on Home opened its
  session with the view. Command+Shift+F showed the view with the focus in the search
  field.
- In the narrow and phone layouts, **Show in terminal** showed the session. The search
  icon then showed the list at the same scroll position. The page did not scroll to the
  side.
- A Shell session printed 13,000 rows after a marker. The terminal view no longer had
  the marker row, so its result showed its recorded rows with no error toast.
- In the demo session **Tune the orbit solver**, the Detail agent printed the same reply
  to eight messages. A search for `part5` gave eight results with the same text.
  **Show in terminal** on each result put the row of its own reply at the top, and the
  bar named the messages 1 to 8 in order. The terminal had ended, so the view showed its
  saved final screen.
- In a second demo instance with live terminals, Down and Enter from the search field
  showed the first result, then the second result. The focus stayed on **Show in
  terminal**. A jump in **All sessions** to another live session kept the focus too. The
  number of input events did not change, so no key went to an agent.
- **This session** with a marked result and a scrolled list stayed the same after
  another session and a return. It also stayed after **Settings** and **Done**, also
  for a page that did not show the view before. Search on Home changed to **All
  sessions**, and the next session returned to **This session**.
- At 1100 pixels, Search was open on Home. **Settings**, a draft, and Home after a
  session then each showed their page.
- In **All sessions**, one script clicked a result of **Add orbit period endpoint** and
  then at once a result of **Review test failures**. The page then showed **Review test
  failures**, with its address, its **Shown** badge, the mark on the second result, and
  the row of that result.
- A rename of **Orbit API** in its project menu changed the project option at once. A
  search of that project then gave 14 results. After the removal of the project, the
  option was off, and the search changed to **All sessions**.
- The browser reported no errors or warnings.

A compiled server upgraded a copy of one real archive of 1.0 GB from format 24 to 25.
The start took about 1 second. The replay of its 116 terminals took about 5 seconds.
Three searches of all sessions took about 0.1 seconds each. The status line of one tool
was in about 12,400 output events and in 12 rows of the row log. The copy was removed
after the check. The archive of the user did not change.

### Checks of the Changes pane

These checks apply to the [Changes pane](#changes-pane) and its file menu.

#### Fixtures for diffs and scopes

- Changes pane fixtures use temporary Git repositories. They cover added, modified,
  deleted, renamed, binary, and untracked files, and names with spaces, Unicode, and
  newlines.
- They also cover files above 1 MiB, invalid UTF-8, symlinks inside and outside the
  workspace, `..` and absolute paths, and folders.
- Other fixtures cover subfolder sessions, repositories without commits, folders
  outside Git, missing workspaces, and both baselines of a managed worktree after an
  agent commit.
- Commit baseline fixtures cover the commit list with its file counts, a subject with a
  tab, the changes from a commit, one commit, a range of commits, and the file at a
  commit. They also cover a rejected to commit, a root commit, file counts with
  `diff.renames` and `log.showRoot` off, the list and output limits, a shallow clone,
  unknown commits, and a rebase.
- Merge base fixtures cover a feature branch, a subfolder session, `origin/HEAD` of a
  clone, local commits on `main` of a clone, and `main` without local commits. They
  also cover a base request after the base is gone, and branches without a common
  commit.
- Scope fixtures cover the requests and the labels of each scope, ranges in either
  order, and the steps of `[` and `]`.
- Line total fixtures cover the sum, binary files, a file without a count, an
  incomplete list, the thousands separator, and the filter. They also cover the hidden
  numbers before the reply of a new choice, no changed files, a folder outside Git, and
  another session.
- Pane fixtures cover the requests after a file reply without the selected commit, a
  failed list read after it, and a late file reply after a new choice. They also cover
  two dots, a cancel with the same dot, a range of every row, the focus after a row,
  the keys, a base that is gone, and the notice of omitted commits with an empty list.
- Line change fixtures cover the changed lines of each file kind, an empty list for
  equal text, and a long file with a replacement, a deletion, and an insertion. They
  cover the sides of a commit and two near changes with `diff.interHunkContext` set.
- They also cover a CRLF file with `eol=crlf` that has the line counts of Git, and the
  copies after `git rm --cached`. Fit fixtures cover blocks out of order, blocks past
  the end, unequal lines between blocks, a final LF, and a final lone CR.
- A WebSocket fixture sends two text sides at the size limit with a change on every
  second line, also with a long first line that Git repeats after each hunk header.
  The patch is then larger than 16 MiB. The server joins exactly the blocks above the
  limit, and the reply fits in one message. A join fixture covers equal gaps.
- Hunk header fixtures cover omitted counts, empty sides, malformed headers, and a long
  line with `@@ -` in it.
- Web fixtures convert the changed lines of a synthetic file of 6,000 lines with a
  change every 500 lines. They mark only the 12 changed lines and the changed words.
  They also cover CRLF, a lone CR, a last line without a line break, a file without
  changed lines, joined blocks, a large block, and the time limit of the marks.
- A fixture of the Unified extension checks that a file with a lone CR has the chunk of
  Split.

#### Fixtures for folders and lists

- Folder list fixtures cover the entry order, ignore marks, a nested repository,
  `.git`, and symlinks inside and outside the workspace. They also cover missing
  folders, the entry limit, a folder outside Git, a missing Git executable, and a
  failed ignore check.
- A WebSocket fixture sends `workspace-file` and `workspace-folders` through the
  server.
- Web fixtures cover the file list, the filter, the tree rows and their notes and
  marks, the folders of a refresh, the language choice, the layout width rule, and late
  replies.
- They also cover replies for a folder that closed or opened again, a refresh at the
  shared entry limit, a folder that is gone, and a failed request for one folder. They
  cover the unread folders of a failed refresh, and a failed first read of the
  workspace folder.

#### Fixtures for images and Markdown

- Image fixtures cover PNG, JPEG, GIF, and WebP sides from Git and from the workspace,
  a format change, and an image above 1 MiB. They also cover an image and other binary
  data above the limits, text with an image extension or an image signature, text
  above 1 MiB with an image signature, and an SVG symlink.
- A change list fixture counts an untracked image above 1 MiB as binary. It also counts
  text above 1 MiB with an image signature as text, even when the read of its first
  bytes cuts a character.
- A WebSocket fixture sends two 5 MiB image sides in one reply.
- Web fixtures cover the image URLs, SVG text in a URL, the shown sides and their text
  or notes, a rename from an SVG path, Git LFS pointer text in an SVG path, the
  captions, and the size text.
- SVG root fixtures use a test double for the XML parser, because Node has no
  `DOMParser`. They cover the root name, the namespace, a parse error, and one parse
  for each side.
- Pane fixtures cover an image diff in both layouts, **View source** with an SVG file
  and next to a PNG file or a binary side, and a rename from an SVG path.
- Markdown fixtures cover raw HTML, script links, relative and allowed links, images,
  tables, task lists, and escaped task markers. They also cover syntax colors and
  escaped text in fenced code, and the files that Preview accepts.

#### Fixtures for the file menu

- File menu fixtures cover **Copy path** with and without a known workspace, **Copy
  relative path**, and a failed copy.
- They also cover the `workspace-reveal` request, **Shown in Finder**, the full text of
  an opener error, and a late reply of an earlier click.
- They cover the end of a result at a change of the file and of the session, and a
  reply after that change.
- They also cover no **Show in Finder** for a deleted file, a symlink, a commit scope,
  a file before its reply, and a file at a commit after a change to **Uncommitted
  changes**.
- Server fixtures check that an opener error has no prefix.
- Server fixtures for **Show in Finder** cover a file, a script file, and a folder.
  They also cover a symlink, a path through a symlink, a path outside the workspace, a
  missing file, `..` and absolute paths, an unknown session, a failed opener, and a
  server without an opener.
- A WebSocket fixture sends `workspace-reveal`.
- Opener fixtures replace `open`, so they show no Finder window. They cover the
  arguments of `open -R`, a relative path, and a failed exit with its output.

#### Fixtures for Open in browser

- Open in browser fixtures cover `.html` and `.htm` in any case, a Markdown file, a
  script file, a symlink to a script, and a path through a symlink.
- They also cover a path outside the workspace, a folder, a missing file, `..` and
  absolute paths, an unknown session, a failed opener, and a server without an opener.
- A WebSocket fixture sends `workspace-open`. The tests replace the opener, so they
  open no browser.
- Opener fixtures replace `open`, `xdg-open`, and `osascript`. They cover a child that
  keeps the output pipes open after a successful exit, a failed exit with its output,
  and a cancellation. They also cover the arguments of `open -a`, a relative path, and
  an empty or failed browser lookup.
- Web fixtures cover the files that the menu item accepts, the request, **Opened in
  browser**, and an error. They also cover a scope change before the file reply, a late
  reply of an earlier click, and a late reply after a change of the file.

#### Browser checks

**Diff views.** A browser check used a temporary instance, a fixture repository, and a
shell session in a managed worktree.

- It checked Split, Unified, folded regions, View file, deleted files, symlinks, binary
  files, both baselines, a session outside Git, and an ended session.
- It also checked two tabs with separate selections, a phone width without horizontal
  scroll, and an empty browser console.
- Script text in a file showed as text.

**Markdown preview.** A browser check of Preview used a demo instance with a synthetic
Markdown file.

- It checked an added file in Changes and an unchanged file in Files.
- It checked headings, a table, task lists, a code block, raw HTML and script links as
  text, an image placeholder, and an allowed and a relative link.
- It also checked that a deleted file and a Go file show no Preview button.
- It checked Esc, ✕, light and dark Appearance, a phone width without horizontal
  scroll, and an empty browser console.
- A later check of Preview covered fenced code with Go, shell, and no language, in
  light and dark Appearance. It also checked the syntax colors of a Go diff and a
  Markdown file view, a phone width without horizontal scroll, and an empty browser
  console.
- A headless Chrome check with emulated forced colors showed separate checked and open
  task boxes. Code in a level 4 heading kept its case.

**Line total.** A headless Chrome check used a demo instance and its worktree session
with three commits.

- It checked the total of All changes, Uncommitted changes, each commit, and a range of
  the three commits. The commits and the uncommitted file added up to All changes.
- It checked a wide pane, a narrow pane with the total on a second row, and a phone
  width without horizontal scroll.
- An untracked text file above 1 MiB gave `≥` and the tooltip. The browser console
  stayed empty.
- A later check measured the header and the top of the file list in panes of 443, 593,
  708, 770, 390, and 320 pixels. Each step with `[` and `]` was measured before and
  after its reply. The header and the top of the list did not move in a pane, also with
  numbers of `+1,000,017 −1,000,003`. A session without changes had the same header
  height.

**Images.** A browser check of the image view used a demo instance with a modified PNG
file and a modified SVG file that has only a `viewBox`. It also used an added PNG file
of 1.8 MiB and an added SVG file with a script, an `onload` attribute, and an external
image.

- It checked Split, Unified, the captions, **View source** and **View image**, the
  Files view, fit and actual size with scroll bars, and light and dark Appearance.
- The script and `onload` did not run, and the browser sent no request for the external
  image.
- It also checked a phone width without horizontal scroll and an empty browser console.
- A browser check compared the SVG root rule with the decoding of an `img` element for
  nine SVG texts. They had a prefix, a non-ASCII prefix, a character reference in the
  namespace, a comment in a document type declaration, an `svg` element in a comment
  before another root, no namespace, LFS pointer text, and malformed XML.

**File menu.** A browser check of the file menu used a demo instance.

- The browser pane did not allow clipboard access, so the check recorded the copied
  text in the page.
- **Copy path** gave the absolute path in the demo instance, and **Copy relative
  path** gave the path of the header.
- **Show in Finder** got a success reply, and the server ran `open -R` on macOS. The
  check did not examine the Finder window.
- It also checked the arrow keys, Escape, a deleted file, the Files view, the session
  More actions menu, light and dark Appearance, and an empty browser console.

**Open in browser.** A browser check of Open in browser used a demo instance with a
synthetic HTML report.

- It checked an added file in Changes, an unchanged file in Files, and no button for a
  commit scope.
- The server ran `open` on macOS, and the button showed **Opened**.
- A WebSocket upgrade with `Origin: null`, as a `file:` page sends, got status 403.
- The check did not examine the browser window that opened.
- A later check used `open -a` with the default browser. After the click, Chrome, the
  default browser, was the front application. On that computer, Chrome also owns HTML
  files, so this check cannot show the difference from the file type. The `open -a`
  fixture covers it.
- A headless Chrome check of a `file:` page loaded a style sheet from a folder outside
  the folder of the page. In the same page, `fetch()` of that file failed, and
  `self.origin` was `null`.

**Files tree.** A browser check of the Files tree used a temporary instance, a fixture
repository, and a folder outside Git, each with a shell session.

- It checked open and closed folders, ignored entries, status letters, folder dots, a
  symlink, a binary file, the file view and the diff of a changed file, the filter list
  with a deleted file, and a refresh after a folder was removed.
- It also checked the folder outside Git, an ended session, a phone width without
  horizontal scroll, and an empty browser console.
- A later check opened a folder with Enter and moved to its first entry with Tab. It
  also refreshed the tree with an open folder of 20,000 files, and each open folder
  kept its entries.
- A simulated connection failure of the request for one folder kept that folder open
  with its entries and showed the error.
- With a folder that opened just before the refresh, the pane still read that folder
  after the failure. It also read that folder after a failure of the refresh request.
- A simulated failure of the first read of the workspace folder showed the failed note
  and the error. A slow refresh then showed "Reading…", and the tree came back.

### Checks of the side terminal and the workspace pane

- A side terminal fixture uses a live server and `/bin/sh`. It checks the workspace and
  `BBFLOW_SESSION` of the shell, and that two views share one shell. It checks that the
  shell continues after its views close and after Stop session. It also checks
  `side-terminal-stop`, a shell that exits, archive, and refusal for drafts, archived
  sessions, and unknown sessions.
- A fixture joins a side terminal of 24 × 80 with a view of 30 × 100. `stty size` in
  the shell then reports 30 rows and 100 columns.
- It checks that a resume or stop with the ID of an ended shell does not join or stop a
  later shell. It checks that SQLite has no side terminal events and that the session
  gets no status messages or view count from them.
- Web fixtures check that a lost side terminal rejoins with `side-terminal-resume` and
  the ID of its shell, and never starts another shell.

- A browser check of the side terminal used a temporary instance and a shell session. It
  checked commands in the session workspace, hide and reopen with the same shell, the
  fit to a larger window, Stop shell with its exit code, and **Start shell**. It also
  checked that a return to the session joins without a start.
- A query found no side terminal output in SQLite.
- A later check of the workspace pane checked the three icons, a separate selected file
  in each view, **View diff** from Files, the Changes header only in Changes, a folder
  outside Git, and an empty browser console. It also checked that a hidden terminal
  stays connected and keeps its size.
- A headless Chrome check of a demo instance clicked the toolbar icons of Messages,
  Changes, and Messages again. After each click, only the icon of the shown view had
  `aria-pressed="true"` and the selected background.
- Web fixtures check the view switch: one pressed button, the same state as the icons,
  a shell start from **Terminal**, and no switch without a session.
- Web fixtures check the Search view of the pane: the search icon with its shortcut,
  Search on a page without a session with one shared state, the focus after a click,
  the pane that takes the place of the page, and the state that a jump gives another
  session. In a narrow main area, they check that a change to a page without a session
  shows that page, and that a session keeps its view. They also check
  that a click on a file shows the file view, that **← Back**, a change between Changes
  and Files, and another session show the list, and that a return from Session or
  Terminal keeps the file view.
- Web fixtures check the focus of the sidebar drawer. The open drawer gives the focus to
  the selected row or to itself, and the main area is inert. Escape and a click outside
  the drawer give the focus back to the terminal, or to the toolbar button when the
  terminal is gone. The sidebar of the regular layout does not make the main area inert.
- A browser check of the mobile layout used a demo instance at a width of 390 pixels.
  It checked that the page does not scroll, the drawer with its three ways to close, the
  four views of the switch, the file list and **← Back**, **Stop session** and
  **Continue in new terminal** in the More actions menu, a draft, Settings, and
  Home. The browser console was empty. The check used a desktop browser with a
  mouse. It did not use a phone, touch input, or an on-screen keyboard.
- Web fixtures check the parts of the touch scroll: the whole rows of a drag and the
  rest for the next movement, the release speed from the last 100 milliseconds, no
  glide for a slow or rested finger, and the end of a glide. They also check the
  direction of a drag, with a horizontal swipe of 240 pixels that drifts 36 pixels
  down, and the shown part of a lower view at each end.
- Web fixtures run the touch handler with a simulated view of 30 rows. A movement of 75
  pixels across the first shown row moves the view 4 pixels, scrolls 4 history rows of
  16 pixels, and keeps 7 pixels for the next movement. A movement across the last
  shown row does the same in the other direction. With mouse reports on, the movement
  sends 4 wheel events. A horizontal swipe with a drift moves nothing. A glide ends
  when the stop function of typed input runs, and when a touch starts.
- Web fixtures check the end of a touch. A vertical drag cancels it, also a drag of 9
  pixels that scrolls no row. A touch that stops a glide cancels it too, also when it
  moves 8 pixels to the side. A tap, a movement of less than 8 pixels, a horizontal
  swipe, and a touch cancel do not cancel it.
- Web fixtures check that a glide has no frame after its last step. A glide runs one
  frame for each step of `glide` until the speed is 0, and a tap after it keeps its
  click. A fast drag with mouse reports asks for no frame, and a tap after it keeps
  its click. The touch events and the frames use one clock. The fixtures do not run a
  browser. No check used a phone or a simulator with real touches.
- Web fixtures check the shown part of a lower view after a frame. Without a drag, the
  view shows the new cursor row. After a drag, the view keeps its part until typed
  input, a size change, or a drag back to the cursor row. Other fixtures check the
  keyboard height from the visual viewport, with a low bar and a pinch zoom, and the
  shown part of a terminal that is higher than its view.
- Web fixtures check a jump in a lower view. The view shows the row of the jump first,
  or the last rows when the row is in them. A frame keeps the part that a jump shows,
  and typed input shows the cursor row again. A view that shows all rows does not
  scroll. A higher view that moved its position to the end follows the cursor again.
  A fixture of the message bar checks that a jump reports the row of its message, and
  that **Latest output** reports no row.
- A simulator check of touch input and the on-screen keyboard used a demo instance in
  Safari on an iPhone 17 simulator with iOS 27.2, in light Appearance. The simulator
  tool sent the touches and the text.
  - A slow drag of 163 points in the session terminal scrolled 7 rows of 21 points. A
    fast drag of 150 points scrolled 25 rows and stopped.
  - A tap in the message editor showed the keyboard with no zoom. The toolbar stayed at
    the top. The view switch and the bar above the terminal were hidden. Seven terminal
    rows with the cursor row, and the editor, showed above the keyboard.
  - The keyboard went away and showed again two times. Each time, the page used the
    full window and then the part above the keyboard, with the toolbar at the top.
    Safari gave `window.innerHeight` the height of the visual viewport some time after
    the keyboard showed, so the page does not use that value.
  - **Send** showed without the key symbols. It sent the message, the keyboard went
    away, and the page used the full window again.
  - In the side terminal, the keyboard left 16 of 30 rows in the view, and the size
    stayed 50 × 30. After `seq 1 40`, the prompt row was the last shown row.
  - With the keyboard for the sidebar search field, the drawer ended above the
    keyboard, with no zoom.
  - With mouse tracking mode 1000 and the SGR encoding on in the side terminal, a fast
    drag of 100 points sent five wheel reports, one for each row that the finger
    passed. No report followed the release, and the size stayed 50 × 30.
  - With the keyboard and 30 full rows in the side terminal, a slow drag of 140 points
    down showed rows 6 to 22 in place of the last rows. The typed letter `x` showed the
    prompt row again.
  - In the session of the Busy agent, which prints one line each second, the view
    showed each new line while the keyboard showed. After a slow drag of 130 points
    down, the view kept the earlier lines for 3 seconds of new output. In an idle
    session, the same drag moved the view 126 pixels.
- A browser check with a keyboard state that a script set used a demo instance and
  touch events from the script.
  - At a width of 390 pixels with 10 terminal rows in a lower view, a drag of 75 pixels
    down from the first shown part scrolled 3 history rows. A drag of 400 pixels down
    from the last shown part first showed the first screen row and then scrolled the
    history. Two drags up went back to the prompt row.
  - A touch that moved 240 pixels sideways and 36 pixels down changed no row and no
    scroll position.
  - At a width of 844 pixels with 300 pixels above the keyboard, the main area had a
    height of 300 pixels and did not scroll. The toolbar ended at 96 pixels, the
    terminal had 32 pixels, and **Send** ended at 277 pixels.
  - At a width of 500 pixels, the search field of Changes and of Files and the message
    editor had a font size of 16 pixels. At 1280 pixels, the search field had 12
    pixels, and the empty editor had 77 pixels.
- That simulator check did not use a real phone, a Home Screen web app, Android,
  landscape orientation, dark Appearance, or a real agent CLI. A tap in the session
  terminal did not show the keyboard. A second tap in the side terminal showed it. The
  cause was not examined.
- Web fixtures check the [terminal keys](#terminal-keys) with xterm.js and no browser:
  the bytes of each key, the arrow keys in both cursor key modes, and no input for a
  terminal with its input off. They check that **Ctrl** applies to one typed character,
  that a focus report does not use it, and each way that turns it off. They also check
  the repeat times of a held arrow key, no other key at its release, and no repeat for
  **Tab**. A hold that ends without a click does not drop the next tap on the same key
  or on another key. **Ctrl** does not change a letter outside ASCII, such as `ß`.
- A simulator check of the terminal keys used a demo instance in Safari on an iPhone 18
  Pro simulator with iOS 27.2, in dark Appearance. An XCUITest bundle sent real touches
  and typed text. The on-screen keyboard did not show in this simulator, so each step
  ran with the keyboard hidden.
  - At a width of 402 points, the nine keys showed in one row below the session
    terminal and below the side terminal.
  - In the list of the `/choose` command of the Demo agent, **↓**, **↓**, and **↑**
    moved the mark to the second choice. The list named **⇧Tab** as the last key.
    **⏎** sent the typed command. **Ctrl**, then a typed `c`, canceled the list with
    Ctrl+C.
  - With the focus in the message editor, a tap on **↑** sent one key to the terminal,
    and the focus stayed in the editor. A hold of **↓** for 1.3 seconds sent 12 keys.
  - In the side terminal with `cat -v`, **↑**, **←**, **→**, **Esc**, and **Tab**
    showed their bytes. **Ctrl**, then a typed `d`, ended `cat`.
  - The last tapped key had no selected color. The keys of an ended session were off.
  - The check did not use a real phone, Android, a tablet, the on-screen keyboard, or a
    real agent CLI.
- A check of the hidden message editor used a demo instance in headless Chrome, with a
  window of 402 by 874 pixels, touch input, and a coarse pointer. Chrome has no
  on-screen keyboard there, so a script set the `keyboard` class and a viewport height
  of 520 pixels.
  - With the focus in a live session terminal, the editor was hidden, and the terminal
    view was 124 pixels higher. A touch on **↑** kept the focus and the hidden editor.
  - When the terminal lost the focus, the editor showed again. With the focus in the
    editor, a touch on **Ctrl** gave the focus to the terminal and hid the editor.
  - A touch on **✎** gave the focus to the editor and showed it.
  - Without the `keyboard` class, the editor showed with the focus in the terminal.
  - With a fine pointer, the `keyboard` class, and the focus in the terminal, the
    editor showed at widths of 402 and 820 pixels.
  - These steps ran before the pop-up editor of a phone existed. A later run at a
    width of 820 pixels gave the same results for the first and the third step.
- A check of the pop-up editor of a phone used the same Chrome setup at a width of 402
  pixels, with a live Demo agent terminal.
  - The editor was hidden, and the terminal had 634 pixels. The **✎** button had its
    mark for the saved draft.
  - A touch on **✎** opened the pop-up with the focus in its text. The pop-up covered
    the session view inside its padding, and the text field had 659 pixels. With the
    simulated keyboard, the pop-up had 443 pixels and ended at the viewport height.
  - A touch on **✕** closed the pop-up, kept the draft, and took the focus from the
    editor.
  - A touch on **Send** sent the draft to the terminal, closed the pop-up, and removed
    the mark. New text in the pop-up set the mark again after a close.
  - With the pop-up open, a click on another session in the sidebar closed it at once.
    A click on the session of the view, **Continue in new terminal** in an ended
    session, and **Show in terminal 1** of the Messages view also closed it. Each time,
    the terminal pane was not inert, and the terminal had the focus.
  - With a viewport height of 380 pixels and the button of a pending draft, the **＋**
    menu started 1 pixel below the top of the pop-up, and a hit test found **Attach
    files…**. With 260 pixels, the menu started 9 pixels above the pop-up, below the
    toolbar, and the hit test found the item. At 320 by 568 pixels without the
    keyboard, the right edge of the menu was inside the window, and the hit test found
    its right end.
  - With the pop-up open, Shift+Tab from the text went to **✕** and then to the view
    switch, not to a control of the terminal pane. A focus call on the terminal kept
    the focus in the editor. After **✕**, a focus call gave the focus to the terminal
    again.
  - In a draft session, the editor showed below the form, with no pop-up.
  - A new draft with a message started with the Demo agent, which keeps the message
    in the editor. The terminal showed, the editor was hidden, and **✎** had the
    mark. The pop-up then showed the message and the status of the start. **Send**
    sent the message and closed the pop-up.
  - The check did not use Safari, a real phone, or a real on-screen keyboard.
- A simulator check of the toolbar used a demo instance as a Home Screen web app on an
  iPhone 17 simulator with iOS 27.2, in dark Appearance. Without the sticky toolbar,
  the system blurred the session title. With it, the title was sharp after a page
  reload and after a new start of the web app. The More actions menu opened above the
  view switch.
- A browser check at a width of 390 pixels and a height of 500 pixels scrolled a draft
  by 300 pixels. The toolbar stayed at the top, and its More actions menu opened above
  the form. These two checks did not use a real iPhone, light Appearance, a toast, or a
  visible page bar.
- A browser check at a width of 390 pixels and a height of 500 pixels moved the focus
  through the controls of a draft with Shift+Tab. Each control with the focus was below
  the toolbar. At a height of 188 pixels, the More actions menu of an ended session
  scrolled. Down Arrow moved the focus to **Archive** and showed it. The mouse wheel
  scrolled the menu and not the main area.
- A browser check of the view switch used window widths of 885, 1280, 1500, and 1700 pixels.
  At 885 and 1280 pixels, the sidebar stayed and the switch showed each view in the
  full main area. At 1280 pixels with a hidden sidebar and at 1500 pixels, the session
  and the pane showed side by side, with 82 terminal columns in the session. In the
  pane of 455 pixels at 1500 pixels, the file list and the file view showed one at a
  time. At 1700 pixels, the pane showed them side by side.
- A browser check at 390 pixels opened the drawer with Command-B from a focused live
  terminal, then typed `x` and pressed Escape. The drawer closed, the terminal got the
  focus again, and the archive recorded no input. A second check showed Changes,
  selected another session, and returned. The archive recorded no resize, and the PTY
  kept 40 columns and 18 rows.

### Checks of terminal views

- Frame fixtures cover views of other sizes than the PTY, input from every view,
  receipt routing, slow views, final-frame ordering, and ended-screen reconstruction.
- A fixture checks that a new terminal starts at the smallest size that a view asks
  for. Another fixture checks that a hidden terminal uses the size of its session, else
  the latest size of another session terminal, else 80 × 24.
- Web fixtures check the wait for the on-screen keyboard before the first fit. Without
  a keyboard, the wait ends at once and takes no focus. With a keyboard, it takes the
  focus from the focused control. It ends when the visual viewport has its full height
  again. A scroll event before that does not end it, and two waits end together. When
  the keyboard stays, a wait ends after its limit.
- A simulator check of the first fit used two demo instances in Safari on an iPhone 18
  Pro simulator with iOS 27.2. One instance ran the code before the wait, and one ran
  the code with it. An XCUITest bundle sent real taps, and the on-screen keyboard
  showed. A page script logged the requests and the visual viewport.
  - Before the wait, a tap on **Start session** of a draft with the keyboard shown sent
    a request with 5 rows and 42 columns. The keyboard went away 37 milliseconds later.
    A `resize` to 22 rows followed after 0.5 seconds.
  - With the wait, two such starts waited about 80 and 60 milliseconds for the
    keyboard. Each request had 22 rows and 42 columns, and the archive recorded no
    `resize`.
  - The search field of the sidebar had the keyboard, and a tap opened the live session
    of the Busy agent. Before the wait, the join request had 5 rows, and the keyboard
    stayed. With the wait, the keyboard went away first, and the join request had
    22 rows and 42 columns.
- A connection fixture checks that a view sends each size once. A second fit with the
  same size before the frame of that size arrives sends nothing. A return to the size of
  the request before that frame sends that size. After a reconnect, the size of the new
  request counts as sent.
- A connection fixture checks the wait of 500 milliseconds. Ten sizes at intervals of
  100 milliseconds send only the last one, after the wait. A fit with the size that
  waits does not start the wait again. A return to the sent size sends nothing. A typed
  key and a message of the message editor each send a size that waits before their
  input, and a report does not. A closed view sends no size.
- A clip fixture checks the wheel. A vertical wheel moves the shown part of a lower
  area until its end in that direction. Then the area does not move, and xterm.js gets
  the wheel. An area that shows all rows does not move.
- A browser check used a demo instance and headless Chrome with the Demo agent:
  - Changes between a 1400 × 900 window and a 400 × 800 phone viewport recorded no
    `resize`. A horizontal wheel moved the area sideways.
  - **Fit to this view** at the phone width recorded one `resize`, to 28 rows and 42
    columns. Back at 1400 × 900, the item showed, and the area had blank space at the
    right of the 42 columns.
  - A 42-column shell with SGR mouse reports showed in a 1400 × 900 window. A click 80
    pixels at the right of the grid and a click below the grid sent no input. A click
    on the last column sent a press and a release. A drag from the grid to the blank
    space sent the press and the release on the nearest column. The overview ruler
    showed beside the last column, also in a phone viewport where the terminal was
    wider than its area. Before the change, the ruler covered the last two columns
    there.
  - **Continue in new terminal** in an ended Shell session started terminals of 27 × 42
    at 400 × 800, 24 × 57 at 768 × 812, and 30 × 130 at 1400 × 900. Each terminal fitted
    its area after the list of terminals arrived. **Fit to this view** stayed hidden, and
    no `resize` was recorded. Before the selector showed at the first fit, the starts at
    400 × 800 and 768 × 812 had more rows than the area.
- A connection fixture checks **Fit to this view**. A fit sends its size at once, and a
  size that waited before it is not sent after it. The fit size counts as sent.
- Fixtures with the xterm.js engine check a full frame. At the end of the task that
  receives the frame, the view shows the earlier frame at the earlier size. With a
  resize that takes 15 ms, xterm.js still resizes the view and parses the frame data
  before the next task. Each frame gets one acknowledgment. A full frame that arrives
  just before the connection fails reaches the view with its history rows, and the
  stream does not acknowledge it.
- Fixtures with a fake view check that a full frame is one write, and that the handler
  of its reset sets the frame size. A delta frame has no erase, reset, or resize. A new
  stream of a view that still has a full frame of an earlier stream to parse keeps the
  size of each frame.
- A fixture checks the fit with the cell sizes that xterm.js 6.0.0 measured in Chrome
  for both terminal fonts, at device pixel ratios of 1, 1.5, and 2. For each area from
  20 to 2,600 pixels, the fit gives the largest count of cells that xterm.js draws in
  the area. In an area 2,278 pixels wide at a ratio of 1, the fit addon of xterm.js asks
  for 290 columns at 147 columns, then for 291 columns. In an area 130 pixels high at a
  ratio of 2, it asks for 6 and 7 rows in turn. The fit gives 291 columns and 7 rows.
- Go tests check that a session terminal keeps its size. A view of another size joins
  and gets a full frame at the PTY size. Input, a receipt, and a signal from each view do
  not resize the PTY. A resize from any view resizes it. Each view then gets one full
  frame of the new size, with the output before the resize. Later output gives delta
  frames.
- An end-to-end test with a PTY opens a second view of another size. The new view,
  and input from both views, do not resize the PTY, and the process gets the input in
  order. A `resize` from the second view then resizes the PTY.
- A browser check pushed full frames through `TerminalStream` with 10,000 history rows,
  and a resize that took 15 ms, so that xterm.js yielded where it could. It read the
  rows just before each paint, for four screens:
  - text only on the last row, from 24 to 12 rows.
  - text only on the first row, from 24 to 12 rows.
  - text only on the first row and a hidden cursor on the last row, from 24 to 12 rows.
  - a label at the right edge, from 80 to 40 columns.

  Each screen showed its earlier text until the new frame. Before the change, each
  screen painted an empty view.
- A browser check loaded xterm.js 6.0.0 in Chrome at device pixel ratios of 1, 1.5,
  and 2. It compared the fit addon of xterm.js with the fit for areas 220 to 2,620
  pixels wide and 100 to 1,400 pixels high, from several current sizes. The fit addon
  asked for a second size for 10 to 12.5% of the widths. At ratios of 1.5 and 2, it
  asked for a second size for 3 to 6% of the heights, and it never settled at 6 to 10
  heights for each font. The fit gave the same size from each current size. That size
  never overflowed the area, and one more cell always overflowed it.
- A browser check used the demo session **Review test failures** at 2560 × 1200 pixels
  and a device pixel ratio of 2. Its shell printed 4,000 rows of different lengths. The
  check opened and closed the side terminal three times, made the window narrower,
  wider, lower, and taller, and dragged pane dividers.
  It ran with an idle shell, then with a status line that changed every 60 ms. It read
  the rows of the main terminal just before each paint. Before the change, 75 resizes
  gave 85 full frames. Each full frame painted an empty terminal for 164 to 383 ms, 19
  seconds in total. A narrower window sent 196 columns, then 197 columns. With the
  change, 72 resizes gave 67 full frames, and no paint showed an empty terminal.
- In the same check, a window 1,186 pixels high gave a terminal area 722 pixels high.
  Before the change, the view then sent `resize` messages without end, for 38 and 39
  rows in turn. With the change, it sent none.
- In a new tab at 375 × 812 pixels, **Messages** was selected before the first fit. The
  hidden terminal joined at 24 rows and 80 columns.
- Terminal tests cover the row limit of each width, the allocation of a resize to more
  columns, the scrollback size budget, and frames at the message limit.
- A terminal test resizes a screen with a status row below the cursor to more rows and
  back. History rows move back to the top of the screen, the status row stays the last
  row, and the cursor stays on its text. Another test checks that fewer rows keep the
  first rows of a screen that never scrolled. A third test resizes the terminal while
  the alternate screen shows, and the saved cursor returns to its text.
- A row log test fills the history of a 20-column terminal to its limit, then resizes a
  screen with a status row below the cursor to fewer rows. The resize also drops the
  oldest rows. The rows that left the screen are in the log, and each line of the screen
  is in the log or on the screen once.
- A history test sets the format of a complete row log to an earlier format. Search
  then does not read the log, and the server lists the terminal to build its log again.
- An offline replay used three recorded runs of Claude Code 2.1.336 with height-only
  resizes: 23 to 19 to 23 rows, 35 to 33 rows, and 41 to 33 rows. It fed the recorded
  output and resizes to the emulator with and without the rule above, and compared the
  row logs and the final screens. Without the rule, one run had a second copy of the
  Claude Code header, and another run lost two lines of a reply after the resize. With
  the rule, both were correct. The third run had the same result both ways. The output
  of Claude Code depends only on the sizes that it gets, so a replay gives the output of
  the live run. A live run with the installed Claude Code 2.1.337 was not checked.
- Terminal tests verify shared history snapshots across full and partial cache drops,
  including garbage collection of dropped rows once no view references them.
- Terminal tests also verify rendered SGR styles, combined runes, and cropped wide
  characters in `renderLine`.
- Fixtures with the xterm.js engine check the rows of an ended terminal. A taller view
  shows history rows above the last row with text. Blank rows fill the bottom when the
  history has too few rows. Blank rows below the last row with text do not hide the
  history, also at the saved number of rows. A cursor row below the last row with text
  stays the last row. A row with a background color, in the format of the server, counts
  as a row with text. A lower view keeps the last row with text. A full scrollback keeps
  all history rows after a lower and then a taller view. The cursor returns to its
  recorded row after a lower and then a taller view. Each fit ends with a cursor move,
  so that xterm.js moves its input element to the cursor. Requests during a fit end with
  the rows of the last request.
- A terminal test checks that the server renders a row with only a background color as
  styled spaces, and a blank row with no cells.
- A browser check used a demo instance. A session stopped while its view had 6 rows,
  so its saved screen had 90 columns and 6 rows. After the stop, the view had 20 rows in
  a window 900 pixels high. After a reload, it had 25, 6, and 34 rows in windows 1000,
  650, and 1150 pixels high. Each count was the number of rows that fit. The terminal
  area did not scroll, and the last recorded rows stayed the last rows. The view of an
  earlier terminal had the same results in windows 700, 1000, and 1150 pixels high.
- Cross-engine fixtures compare the input modes of a view with xterm.js after each
  frame: cursor keys, keypad, bracketed paste, focus reporting, each mouse tracking
  mode, and each mouse encoding. A Go test checks nine mode sets in two views. One
  view joins and gets a full frame. The other view shows the terminal and gets a frame
  with the changed modes. Both views get the modes of the application, and a second
  frame keeps them.
- A browser check with mouse tracking mode 1000 and the SGR encoding on showed that a
  click in the terminal sent one SGR report for the press and one for the release. The
  view that showed the terminal when the modes changed sent them, and so did a view
  that joined after the change.
- Cross-engine fixtures compare Go-generated frames with xterm.js for cells, styles,
  cursor, scrollback, resize, split escapes, Unicode, and alternate screens.
- Fixtures with xterm.js check the focus reports of a view. A frame that sets the focus
  reporting mode sends no input. A later focus report and typed data are sent, also
  after a frame that the view parsed while its input was off.
- The same fixtures check the report mark with events in dispatch. A focus report and a
  mouse report in each encoding have the mark while the mode is on. A paste and a key
  with the bytes of a report do not have it. Data after the end of a mouse event does
  not have it, as composed text from a timer. A mouse report after an inner focus event
  has it.
- A terminal test checks the modes of frames. A full frame sets each mode. A redraw
  writes no mode. A changed mode writes only that mode, and a mouse tracking mode
  turns off before another one turns on.
- A server test checks reports from two views of other sizes. A focus report and a
  mouse report reach the process with the same bytes, and the PTY keeps its size. A
  report with an `id` gets its receipt. A view makes a report from the frame that it
  shows, also when the application changed the mode in a frame that the view did not
  acknowledge yet. Marked input is user input when the frames of the view have the mode
  off. A paste and a message with the bytes of a report reach the process as user
  input.
- A terminal test checks the position of a mouse report. A report outside the terminal
  does not reach the PTY. A press on a terminal cell with a release outside the terminal
  reaches the PTY with the release on the nearest cell. The test also checks drags in
  each encoding, two buttons, a motion with no button after a press, the report formats
  for each mode, and the pixel encoding.
- A browser check read the input messages of a view with focus reporting and mouse
  tracking on. A focus change, a click, and a pointer move sent input with the report
  mark. A typed key and a paste of `ESC [ I` sent input without the mark. The paste
  reached a program in the terminal with the same bytes.
- A browser check showed one session with focus reporting and mouse tracking on in two
  views, of 82 and 39 columns. No view sent input in 4 seconds without a user action,
  and the PTY kept its size. A program in the terminal got one report for each focus
  change.

- TypeScript fixtures cover reconnect delays, canceled retries, uncertain session
  starts, identity checks, binary input, and input guards for inactive views. They also
  cover ended views, slow sends, disconnects without input retry, frame parsing and
  acknowledgments, paste boundaries, and file references.
- Draft watch fixtures cover the watch request, keepalive, reconnect, identity errors,
  and the rule for applying a pushed draft.
- Go tests check embedded assets and browser origin restrictions.
- CLI fixtures check the home-page opener, instance selection, invalid arguments,
  removed session commands, and opener failures.

Order fixtures check that same-size reattachment, a real PTY size change with its
redraw, and detached output do not move a session. Typed input then moves it. A
fixture stops a single shell with **Stop session**, and a shell with a live sub-session
with **Stop family**. The order and the update times of the list stay the same. History
tests check that only a `start` and an `input` that is not quiet move a session. Output,
`run` and `notice` events, the end of a run, display events, a quiet input, drafts, and
a rename do not. They check the start time of a run without a recency event, the latest
run of a session, the sequence for equal times, creation order for equal times, and a
second open. A history fixture fills the recency of a compacted run, of a run with only
a start, and of a partly compacted run, from rows and blocks. A canceled fill saves
nothing, also after a cancellation between two blocks of a run. A web fixture sorts
**Idle** on Home by time when two update times have fractions of different lengths, and
puts a row without a time last. Server tests cover start/stop/restart, instance isolation, stale
or tampered metadata, protocol checks, idle peers, and shutdown with stalled views.

A browser check without the controller role used a temporary instance and a synthetic
zsh shell. Two tabs with 82 × 15 and 156 × 38 terminal areas shared one session. Each
tab typed `stty size` with no control step. Send from the larger tab reached the shell.
No browser errors were reported. No real agent CLI was used.

A browser check with a synthetic terminal confirmed live reattachment, switching
sessions, stop followed by history reload, and page reload at a different window width.
The final display kept its recorded width. This check did not run a real agent CLI.

### Checks of storage and upgrades

- Frozen schemas from repository history test upgrades from formats 3–32 to format 33
  and verify that reopen preserves the upgraded data. The format 16 fixture has Codex
  and Code Puppy tools, and the upgrade gives them their types. A blocked preparation
  update rolls back migration 17. The format 17 fixture has both values of remote
  access, and the upgrade turns its switch on. A blocked settings update rolls back
  migration 18. No upgrade pins a session. A `pinned_at` column that exists before the
  upgrade rolls back migration 19. Each upgrade adds an empty prompt list, and a blocked
  settings update rolls back migration 20. No upgrade marks an event quiet. A `quiet`
  column that exists before the upgrade rolls back migration 21. Each upgrade gives each
  tool and each preparation the empty permission mode, and a blocked settings or
  preparation update rolls back migration 22. Each upgrade adds an empty prompt group
  list and puts each saved prompt at the top level, and a blocked settings update rolls
  back migration 23. Migration 24 gives each tool and each preparation a Code Mode
  value, and a blocked settings or preparation update rolls back migration 24. Each upgrade
  adds the empty row log, leaves each earlier run without a row log, removes the output
  index, and keeps the events. A table with the name of the row log rolls back migration
  25. Each upgrade adds the empty blocks table, leaves each earlier run not compacted,
  and keeps the events. A table with the name of the blocks rolls back migration 26.
  The format 26 fixture has promoted built-in tools named `claude` and `code-puppy`.
  Migration 27 removes the built-in `code-puppy` tool and renames `claude` to `Claude
  Code` while keeping IDs, options, order, and revision. Upgrade fixtures also verify
  verified free name-conflict suffixes (including collisions on the first numbered
  candidate and on an existing random suffix), default-tool fallback when `code-puppy`
  was the default, resetting a `code-puppy` title tool to `none`, converting `code-puppy`
  preparations to `custom` while preserving exact command bytes without options and
  trimming only trailing spaces when folding options, and keeping custom `code-puppy`
  tools. A blocked settings or preparation update rolls back migration 27.
  Migration 28 removes the Code Mode value from each tool and each preparation, also a
  value that was on. It gives each built-in tool `argument` and each Custom tool
  `manual` for the first message, and it keeps the order of the tools, the other values,
  and the revisions. A blocked settings or preparation update rolls back migration 28.
  Migration 29 makes no old session a fork. After it, a fork of an old session keeps
  its source and its cutoff when the archive opens again. A `fork_cutoff` column that
  exists before the upgrade rolls back migration 29.
  Migration 30 converts each tool's `builtin` flag to `origin` (`builtin` or `custom`),
  adds `plugins: []` to Settings, and keeps tool IDs, names, commands, options, order,
  and revisions. A blocked settings update rolls back migration 30.
  Migration 31 gives a run without blocks the time and the sequence of its latest input
  that is not quiet, and it keeps the events. A run with blocks and a run without
  recency events get `recency_seq` 0. A `recency_seq` column that exists before the
  upgrade rolls back migration 31.
  Migration 32 removes the tool defaults, gives each tool an empty profile list, and
  keeps the other values and the revisions. A blocked settings update rolls back
  migration 32.
  Migration 33 keeps all data, including the bytes of a saved external manifest. After
  it, a manifest with `title.prompt` keeps the field through a save and a reopen.
  Four concurrent opens upgrade a format 19, 20, 21, 23, 24, 26, 27, 28, 29, 30, 31,
  or 32 archive once.
- Concurrent appends from several terminals keep the order of each terminal. A failed
  write in a shared transaction undoes only its own changes. A panic in a write fails
  only that write.
- Fixtures compare original blobs, archive flags, metadata, and event allocation state.
  They test rollback of the entire upgrade after SQL, schema, or foreign-key failures.
  They also cover repeated opens, concurrent upgrades, and unsupported formats.
- Server subprocess fixtures test migration before queries, interruption recovery, and
  restart without duplicate notices. These checks use temporary synthetic databases.
- Block fixtures give back each field of each event: the four kinds, the quiet flag,
  empty data, data of 64 KiB, and times with 0 to 9 digits of fractions. Damaged counts,
  lengths, sequences, and compressed values are errors. These include a block with no
  events, a count above 4,096, and sequences that do not increase. Events that a block cannot give
  back exactly stay rows.
- Compaction fixtures record a terminal with escape sequences and characters that two
  chunks share. They compare the readers before and after compaction: the replay,
  `terminal_events` with its derived text and with `seq` bounds, the terminal list, the
  session order, the saved screen, the time of a search result, and the storage report.
  An event after the last status event of the terminal moves into a block. When that
  event is the latest event of the archive, a fork still gets its sequence as the
  cutoff.
  A fixture compacts one block, verifies the readers of the partly compacted run, and
  continues the compaction after a canceled one. A live terminal waits. Upper and lower
  `seq` bounds of text, BLOB, and NULL values give the rows of SQLite comparison rules.
  A pass leaves the runs of a session that is still in the server, a run that fails
  does not stop the other runs, and a server fixture verifies that the quiet flag that
  the end of a terminal sets stays. A row above 1 MiB fails only a read of its data. The first
  shrink rewrites the file and turns on incremental auto-vacuum, a canceled shrink keeps
  the file, and later compactions free their pages in steps. Server subprocess fixtures verify the compaction at the
  start and after a terminal ends.
- Emulator fixtures of the [row log](#row-log) cover rows that leave the screen, empty
  rows, styles, and spaces at the end of a row. They cover a status line in a scroll
  region, a progress bar, and a spinner that the application draws again. They cover
  wrapped rows, an erase of the scrollback in the same event and in a later event, a
  full reset, the alternate screen, and an emulator panic. A resize fixture writes 70
  lines at 10 sizes and verifies that the log and the screen have each line once. A
  limit fixture verifies the same after the scrollback drops rows. Another fixture
  moves rows back to the screen with a resize, writes one of them again, and verifies
  that the log gets the new text. A fixture with a character of two cells at a wrap
  verifies that the line has no added space. A fixture with a line of 1,020,000
  characters verifies that the log keeps the start of the line after the scrollback
  dropped it, across resizes to more and fewer rows.
- Store fixtures cover appended rows, an erase, the removal of the last lines, row
  numbers that are not used twice, the complete mark, the replacement of a log, and the
  list of runs without a log.
- Server fixtures verify that the log of a live terminal equals the replay of its
  events, in rows, row numbers, and events. They verify that the log has no frame of a
  status line, that the end of a terminal adds the rows of the screen, and that an
  erase keeps one copy of output that the application prints again. Another fixture
  verifies that the background work replaces the part of a log from an interrupted
  terminal, and that a stopped server builds no log. A fixture fails one write of the
  log. The terminal continues, search does not read its log, and the end of the terminal
  builds the complete log. A fixture with rows that a resize moves back to the screen
  verifies that the live log equals the replay. A fixture fails one write of a quiet
  flag for output that scrolls rows, and the log still gets those rows. A fixture with a
  line beyond the scrollback verifies that search finds its start after a resize, and
  that the live log equals the replay.

A development binary started on a copy of a real archive of 1.1 GB at format 24. The
start upgraded it to format 26, compacted 127 terminals with 2,981,068 recording events
in 14 seconds, and rewrote the file in 0.1 seconds. The file became 55 MB, with 30 MB of
blocks and 18 MB of row log. A comparison with the original copy found each recording
event unchanged in sequence, kind, time, quiet flag, and bytes. The derived text equaled
the stored text for each of the 2,660,048 output events, and the other events were
unchanged. `terminal_events` read the largest terminal, 22 MB in 48,557 events, in 0.1
seconds.

A compiled release binary also passed startup, SQL queries, restart, and shutdown with
temporary format 3–6 fixtures, running outside the repository. Checks confirmed format
6, preserved original event bytes and archive flags, and one interruption notice after
restart. All temporary servers were stopped. No user database or real agent CLI was used
for these upgrade checks.

Storage and composer tests cover read-only queries, cancellation and limits, format
rejection, persistence, and original bytes. They also cover the latest-save rule,
rejected saves after a send, draft watch pushes, pending submissions, attachment limits,
and cache reconstruction after database reopen.
