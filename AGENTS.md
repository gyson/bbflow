# Working on bbflow

bbflow aims to provide a desktop workspace for multiple agent CLI tools. Conversations
and history must remain available across agent switches, forks, worktrees, and imports
from other applications.

## Writing style

Use plain technical English for all project text. Write for a reader who has not read
the chat. This list of rules is the reference. It does not refer to an external
standard.

Follow these rules in all text:

- Use the active voice. Start instructions with a command verb.
- Use simple verb forms and common words. Avoid idioms and unnecessary words.
- Use one term for each concept. Keep the same meaning each time you use that term.
- Use American English spelling. Explain an unfamiliar abbreviation at first use.
- Keep technical names, code identifiers, commands, paths, protocol fields, and UI
  labels exact.
- Preserve technical meaning, requirements, and limits when you simplify text. Do not
  omit necessary articles or other words.
- Keep legal text, quoted source text, compiler directives, released migrations, and
  frozen fixtures unchanged during style edits.

Reference text states rules, procedures, and behavior. It includes `README.md`, this
file, `GUIDE.md`, `SPEC.md`, `PROTOCOL.md`, `COMMANDS.md`, `REMOTE.md`,
`DEVELOPMENT.md`, `cmd/bbflow/skill.md`, the project skills, UI text, and code comments.
Follow these additional rules in reference text:

- Use short, clear sentences. Prefer sentences of fewer than 25 words.
- Give one instruction in each sentence.
- Put a necessary condition before its instruction.
- Do not use contractions.
- Keep each paragraph about one topic, with no more than six sentences.
- Use a list for a procedure or a complex set of related items. Use a table for a set
  of values.

Follow these additional rules in UI text:

- Let the layout do the explaining. Avoid unnecessary secondary labels and
  descriptions.
- Do not add text that repeats what a heading, a control, its value, or its position
  already shows. For example, do not put "On" beside a switch.
- Add help text only for a fact that the user cannot see and needs before an action,
  such as a risk or a limit.
- Put explanations of behavior in `docs/GUIDE.md`, not beside each control.

Other text explains reasons and decisions. It includes chat replies, progress updates,
reviews, commit messages, pull request descriptions, `GOAL.md`, `PLAN.md`, and release
notes. Use clear, normal prose there. A sentence can give a reason, a condition, or a
tradeoff. Keep the text short and specific.

## Development stage

bbflow is in daily use. Existing databases must remain usable after upgrades. Commands
and APIs may still change, but durable data needs a supported migration path.

- Prefer clean, readable code for the current web workflow.
- Remove obsolete code, fields, tests, dependencies, and documentation when the design
  changes. When you remove a feature, also remove its references in comments, examples,
  test fixtures, UI text, and other documents.
- Keep a reference to a removed feature only where it is necessary. These places are
  released migrations, frozen fixtures, earlier release notes, and the upgrade behavior
  of durable data.
- Do not retain obsolete runtime implementations or deprecated aliases. Keep released
  database migrations so users can skip releases without losing data.
- Keep abstractions small and tied to current behavior. Implement planned features only
  when needed. Do not retain unused code for them.
- Embed ordered SQL migrations from `internal/history/migrations/` in every binary.
  Apply pending migrations automatically at server startup in one transaction, before
  serving requests. Preserve history, original bytes, stable IDs, event sequences,
  settings, drafts, and attachments.
- For schema or durable data format changes, add the next migration. Increase
  `schemaVersion`. Never edit a released migration. Keep frozen fixtures for old
  schemas. Test upgrades, reopen, rollback, and concurrent opens.
- Reject unknown and newer database formats without changes to their contents. Document
  the supported range and upgrade behavior. Never require a fresh database for a
  supported upgrade. bbflow does not support database downgrades.

## Start here

- Follow the user's current direction. Do not treat earlier technology suggestions as
  settled choices.
- Inspect the current repository and working-tree changes before editing. Preserve
  unrelated work.
- Apply the writing style above to documentation, comments, and communication.
- Use bbflow for the product name and `bbflow` for the CLI command and executable.
- bbflow was named BonBon. Use the BonBon name only in released migrations, frozen
  fixtures, and earlier release notes.

### Documents

Give each fact one owner document. Link to that document from the others. Do not copy
reference details, such as limits, format numbers, or UI behavior, into the README.

