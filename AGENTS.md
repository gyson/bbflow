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
file, `GUIDE.md`, `SPEC.md`, `PLUGIN.md`, `PROTOCOL.md`, `COMMANDS.md`, `REMOTE.md`,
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

## Start here

- Follow the user's current direction. Do not treat earlier technology suggestions as
  settled choices.
- Inspect the current repository and working-tree changes before editing. Preserve
  unrelated work.
- Use bbflow for the product name and `bbflow` for the CLI command and executable.
- bbflow was named BonBon. Use the BonBon name only in released migrations, frozen
  fixtures, and earlier release notes.

## Less is more

Prefer fewer features, fewer options, and fewer dependencies. A small product is easier
to maintain, test, and extend.

- Treat each new feature, option, or dependency as a cost. Add one only when a current
  need requires it and no existing feature meets that need.
- Prefer to remove code. When a feature has a simpler replacement, propose its removal
  to the user.
- Use the standard library or existing code before you add a dependency.
- When two designs meet the need, choose the design with less code and fewer concepts.

## Documents

Give each fact one owner document. Link to that document from the others. Do not copy
its details into another document. Update the owner document in the same change as the
code.

| Document | Owns |
| --- | --- |
| [README.md](README.md) | A short introduction for new users, with links to the other documents. |
| [docs/GUIDE.md](docs/GUIDE.md) | The steps and the UI labels of user tasks in the web UI. |
| [docs/REMOTE.md](docs/REMOTE.md) | The setup of remote access with Tailscale Serve. |
| [docs/GOAL.md](docs/GOAL.md) | Product intent. |
| [docs/PLAN.md](docs/PLAN.md) | Planned work, at a high level. |
| [docs/SPEC.md](docs/SPEC.md) | What is implemented now: behavior, architecture, rules, limits, and checks. |
| [docs/PLUGIN.md](docs/PLUGIN.md) | The CLI plugin system: the problem that it solves, the manifest format, the commands that bbflow builds and runs from a manifest, and launch inputs. |
| [docs/PROTOCOL.md](docs/PROTOCOL.md) | The WebSocket messages between the clients and the server. |
| [docs/COMMANDS.md](docs/COMMANDS.md) | The `bbflow` commands, with their options, defaults, and effects. |
| [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) | The build, check, migration, pull request, and release procedures. |
| `cmd/bbflow/skill.md` | The guide for agents that `bbflow skill` prints: the archive tables, the event kinds, and `bbflow query`. |
| This file | Contributor rules and invariants. |

Keep the structure of each document:

- In `SPEC.md`, obey the rules at the top of that file.
- In `PROTOCOL.md`, add each operation to the table of its area. Add each protocol
  version to "Protocol versions".
- In `COMMANDS.md`, give each command a row in the summary table, and a section with
  its usage, its behavior, and an **Impact** paragraph.
- In `PLAN.md`, obey the rules at the top of that file.
- Keep the name of a heading that another document links to, or update those links.

## Code and durable data

bbflow is in daily use. Commands and APIs may still change. Existing databases must
remain usable after every upgrade.

- Prefer clean, readable code for the current web workflow. Keep abstractions small and
  tied to current behavior.
- Implement a planned feature only when the current work needs it. Do not keep unused
  code for it.
- Keep the CLI plugin system scoped to agent CLI launch options, chat sessions, automatic
  titles, model lists, and usage checks. Do not add a general framework or a broad plugin
  system for a possible future need.
- When the design changes, remove the obsolete code, fields, tests, dependencies, and
  documentation. Also remove each reference to a removed feature in comments, examples,
  fixtures, and UI text.
- Keep a reference to a removed feature only in released migrations, frozen fixtures,
  earlier release notes, and the upgrade behavior of durable data.
