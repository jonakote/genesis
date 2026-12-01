# Genesis — Archive Format Spec (`.gnx`) v0.1 (Draft)

> Status: Portable archive scope is specified for M10. M0 storage and M1
> identity decisions are resolved (`01`/`04`); account credentials, sessions,
> identities, and membership state are intentionally outside `.gnx`. Org
> archive import is additive and remaps identifiers; the instance disaster-
> recovery snapshot is a separate M11 protected format (`02` §9 item 1). Archive
> resource/safety tests remain an M10 implementation gate.

## 1. Container

A `.gnx` file is a **zip archive**, uncompressed-stored for the
already-compressed subdirectories under `knowledge/skills/*/assets/`
(avoid double-compressing binaries) and deflated elsewhere. No custom
binary format — a `.gnx` is openable with any zip tool for inspection,
which matters for trust (nothing hidden, nothing proprietary).

```
<org>-<scope>-<timestamp>.gnx
├── manifest.json
├── org/
│   ├── org.yaml                  # from config.yaml, credentials stripped
│   └── workers.json               # from the workers table — config_json
│                                   #   has credential_ref strings, never
│                                   #   resolved secret values
├── knowledge/
│   ├── memory/*.md                 # direct copy of memory/ (03 §3.1)
│   ├── skills/<slug>/...           # direct copy of skills/ (03 §3.2)
│   └── steering/*.md               # direct copy of steering/ (03 §3.4)
├── tasks/
│   ├── graphs.json                 # task_graphs table dump
│   ├── nodes.json                  # task_nodes table dump
│   ├── specs/<task_node_id>/...    # direct copy of specs/ (03 §3.3),
│   │                                #   only for nodes included in scope
│   ├── conductor_runs.json
│   ├── conductor_work_items.json
│   ├── sessions.json
│   ├── messages.jsonl              # one JSON object per line, not one
│   │                                #   big array — streamable on both ends
│   └── audit_log.jsonl
└── hooks.json                      # hooks table dump
```

No `artifacts/` directory in v1 — see §5.1 for why, this is a
deliberate scope cut, not an oversight carried over from `01`'s sketch.

## 2. `manifest.json`

```json
{
  "format_version": "1.0",
  "genesis_version": "0.1.0-planning",
  "export_scope": "org",
  "org_id": "org_abc123",
  "project_filter": null,
  "include_org_level": true,
  "include_full_audit_log": false,
  "exported_at": "2026-11-30T12:00:00Z",
  "source_instance_fingerprint": "sha256:...",
  "content_inventory": {
    "workers": 4,
    "task_graphs": 2,
    "memory_files": 6,
    "skills": 3,
    "sessions": 11,
    "files": [
      { "path": "org/org.yaml", "size_bytes": 2048, "sha256": "..." }
    ]
  }
}
```

`format_version` is versioned **independently of `genesis_version`** —
the archive format itself needs its own compatibility contract so a
future Genesis release can still read an old `.gnx` without requiring
the format to have changed in lockstep with every app release.

## 3. Secrets Policy (non-negotiable, per `01` §7)

`org/workers.json` never contains a resolved secret. Each worker's
`config_json` is rewritten on export: any field that pointed at a
`credentials/*.yaml` file (`03` §3.6) is replaced with a
`credential_ref` string (the provider+alias, not the file, not the
value). Import does **not** try to recreate the credential — it
re-links `credential_ref` against whatever the *importing* org already
has under its own `credentials/`, and if nothing matches, the imported
worker lands in a `needs_credential` state surfaced to the user rather
than silently broken or (worse) blocked entirely. The exporter has no
code path that can emit a secret — this is enforced by construction
(the exporter only ever reads `config_json`, never opens
`credentials/`), not by a redaction pass that could be forgotten.

## 4. Partial Export/Import

`export_scope` is one of:
- **`org`** — one org's portable content. The manifest's `org_id` records
  the source org; import creates or targets a destination org and remaps
  entity IDs.
