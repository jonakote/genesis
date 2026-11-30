# Genesis — Archive Format Spec (`.gnx`) v0.1 (Draft)

> Status: **Planning only — no code yet.** Builds on `01-vision-and-
> high-level-plan.md` §7 (the original sketch: zip container, manifest,
> secrets-excluded, partial export) and `03-data-model.md` §1-§2 (the
> concrete per-org file layout and SQLite schema this format actually
> has to serialize). This doc replaces the sketch with the real shape.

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
  "exported_at": "2026-11-30T12:00:00Z",
  "source_instance_fingerprint": "sha256:...",
  "content_inventory": {
    "workers": 4,
    "task_graphs": 2,
    "memory_files": 6,
    "skills": 3,
    "sessions": 11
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
- **`instance`** — everything, all orgs. Only meaningful for an
  admin-initiated full-instance backup/migration, not a normal user
  action.
- **`org`** — one org's full directory tree + its `state.db` contents.
- **`project`** — one project within an org (Paperclip's "Ready-Made
  Teams" use case: share a reusable setup without exporting the whole
  org's knowledge base). **Blocked on a schema gap, see §6.1.**

## 5. Import Semantics

Import is **additive, never overwriting**, matching the project's
earlier stance on memory-file drift (`03` §5.2 — refuse-and-surface,
never silently merge or clobber):

- Every imported entity gets a **newly minted ID** in the target org;
  internal references (e.g. `task_nodes.worker_id`) are rewritten to
  the new IDs during import, not reused from the source archive.
- **Memory files are replayed through the normal memory-write path**
  (one `add` operation per entry), not bulk-copied over the target's
  existing file — this means an import that would overflow the
  target's char budget fails loudly with the same "trim first" error a
  live write would give, instead of silently truncating or doubling
  the file size unexpectedly.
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

### 5.1 Artifacts: deliberately not a blob store in v1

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
tracked in §6.2.

## 6. Open Questions From This Pass

1. **Project-scoped export — schema gap fixed this pass.** `03`'s
   `task_graphs` now carries a `project_slug` column (matching the
   `memory/project-<slug>.md` / `steering/<slug>.md` naming convention
   that already existed informally), so `project`-scope export can
   filter `task_graphs`/`task_nodes` by it directly. Still not fully
   specified: the exact filter query across every table in §1's
   layout (e.g. does a project export pull in org-level memory too, or
   only `memory/project-<slug>.md`?) — left for the first real
   implementation pass, not resolved here.
2. **Artifact blob storage is out of scope for v1, by design** (§5.1),
   but will need its own design once the v2 native runtime exists and
   might produce outputs with nowhere external to live — not urgent
   now, flagged so it isn't forgotten later.
3. **Format-version compatibility policy isn't written yet** — the
   manifest carries `format_version` (§2) but there's no stated rule
   for what Genesis does when importing a `.gnx` with an older or
   newer `format_version` than the running instance supports (hard
   reject vs. best-effort upgrade path vs. partial import with
   warnings). Needs a decision once there's more than one format
   version to actually test against.
