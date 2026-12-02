# bbflow plans

This file lists planned work at a high level. [SPEC.md](SPEC.md) describes implemented
behavior, [GOAL.md](GOAL.md) describes the intent of the project, and
[AGENTS.md](../AGENTS.md#invariants-to-preserve) lists the invariants that every plan
must preserve.

Follow these rules when you change this file:

- Give the purpose, the scope, and the open decisions of each plan. Leave out
  implementation steps, detailed designs, and check lists, because the detailed
  research happens when the implementation starts.
- In each implementation commit, remove the completed items.
- For a partially completed item, describe only the remaining work.

## Overview

| Plan | Status |
| --- | --- |
| [Custom context](#custom-context) | Deferred |
| [Session forks](#session-forks) | Future possibility |
| [Compact storage of ended terminals](#compact-storage-of-ended-terminals) | Planned |
| [Cloud backup](#cloud-backup) | Planned |

## Custom context

Status: deferred. Let the user add, edit, and apply custom context to projects and
sessions. Today bbflow neither inserts context nor delivers it automatically.

- Saved context lives in SQLite.
- The user sees the selected context and its scope before bbflow applies it.
- Context is delivered only through interfaces that the agent supports.
- The feature includes guidance for searches across sessions with `bbflow query`.

The scope and the interface are still open.

## Session forks

Status: future possibility. Let the user select a point in the middle of a session and
continue from that point in a new session, while the original session stays available
and can continue independently. For example, a user could fork after an early design
discussion to try another approach, without carrying the later implementation
discussion into the fork.

- The fork inherits history only up to the selected point. Later messages of the source
  session, and of other forks, never enter it.
- A fork changes no files. It neither restores old workspace files nor creates a
  worktree.
- A fork starts a new agent or uses a verified native agent capability. It never
  replays recorded input.

How the user selects the point is still open. Terminal events are chunks, so they do
not reliably identify message or turn boundaries.

## Compact storage of ended terminals

Status: planned. Store the recorded output of an ended terminal in a few compressed
rows, in place of one row for each chunk of output. The archive keeps every original
byte. Today most of the database file is the overhead of small rows, and screen redraws
repeat most of the output. In one measured archive of 1.0 GB, 2.3 million output rows
held 244 MB of bytes. In compressed blocks of 64 KiB, these bytes took about 17 MB. A
smaller file also helps the [cloud backup](#cloud-backup).

- Compaction is lossless. The archive can give back each original event: its bytes, its
  sequence number, its time, and its quiet flag.
- A live terminal records as it does today. Compaction starts after the terminal ends.
  After an upgrade, the server compacts the earlier terminals in the background.
- The server compares the compressed copy with the original bytes before it removes the
  original rows.
- Replay of an earlier terminal, the [row log](SPEC.md#row-log), the session order, and
  the storage report read both forms.
- The derived text of the output events of a compacted terminal goes away. The row log
  has the text for search.
- The core stays compatible with `CGO_ENABLED=0`.

Still open:

- How `bbflow query` reads the output of a compacted terminal: only through the row
  log, or also through a function that expands the compressed rows.
- When the database file gets smaller. SQLite frees pages inside the file, and returns
  them to the system only on request.
- Whether input events and saved final screens use the same storage.
- Whether a terminal that runs for days compacts its older output before it ends.

A rule that deletes the original output of old terminals is outside this plan. It would
change the invariant that the original bytes stay.

## Cloud backup

Status: planned. Replicate the SQLite database of an instance to cloud storage, and let
the user recover that database on a new installation. A local export or backup-file
workflow is outside this plan.

- The backup holds the SQLite database, which contains all durable bbflow data.
  Workspace files, provider-managed credentials, running processes, logs, and caches
  are outside the backup.
- Cloud replication stays off until the user turns it on.
- Recording continues when cloud access fails.
- Recovery starts no agents and replays no recorded input.
- Development and production replicas stay separate.

The candidate is [Litestream](https://litestream.io/), or a similar SQLite replication
tool, running as a separate process. No tool has been selected or tested yet.

Still open: the replication tool, the cloud backend, credentials, retention, and which
process owns replication.