- **`project`** — one project within an org (Paperclip's "Ready-Made
  Teams" use case: share a reusable setup without exporting the whole
  org's knowledge base). Filters `task_graphs`/`task_nodes` by
  `project_slug` (`03`'s schema fix). **Resolved:** a project export
  includes org-level memory/skills/steering **by default**
  (the project likely depends on shared context, and a template
  that's silently missing it is a worse failure mode than one that's
  slightly broader than strictly necessary) — but the export flow
  exposes an explicit toggle (`include_org_level: bool` in the export
  request, recorded in `manifest.json`) to go strict project-only when
  the user wants a narrower share. Not hardcoded either way.

A whole-instance `.gnx` scope is **deferred**: v1 `.gnx` is org/project
portable interchange, not account or disaster-recovery transport. The M11
instance recovery snapshot preserves identity and org IDs and is a separate,
protected recovery format (`02` §9 item 1); it is never imported additively.

## 5. Import Semantics

Import is **additive, never overwriting**, matching the project's
earlier stance on memory-file drift (`03` §5.2 — refuse-and-surface,
never silently merge or clobber) — and **best-effort**: everything
that maps cleanly is imported immediately; anything that doesn't
(name collisions, unresolved credentials, a format-version mismatch on
a specific field, a memory file that would overflow the target's char
budget) is never silently dropped or silently guessed at — it becomes
a reviewable task, not an error that kills the whole import:

- Every imported entity gets a **newly minted ID** in the target org;
  internal references (e.g. `task_nodes.worker_id`) are rewritten to
  the new IDs during import, not reused from the source archive.
- **Memory files are replayed through the normal memory-write path**
  (one `add` operation per entry), not bulk-copied over the target's
  existing file. An entry that would overflow the target's char budget
  doesn't fail the whole import — it's held back and added to the
  Import Review graph (§5.1) instead.
- **Skills, specs, steering docs** are copied as new directories
  (`<slug>-imported-<n>` on a name collision) rather than overwriting
  an existing skill of the same name — an admin can review and merge
  manually; Genesis won't guess that two same-named skills are "the
  same skill."
- Workers land with `credential_ref`s unresolved until the importing
  user supplies matching credentials (§3) — never auto-wired to a
  same-named credential already present, since that would be exactly
  the kind of silent, unverified linking the secrets policy exists to
  prevent.

### 5.1 Unresolved items become a real task graph, not an import wizard

Every import run that produces anything it couldn't cleanly map spins
up a dedicated **"Import Review" task graph** in the target org — one
`human_approval` node per unresolved item (a skill collision, an
unresolved credential, a held-back memory entry, a field that didn't
map across a `format_version` difference). This reuses the task-graph/
approval machinery that already exists rather than building a
separate one-off review UI just for imports.

**Agent-assisted review is supported but never auto-applies.** A
worker can optionally be assigned to any of these nodes to *propose* a
resolution — e.g. "these two skills look functionally identical,
suggest merging the imported one into the existing one" — but the
node still requires human approval before anything is actually
applied. This keeps import consistent with the project's standing
anti-silent-merge principle (`03` §5.2): an agent's judgment call on
an ambiguous merge is exactly the kind of decision that gets a
proposal and an approval gate, never a silent auto-apply, same as
every other human-approval node in the system.

## 5.2 Artifacts: deliberately not a blob store in v1

`01`'s original sketch described an `artifacts/` directory holding
"files/documents produced by workers." Checked against the actual v1
scope (adapters-only, `02` §5) and the concrete schema (`03` §2): v1
workers are CLI/ACP agents operating on the user's own project
directories (e.g. a git repo) — the real work product already lives
there, under the user's own version control, not inside Genesis's
org-scoped storage. Genesis doesn't need to duplicate that into a blob
store for v1. What the audit log and task nodes actually capture is
**references** — file paths, git commit SHAs, PR URLs — in
`audit_log.details_json` / `task_nodes.checkpoint_json`, not file
contents. A real artifact blob store (for a v2 native runtime that
might produce outputs with no external repo to live in) is deferred,
tracked in §5.2.

Every import runs through a bounded, staged validation pipeline before
mutating the live org:

1. Enforce configured limits for compressed archive bytes, cumulative
   expanded bytes, entry count, per-entry bytes, manifest/metadata size,
   and individual JSONL record size. Each configured limit must have an
   absolute application-level ceiling that operators cannot raise past.
   Reject integer overflows and declared sizes inconsistent with actual
   streamed sizes; never trust ZIP central-directory sizes alone.
2. Accept only supported regular-file entries and documented ZIP methods.
   Reject encrypted entries, symlinks, non-regular file types, duplicate
   normalized paths, absolute paths, drive-letter paths, NULs, and any
   path that escapes the staging root after canonicalization. Enforce
   limits while streaming, not just by pre-scanning metadata.
3. Parse the complete manifest and every record with strict schema and
   size bounds; verify the inventory/checksums before applying any data.
   Store extracted content in a newly-created, isolated staging area,
   never directly in the live org tree.
4. Build and validate the import plan (including references, scope,
   collisions, and review nodes); only then apply it through the normal
   transactional store/file-write paths. Before apply begins, validation
   failures must leave the live org unchanged. Because SQLite rows and
   filesystem files cannot share one ACID transaction, the apply phase
   must use a per-org import lock and durable import journal; startup
   recovery must detect and safely finish or compensate an interrupted
   import before the org becomes writable. Do not claim cross-store
   atomicity without proving this protocol. Require authorization and
   record the import in the audit trail.

`content_inventory.files` records normalized archive path, exact
uncompressed size, and SHA-256 digest for every file payload. Check the
path set, counts, sizes, and digests before apply. Digests detect
corruption or mismatch; they do not authenticate the source or make an
untrusted archive safe. Archive content remains untrusted input and is
never executed as part of import.

**Initial v1 limits** (operators may lower/raise defaults only up to the
non-configurable hard ceiling; calibrate defaults against representative
archives before implementation freezes them):

| Resource | Default | Hard ceiling |
|---|---:|---:|
| Compressed archive | 512 MiB | 2 GiB |
| Total streamed expanded bytes | 2 GiB | 8 GiB |
| Entry count | 20,000 | 100,000 |
| Single expanded entry | 256 MiB | 2 GiB |
| `manifest.json` | 2 MiB | 16 MiB |
| JSONL record | 8 MiB | 64 MiB |
| Per-entry compression ratio | 200:1 | 1,000:1 |

Archive export uses the same hard ceilings. If export content would exceed
a configured limit, fail the export with a clear reason and leave no
partial archive marked valid; users may reduce scope/configure within the
hard ceiling and retry. Restore of any produced archive must remain within
the import ceilings.

The total expanded-byte and single-entry caps are the primary resource
bounds; ratio limits add defense-in-depth and may be tuned downward if
real archives allow. Enforce limits while streaming, reserve/check
staging disk space before extraction, use bounded-memory parsing, and
permit only one active import per instance in v1. The archive format
excludes large artifact blobs, so no unbounded file is required. Before
release, fixture tests must cover each default and hard-ceiling boundary,
including near-limit compressed inputs and highly compressible data.

These controls address ZIP Slip, symlink, duplicate-entry, malformed-input,
and decompression-bomb risks described in the [OWASP File Upload Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html)
and [OWASP WSTG archive traversal tests](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/10-Business_Logic/09-Upload_of_Malicious_Files).

## 6. Format-Version Compatibility

**Resolved:** best-effort, same philosophy as import generally (§5) —
never a hard reject. On a `format_version` mismatch, the importer maps
every field it recognizes normally; anything it can't map (a field
added in a newer format version, a field renamed/removed since an
older one) becomes its own node in the same Import Review graph (§5.1)
rather than failing the whole import. A version mismatch is just
another category of "couldn't map cleanly," not a special case with
its own error path.

## 7. Open Questions From This Pass

1. ~~**Exact per-table filter query for `project`-scope export**~~ —
   **resolved: user-configurable, same pattern as `include_org_level`
   (§4).** Add a second export-time toggle, `include_full_audit_log:
   bool` (default `false` — scoped to just the exported task nodes'
   audit entries). With it off, `audit_log.jsonl` only carries entries
   whose `task_node_id` is in the exported `task_nodes` set; with it
   on, the full org-level audit log ships regardless of scope. Both
   toggles are recorded in `manifest.json` so an import can tell what
   was deliberately excluded vs. simply didn't exist.
2. **Artifact blob storage is out of scope for v1, by design** (§5.2),
   but will need its own design once the v2 native runtime exists and
   might produce outputs with nowhere external to live — not urgent
   now, flagged so it isn't forgotten later.
3. ~~**Import Review graph lifecycle isn't specified**~~ — **resolved,
   no new concept needed:** it's not a special case. It's a task graph
   like any other, and `task_graphs.status` (`03` §2.1) already has a
   normal `active`→`done` lifecycle — once every `human_approval` node
   in it is resolved, the graph flips to `done` the same way any other
   graph finishes. It isn't deleted and doesn't need a bespoke
   "archived" state invented just for imports; it stays in the normal
   task-graph list and audit trail, which is more useful than hiding
   it, since it's a durable record of what the import needed cleanup
   for.
4. **Archive import threat model — resolved at the policy level:** validate
   the whole archive in bounded staging; enforce configurable limits
   within hard ceilings; reject traversal/symlinks/duplicates/unsupported
   entries; check inventory and hashes; and use a journaled per-org apply
   protocol because DB and files do not share an ACID transaction (§5).
   Numeric defaults require representative archive fixtures and are a
   pre-release validation gate, not an open security-policy choice.