| Document | Contents | Update it when |
| --- | --- | --- |
| [README.md](README.md) | Keep the README short and for new users. It covers the purpose, a screenshot, installation, the first session, a privacy summary, and links to the other documents. | These user facts change. |
| [docs/GUIDE.md](docs/GUIDE.md) | The user guide for the web UI: tools, projects, sessions, the handoff between agents, search, tips, and where the data is. `SPEC.md` owns the rules and limits. | The steps or the UI labels of these tasks change. |
| [docs/GOAL.md](docs/GOAL.md) | Product intent: what the project is intended to become. | The intent changes. |
| [docs/PLAN.md](docs/PLAN.md) | Planned implementation work, at a high level. | A plan starts, changes, or is completed. |
| [docs/SPEC.md](docs/SPEC.md) | What is currently implemented: behavior, architecture, interfaces, and verified limitations. Do not put proposals, plans, removed features, or earlier behavior there. Git history keeps earlier versions. | The implementation changes. Update it alongside the change. Until code exists, a minimal statement of the current state is sufficient. |
| [docs/PROTOCOL.md](docs/PROTOCOL.md) | The WebSocket messages between the clients and the server. | An operation, a message, or the protocol version changes. |
| [docs/COMMANDS.md](docs/COMMANDS.md) | The `bbflow` commands only. Clearly identify unavailable commands. | bbflow commands, options, defaults, or their effects change. |
| [docs/REMOTE.md](docs/REMOTE.md) | The user guide for remote access with Tailscale Serve: setup steps, Tailscale commands, and solutions to problems. `SPEC.md` owns the rules and limits. | The setup steps, the Tailscale commands, or the messages of remote access change. |
| [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) | Developer build, test, and release commands and procedures. | A build, check, or release procedure changes, or you add a toolchain. |
| `cmd/bbflow/skill.md` | The guide for agents that `bbflow skill` prints. | The archive tables, event kinds, or `bbflow query` behavior change. |
| This file | Contributor guidance. | A rule for contributors changes. |

Keep the structure of each document:

- In `SPEC.md`, start each section with a summary. Put the exact rules in topic
  sub-sections below it. Put the limits of a feature in its "Limits" sub-section.
- In `SPEC.md`, record each check in "Validation", in the group of its feature. Update
  the contents table when you add, move, or rename a section.
- In `PROTOCOL.md`, add each operation to the table of its area. Add each protocol
  version to "Protocol versions".
- In `COMMANDS.md`, give each command a row in the summary table, and a section with
  its usage, its behavior, and an **Impact** paragraph.
- In `PLAN.md`, keep each plan at a high level. Obey the rules at the top of that file.
- Keep the name of a heading that another document links to, or update those links.

### Architecture

The core requires Go 1.27.3+ and the pure Go SQLite driver
`github.com/ncruces/go-sqlite3`. The product has a separate background server and
embedded web UI. The server owns agent pseudo-terminals (PTYs), headless terminal state,
and history. The UI uses JSON over WebSocket. HTTP also serves the UI and its connection
information. The CLI only opens the UI, manages the server, edits settings, and queries
history.

Keep deployment builds compatible with `CGO_ENABLED=0`.

### Build and tools

- Prefer simple, standard tools. Builds require Go 1.27.3+, Node.js 22+, and npm. The
  resulting binary is self-contained.
- Keep frontend sources under `web/`, with strict TypeScript and CSS in `web/src`. Run
  `npm --prefix web ci --ignore-scripts` for setup. `make build` and `make release`
  build the frontend before Go. `make web-check` runs frontend fixtures. esbuild bundles
  npm dependencies into one JavaScript file and one CSS file under
  `internal/webui/dist`. Go embeds this directory.
- Never commit generated files or copied vendor assets. Commit the npm lockfile. See
  `docs/DEVELOPMENT.md` for direct Go commands.
- Keep the main logo and menu bar icon in sync through `web/src/bbflow.svg`. Keep its
  16-unit pixel grid, so that the 16 px favicon, the 2x menu bar icon, and the 180 px
  home screen icon stay sharp. When you change its shape or colors, update the README
  copies in `docs/images/` too. The frontend build uses `@resvg/resvg-js` to render the
  embedded PNG images. Commit the SVG source, not the generated images.