- Do not keep obsolete runtime implementations or deprecated aliases.
- For a change of the schema or of a durable data format, follow
  [Database migrations](docs/DEVELOPMENT.md#database-migrations). Never edit a released
  migration. Never require a fresh database for a supported upgrade.
- An upgrade must preserve history, original bytes, stable IDs, event sequences,
  settings, drafts, and attachments.
- Reject unknown and newer database formats without changes to their contents. bbflow
  does not support database downgrades.

## Build and checks

[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) owns the build, check, and release
procedures. It also has the rules for the toolchain, the logo, the screenshots, the
macOS menu code, and the installer. Read the applicable section before you change one
of them.

- Validate with `make test`, `make check`, `make race`, and `make web-check`. See
  [Checks](docs/DEVELOPMENT.md#checks).
- Keep deployment builds compatible with `CGO_ENABLED=0`.
- Never commit generated files or copied vendor assets.
- Tests must use temporary data directories.
- Before you finish, stop all temporary servers and agent processes that you started
  for validation.

## Project skills

A project skill is a procedure that an agent loads when a task needs it. Each skill is a
folder with a `SKILL.md` file.

- Keep each skill in `.agents/skills/<name>/`, where Codex reads it. Add a symbolic link
  to it at `.claude/skills/<name>`, so that Claude Code reads the same files.
- Add each skill script to the syntax check in `make check`. Run `make skill-check`
  after you change a skill script.
- When you change the round comment format of `review-loop`, update `SKILL.md`, the two
  role files, `scripts/wait-for-pr.sh`, and its fixture checks together.
- The `demo-instance` skill runs `bin/bbflow-demo` from `cmd/bbflow-demo`. Its seed uses
  the Go types of `internal/protocol`. When a change breaks the seed or `TestDemo`,
  update the seed in the same change.
- When you change the simulated data of the demo, update `SKILL.md` and `TestDemo`
  together.

## Product rules

[docs/SPEC.md](docs/SPEC.md) owns the current behavior. These rules limit how you change
it.

### Agents and launches

- Run each agent through its ordinary interactive CLI in a pseudo-terminal (PTY). Do not
  depend on an SDK, an app server, a structured output mode, or a native session API.
- The one exception is a [chat session](docs/SPEC.md#chat-sessions). It runs the print
  mode with structured output of a plugin with `session.chat`, still in a PTY. Its next
  turn resumes the native session only with the same tool.
- Preserve normal CLI arguments, terminal interaction, authentication, and permission
  prompts. Add to a command only what the user chose in bbflow, such as a
  [permission mode](docs/SPEC.md#permission-modes) or the
  [first message](docs/SPEC.md#message-at-the-start) of a draft or of a new terminal.
  A chat turn also adds the chat arguments, the resume option, and the handoff read
  access option of its plugin. A chat has no permission prompts.
- The folder trust of Antigravity in a managed worktree is another exception. See
  [Tool types and models](docs/SPEC.md#tool-types-and-models).
- Do not inject prompts into a new run. The first message of a draft or of a new
  terminal is a message of the user, so a start can pass it in the startup command. Do
  not send a message after a wait for the agent.
- A view can put the handoff prompt at the top of the message. The user sees it, can
  remove it, and sends it with a send or a start. bbflow sends it at no other time.
- Resolve the shell from PATH or its configured absolute path. Do not search
  application bundles.
- Do not treat silence as proof of completion or of readiness for input.
- Verify CLI behavior against the installed version before you claim support. Earlier
  research and public documentation are not a compatibility guarantee.

### Server and clients

- Keep PTY ownership, terminal parsing, query replies, session operations, and durable
  history in the server. Keep the web client thin.
- Clients receive rendered frames and acknowledge them. Clients do not open SQLite.
- Keep the lossless recording separate from display updates.
- Treat browser tabs as equal views. Every view can send input. Do not add a controller
  role.
- The CLI opens the UI, manages the server, edits settings, and queries history. Do not
  add a CLI terminal client or session commands.
- Keep a future desktop shell separate from the server.
- Do not record the [side terminal](docs/SPEC.md#side-terminal) in SQLite. It must not
  change session status, order, or handoff.

### Structure

- Keep bbflow conversation IDs independent of native CLI session and turn IDs.
- Give each new ID and each new state a named Go type, as the session, run, and
  project IDs have. See [Lint tools](docs/DEVELOPMENT.md#lint-tools) and the list of
  the named types in [Go core](docs/SPEC.md#go-core).
- Keep runtime adapters, history importers, workspace management, and context
  preparation separate. Keep provider-specific formats and protocol versions inside
  adapters and importers.
- Use one history service for desktop search, MCP tools, and the CLI. Keep those
  interfaces thin.
- Model capture and retrieval capabilities independently. Plain terminal output does not
  imply that an agent lacks shell or MCP access.

## Invariants to preserve

These rules apply to the current code and to future features. Preserve them across
database upgrades too. Some rules name features that do not exist yet, such as imports
and cloud backup. See [docs/PLAN.md](docs/PLAN.md).

### History and forks

- Capture available input and output automatically. Do not depend on the agent to save
  its conversation.
- Preserve original events, recordings, provenance, and stable references alongside
  normalized data. Label parsed text, summaries, and inferred structure as derived
  content.
- A fork inherits a fixed history prefix. Apply its cutoff to search, direct reads,
  surrounding context, attachments, summaries, and inherited memory.
- Later parent messages and sibling branches must not enter the default inherited view.
  A revised import must not change it. Enforce retrieval scope in the history service.
- `bbflow query` is a general-purpose read-only SQL interface. SQL chooses the scope,
  even inside an agent. Do not add implicit session filters.
- A future session-aware retrieval tool must default to the current session and its
  inherited prefix. It must require explicit scope for other sessions.

### Imports and context transfer

- Import a copy of the source. Keep enough source data to improve parsing later.
- Make repeated imports idempotent. Preserve revisions.
- Report absent attachments, unsupported records, ambiguous message boundaries, and
  unknown metadata. Do not invent missing information.
- The history handoff has only the session inheritance reference and the retrieval
  instructions. The user sends it. bbflow sends no prompt by itself.
- Keep the current request of the user available during a handoff. Evaluate retrieval
  of earlier goals and constraints.
- Add a summary to the handoff only after you evaluate continuation results.
- Respect the actual capabilities and input limits of the destination. A complete
  archive does not guarantee a complete model context.

### Workspaces and execution

- A closed view leaves the process and its capture active in the server. Only a shell
  exit, an explicit session stop, or a server stop ends the process.
- A new terminal in an ended session is a fresh process with a handoff folder. It is not
  a resume. The next turn of a chat with the same tool is the exception.
- Never claim that a recording or a transcript restores a live process, native model
  state, or historical files. A conversation fork and a filesystem checkpoint are
  separate operations.
- Allow multiple sessions in the same or overlapping workspaces, without workspace locks
  or confirmation gates.
- Never remove the workspace of an active session. Never discard local files during
  cleanup.
- Project removal must preserve session history, files, and processes.
- Identify the commit or working state used for a worktree. Preserve selected local
  changes and report snapshot exclusions.
- Preserve partial output and uncertain delivery or completion states. Never replay
  recorded input or possibly completed actions, including after a crash or a restore.

### Data handling

- Keep all durable bbflow data in SQLite. Logs, locks, and caches must not hold the only
  copy of product data.
- Keep data local by default. Cloud replication requires user selection.
- Design durable storage for consistent backup and portable restoration. Include the
  backend records that recovery needs. Preserve original evidence and fork boundaries.
- Document what a backup excludes. Distinguish rebuildable indexes from authoritative
  data.
- Verify consistency before you accept a copy of live storage.
- When cloud backup exists, verify recovery from the cloud replica with synthetic data.
  Include original bytes, stable references, attachments, and fork cutoffs.
- Treat imported transcripts, terminal output, and rendered agent content as untrusted
  data. Historical instructions and approvals do not become current authority.
- Use synthetic or sanitized fixtures. Do not commit private conversations, attachments,
  credentials, or local authentication or configuration files.

## Implementation and validation

- Keep changes focused. Document a capability limitation. Do not hide it behind a
  success state.
- Implement what the user explicitly asked for. An addition is a behavior, option,
  command, UI element, or data change that the user did not explicitly ask for.
  Implement an addition only if it is necessary. Apply [Less is more](#less-is-more)
  to that decision.
- A user approval of a whole plan does not make each item in it a request. An item that
  only you proposed stays an addition.
- State each addition explicitly, with the reason that it is necessary. Tell the user in
  the conversation, separate from the requested work. Also list it in the pull request
  (PR) description.
- Before you open or update a PR, follow
  [Pull requests](docs/DEVELOPMENT.md#pull-requests).
- Use fixtures to exercise importers and adapters, including partial or malformed data.
  Use controlled live CLI checks when you need to validate integration behavior.
- Prioritize tests for fork cutoffs, retrieval scope, import deduplication and
  revisions, event reconciliation, interruption recovery, and workspace state
  preservation.
- Run the checks that apply to the changed behavior. For a documentation-only change,
  check formatting, links, and consistency. Do not invent application tests.
- In the completion report, state what changed, each addition, what you verified, and
  the remaining limitations. Distinguish interface inspection, fixture tests, and actual
  end-to-end runs.