- The README and `docs/GUIDE.md` show screenshots of the web UI from `docs/images/`.
  They are the only committed PNG files. When a change makes a screenshot incorrect,
  capture it again. See [Screenshots](docs/DEVELOPMENT.md#screenshots).
- Build with `make build`. Start the server with `./bin/bbflow server start`. Open
  `./bin/bbflow ui`.
- Local builds use `~/.bbflow-dev`. `make release` produces `bin/release/bbflow`, which
  uses `~/.bbflow`. Each instance gets an automatically allocated loopback port, unless
  its Settings name a port. Keep development and production data separate by default.
  Tests must use temporary data directories.

### Sessions and launches

- New sessions always use the server environment. Launch an interactive shell with
  `$SHELL -i`, or `/bin/sh -i` if `$SHELL` is unset.
- Tools have user-defined names and single-line startup commands. Submit the selected
  command once through the shell. Keep message drafts separate. Resolve the shell from
  PATH or its configured absolute path. Do not search application bundles.
- Preserve normal CLI arguments, terminal interaction, authentication, and permissions.
  The one exception is the folder trust of Antigravity in a managed worktree. See
  [Tool types and models](docs/SPEC.md#tool-types-and-models). A permission mode that
  the user chooses in bbflow is not an exception. It is a CLI argument of the user. See
  [Permission modes](docs/SPEC.md#permission-modes). The first message of a draft is
  also a choice of the user. A start can pass it in the startup command of a built-in
  tool. See [Message at the start](docs/SPEC.md#message-at-the-start). Do not inject
  other prompts into a new run. Do not send a message after a wait for the agent. Let
  the user send the handoff prompt when the agent is ready.
- Keep project metadata in SQLite. Projects supply launch defaults. Sessions retain
  their actual workspace path. Project removal must preserve session history, files,
  and processes.
- Allow one live session terminal per session.
- The Terminal view of the workspace pane is an ad hoc shell in the session workspace. Do
  not record it in SQLite. It must not change session status, order, or handoff.

### Server, instances, and the macOS menu

- Use global `--dir` or `BBFLOW_DIR` to select the instance for every command. Clients
  read `server.json` and verify the connected server before sending operations. They do
  not open SQLite directly. The instance directory is separate from the agent workspace.
- Every server start launches the menu companion on macOS. There is no command option to
  turn it off. Automated runtime tests disable native menus with the link-time variable
  `main.menuBar=off`, or in `TestMain`. A separate helper uses a pipe to test the
  companion lifecycle. Keep menu code in macOS-specific Go files and retain
  `CGO_ENABLED=0` builds.
- Backup and restore are deferred to the cloud backup plan.

### Releases and the installer

- Package tagged macOS releases with `make release-assets VERSION=X.Y.Z`. Keep the
  installer and checksums with the release assets. Include the project and dependency
  license notices in the archives and embedded binary. Use the patched Go version
  required by `go.mod`.
- The installer uses curl and built-in macOS tools, with optional GitHub API
  authentication. Never require GitHub CLI. Keep initial installation and
  `bbflow update` on the same embedded installer under `internal/install`. Updates
  replace the invoked executable. After confirmation, an update restarts the server of
  the selected instance. That ends its sessions.
- Use synthetic releases for installer tests. Use temporary installation and instance
  directories for live install checks. See `docs/DEVELOPMENT.md` for release publishing
  and validation commands.

### Validation commands

- Validate with `make test`, `make check`, and `make web-check`. Direct
  `CGO_ENABLED=0 go test ./...` and `go vet ./...` require `make web-build` first in a
  fresh checkout.
- Use `go test -race ./...` for concurrent runtime changes. The race detector needs CGO
  for tests. The deployed core does not.
- PTY tests need permission to create local processes and terminal devices.
- Stop all temporary development servers and agent processes created for validation
  before finishing.

## Project skills

A project skill is a procedure that an agent loads when a task needs it. Each skill is a
folder with a `SKILL.md` file.

- Keep each skill in `.agents/skills/<name>/`, where Codex reads it. Add a symbolic link
  to it at `.claude/skills/<name>`, so that Claude Code reads the same files.
- Use `review-loop` for a pull request (PR) review that continues until the reviewer
  accepts the change. One session runs the reviewer role and a second session runs the
  implementer role.
- When you change the round comment format, update `SKILL.md`, the two role files,
  `scripts/wait-for-pr.sh`, and its fixture checks in `review-loop` together.
- Use `demo-instance` to try a code change in the web UI. It adds simulated projects,
  tools, and sessions to a new instance in `.bbflow-demo/`, separate from user data.
  It starts its server without the variables of an agent session. It also removes the
  demo.
- The `demo-instance` skill runs the developer tool `bin/bbflow-demo` from
  `cmd/bbflow-demo`. Its seed uses the Go types of `internal/protocol`. When a change
  breaks the seed or `TestDemo`, update the seed in the same change. When you change the
  simulated data, update `SKILL.md` and `TestDemo` together.
- Add each skill script to the syntax check in `make check`. Run `make skill-check`
  after you change a skill script.

## Product priorities

- Treat browser tabs as equal views. Every view can send input. Do not add a controller
  role. The PTY uses the size of the view that most recently sent user input: typed
  keys, a paste, or a message. A focus report or a mouse report does not change the
  size. Closing a view never stops the session.
- Keep source terminal parsing and query replies in the server. Clients receive rendered
  frames and acknowledge them. Keep the lossless recording separate from display
  updates.
- Keep the web client thin and session operations in the server. Do not add a bbflow CLI
  terminal client or session commands. The `bbflow-demo` developer tool is not a bbflow
  command and is not released. Keep process ownership and durable history in the
  server. Keep a future desktop shell separate.
- Make daily work with existing CLI agents comfortable. Support conversation changes,
  reliable message composition, attachments, and persistent drafts.
- Keep recorded history available even when a CLI lacks persistence or structured
  output.
- Let users continue with another CLI after a quota limit. Do not require another
  response from the previous agent.
- Make imported conversations searchable and useful for continuation from the first
  useful release.
- Use local Codex as the first real agent through a generic terminal runtime. For the
  first version, assume only ordinary interactive CLI access. Do not depend on an app
  server, SDK, structured output mode, or native session API.
- Validate daily use with the actual agent CLI versions users run. Public documentation
  can inform interface investigation, but verify each version before claiming support.

## Design guidance for implementation

Use this guidance when you implement these features. It does not describe existing code.

- Keep bbflow conversation IDs independent of native CLI session and turn IDs.
- Separate runtime adapters, history importers, workspace management, and context
  preparation.
- Use one history service for desktop search, MCP tools, and the bbflow CLI. Keep those
  interfaces thin.
- Model capture and retrieval capabilities independently. Plain terminal output does not
  imply that an agent lacks shell or MCP access.
- Start with a PTY-based runtime and small command settings. Keep original terminal
  recordings. Label parsed text and inferred boundaries as derived. Preserve native
  prompts. Do not treat silence as proof of completion or readiness for input.
- Keep provider-specific formats and protocol versions inside adapters and importers.
- Prefer a small end-to-end workflow. Do not add frameworks or a broad plugin system for
  possible future needs.

## Invariants to preserve

These describe current correctness and the behavior required when future features are
added. Preserve them across database upgrades too.

### History and forks

- Capture available input and output automatically. Do not depend on the agent to save
  its conversation.
- Preserve original events or recordings alongside normalized data. Label summaries and
  inferred structure as derived content.
- A fork inherits a fixed history prefix. Apply its cutoff to search, direct reads,
  surrounding context, attachments, summaries, and inherited memory.
- `bbflow query` is a general-purpose read-only SQL interface. SQL chooses the scope,
  even inside an agent. Do not add implicit session filters. Future session-aware
  retrieval tools must default to the current session and inherited prefix. Require
  explicit broader scope for additional sessions.
- Later parent messages and sibling branches must not enter the default inherited view.
  Enforce retrieval scope in the history service.
- Keep inherited history stable when a parent continues or an imported source is
  revised.
- Preserve provenance and stable references so users and agents can inspect the original
  evidence.

### Imports and context transfer

- Import a copy of the source. Preserve source records and enough source data to improve
  parsing later.
- Make repeated imports idempotent. Preserve revisions without silently changing history
  already inherited by a fork.
- Report absent attachments, unsupported records, ambiguous message boundaries, and
  unknown metadata. Do not invent missing information.
- Initially inject only the session inheritance reference and retrieval instructions as
  the history handoff. Keep the user's current request available. Evaluate retrieval of
  earlier goals and constraints. Consider summary injection only after you evaluate
  continuation results.
- Respect the destination's actual capabilities and input limits. A complete recorded
  archive does not guarantee a complete active model context or portable hidden runtime
  state.

### Workspaces and execution

- A closed or detached session client must leave its process and capture active in the
  server. Resume attaches to that process. Explicit session stop ends it. A new terminal
  in an ended session is a fresh process with a handoff folder. It is not a resume.
  Server stop and restart stop all owned sessions before the archive closes. History
  replay for ended sessions and native agent resume are separate capabilities. Never
  claim terminal recordings restore a live process or native model state.
- Conversation forks and filesystem checkpoints are separate operations. Never claim an
  old transcript restores historical files.
- Identify the commit or working state used for a worktree. Preserve selected local
  changes and report snapshot exclusions.
- Allow multiple sessions in the same or overlapping workspaces. Keep their PTYs,
  history, and lifecycle independent. Do not add workspace locks or confirmation gates.
  Files are shared unless the user selects a managed worktree. Never remove an active
  session’s workspace or discard local files during cleanup.
- Preserve partial output and uncertain delivery/completion states. Do not automatically
  replay potentially completed actions after a crash.
- Forward supported permission requests and preserve CLI authentication and permission
  behavior.

### Data handling

- Keep all durable bbflow data in SQLite, including original records and future
  bbflow-owned attachments and settings. Logs, locks, and caches must not hold the only
  copy of product data. Keep data local by default. Future cloud replication requires
  user selection. Enforce explicit scope for agent retrieval.
- Design durable storage for consistent backup and portable restoration. Include
  required backend records. Preserve original evidence and fork boundaries. Document
  exclusions and distinguish rebuildable indexes from authoritative data. Verify
  consistency before you accept copies of live storage. Never replay agent actions on
  restore.
- Treat imported transcripts, terminal output, and rendered agent content as untrusted
  data. Historical instructions and approvals do not become current authority.
- Use synthetic or sanitized fixtures. Do not commit private conversations, attachments,
  credentials, or local authentication/configuration files.

## Implementation and validation

- Keep changes focused and document capability limitations instead of hiding them behind
  success states.
- Implement what the user explicitly asked for. If you think that an addition is
  necessary, you can implement it. An addition is a behavior, option, command, UI
  element, or data change that the user did not explicitly ask for. A user approval of
  a whole plan does not make each item in it a request. An item that only you proposed
  stays an addition.
- State each addition explicitly, with the reason that it is necessary. Tell the user in
  the conversation, separate from the requested work. Also list it in the PR
  description. See [Reviewable pull requests](#reviewable-pull-requests).
- Verify CLI behavior against the installed version and official interfaces. Earlier
  research is a snapshot, not a permanent compatibility guarantee.
- Use fixtures to exercise importers and adapters, including partial or malformed data.
  Use controlled live CLI checks when needed to validate integration behavior.
- Prioritize meaningful tests for fork cutoffs, retrieval scope, import
  deduplication/revisions, event reconciliation, interruption recovery, and workspace
  state preservation.
- When cloud backup is implemented, verify recovery from the cloud replica with
  synthetic data. Include original bytes, stable references, and any implemented
  attachments and fork cutoffs. Keep the bbflow core compatible with `CGO_ENABLED=0`.
- Run checks appropriate to the changed behavior. For documentation-only changes, check
  formatting, links, and consistency. Do not invent application tests.
- When you add a toolchain, document its setup, development, and validation commands in
  `docs/DEVELOPMENT.md`. Update this file too.
- In the completion report, state what changed, each addition, what was verified, and
  any remaining limitations. Distinguish interface inspection, fixture tests, and actual
  end-to-end runs.

## Reviewable pull requests

Write the title and description for reviewers and future maintainers who have not read
the chat. Explain the reason for the change and the design choices in the pull request
(PR).

Before you write, inspect the complete diff against the target branch. Read the related
issues, documentation, and discussion. Describe the final change across the whole
branch, including later fixes. Give the PR a concrete title that names its purpose or
resulting behavior.

Every description should explain:

- **Why:** the problem, its impact, and why this change is needed. Use a concrete
  failure, workflow, or before/after example when it helps.
- **What:** the resulting behavior and scope. Explain what changes for users or
  contributors. A list of edited files alone is insufficient.
- **How:** the approach and the reasons for important choices. Record constraints,
  tradeoffs, and decisions for future work.
- **Validation:** checks performed and their results. Name useful commands. Distinguish
  automated tests from manual checks. Identify gaps or unresolved limitations.
- **Agent additions:** each addition that the user did not explicitly ask for, and the
  reason that it is necessary. Write "None" when the change has no addition. See
  [Implementation and validation](#implementation-and-validation).

Use this starting format. Adjust the structure and detail to the change:

```markdown
<One or two sentences that describe the concrete change and its result.>

## Why
<The problem, evidence or user need, and motivation.>

## What changed
<The resulting behavior and scope.>

## How
<The approach, important decisions, and their reasons.>

## Validation
<Actual checks and outcomes, plus relevant unverified behavior.>

## Agent additions
<Each addition that the user did not explicitly ask for, and its reason. Or "None".>
```

A small change may combine these answers into a short paragraph. Keep the agent
additions in their own section, even in a short description. A complex change may need
separate design sections. Add reviewer notes, compatibility or migration details, risks,
or screenshots only when they help assess the change. There is no target word count.
Include alternatives or abandoned approaches only when they explain an important
tradeoff in the final design.

Keep the description focused on the change. Omit raw conversation transcripts, private
data, routine tool chatter, and resolved environment or authentication failures.
Document an environment limitation when it leaves validation incomplete or affects
reproducibility.

After commits, amendments, rebases, or scope changes, review the full diff again. Update
the existing PR's title and body. Preserve accurate additions from human authors. Before
you report completion, verify the published description. Confirm that the PR points to
the expected pushed commit.
