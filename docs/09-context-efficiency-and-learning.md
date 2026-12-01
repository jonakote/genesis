# Genesis — Context Efficiency & Learning Strategy v0.1 (Draft)

> Status: M0 storage is implemented and verified. The account/org model is
> resolved in `01` §10/`04`; this document applies to v1 adapter-aware
> context packaging and governed knowledge workflows, with full reasoning-loop
> optimization deferred to the v2 native runtime. Remaining retrieval,
> evaluation, and compaction choices are validation gates in their owning
> milestones; learning remains reviewable and never silently mutates shared
> knowledge.

## 1. Goals and Boundaries

Genesis should reduce avoidable context and inference cost while
preserving task quality, and turn useful work outcomes into reusable
knowledge without allowing one bad run to silently poison an org.

The system optimizes **what it sends, when it sends it, and what it
reuses**. It does not promise to alter the internal prompt, tokenization,
or reasoning behavior of a third-party CLI/ACP agent. In v1, an
adapter may expose only limited controls; Genesis must report those
limits honestly. Full context assembly and model-call optimization
become possible for the first-party native runtime in v2.

Out of scope: model fine-tuning, unsupervised weight updates, silently
rewriting shared memory/skills from raw transcripts, or claiming a
quality improvement solely because token usage fell.

## 2. Context Assembly Pipeline

For each task/session, Genesis builds a **bounded context package**
in a deterministic, inspectable order:

1. **Mandatory policy and safety context** — system-level constraints,
   org policy, worker permissions, and task-specific approval rules.
   Never removed to meet a token budget.
2. **Task input** — current goal, acceptance criteria, current user
   message, and the minimum necessary task-graph state.
3. **Project steering** — applicable steering docs for the project's
   `project_slug`; include org-level steering only according to the
   configured context policy.
4. **Relevant knowledge** — retrieve memory/skills using scope,
   relevance, freshness, and provenance; do not inject every org file
   by default.
5. **Recent session history** — include recent turns within the
   remaining budget; older history can be summarized under §3.
6. **Adapter/runtime-specific additions** — only if the adapter
   advertises the capability and reports how it handles context.

The context package records source references, scope, ranking reason,
estimated token count, omitted items and the policy that omitted them.
Users can inspect what the worker received. Secrets are not part of
this package unless a specific authorized tool call requires a
credential reference; raw credential values are never placed in
ordinary prompt/context text.

### 2.1 Priority when over budget

When estimated input exceeds the configured budget, trim in this order:

1. Drop low-relevance retrieved items, lowest-ranked first.
2. Reduce the number of older history turns retained.
3. Replace older history with a summary, if a valid summary exists.
4. Reduce optional examples and non-mandatory metadata.
5. If still over budget, stop and ask for a smaller task/context or a
   larger budget. Never truncate the current user request, safety
   policy, required acceptance criteria, or silently discard a
   dependency.

## 3. Token and Cost Optimization

### 3.1 Provider-aware budgeting

- Use the selected provider/model's tokenizer when available; otherwise
  use a documented conservative estimate and mark it as estimated.
- Maintain separate input, output, and reserved-tool-result budgets.
  Reserve output capacity before sending a request so input does not
  consume the whole model context window.
- Enforce configured per-task/per-worker/org ceilings already
  represented by `budgets` (`03` §2.1). Show estimated cost before
  execution when pricing metadata is available; reconcile against
  actual provider-reported usage afterward.
- Do not compare token counts across providers as if tokenizers were
  identical. Report provider/model, estimate-vs-actual, and currency
  cost separately.

### 3.2 Reuse and caching

- Keep a stable ordering for reusable prompt prefixes (policy, shared
  steering, stable tool descriptions) so providers that support prompt
  caching have a chance to reuse them. Provider cache support is an
  adapter/provider capability, not a universal assumption.
- Cache retrieval results only with explicit invalidation keys tied to
  the source file versions and scope. A changed memory/skill/steering
  file invalidates dependent context-package cache entries.
- Cache model responses only for explicitly idempotent operations and
  only when the user/org policy permits it. Never response-cache
  approval decisions, tool calls, credential-bearing requests, or
  mutable external-system reads.
- Surface cache hits and estimated savings where the provider exposes
  enough usage data; don't invent savings numbers when it doesn't.

### 3.3 History compaction and summaries

- Summaries are derived artifacts linked to the session range they
  cover; they never replace or delete the original `messages` rows.
- A summary must preserve active goal, constraints, decisions,
  unresolved questions, tool side effects/results, and references to
  relevant files/commits. Mark uncertainty and distinguish observed
  facts from inference.
- Create or refresh summaries at configurable context thresholds,
  not on every turn. Summarization consumes tokens/cost, so retain a
  summary only when its expected reuse offsets that cost.
- On resume, include the latest summary plus recent unsummarized turns.
  Allow the user to inspect the summary and fall back to original
  history when needed.
- For external agents that own their own context/compaction, Genesis
  does not pretend to control it. It may pass a compact task handoff
  if the adapter supports that, and record the adapter's limitation.

### 3.4 Two-stage compaction and recovery

Use a **prune-then-summarize** strategy, inspired by Hermes's documented
context-compression approach, rather than sending every old tool result
to a summarizer:

1. **Deterministic pruning:** replace bulky, completed tool outputs
   (for example, long command output or fetched documents) with a short
   record containing the tool/action, outcome, salient facts, and a
   durable recovery reference. Keep failure details and outputs still
   needed by pending dependencies. This stage should not call an LLM.
2. **Semantic compaction:** when context pressure still warrants it,
   summarize older conversation/tool history into a derived artifact
   under §3.3. Keep the original messages and tool results in storage.
3. **Recent-tail handoff:** assemble the latest summary with recent
   unsummarized turns, preserving the exact active user request and
   acceptance criteria rather than paraphrasing them away.

A recovery reference must be usable: stable session/message or tool-run
IDs, source path/revision, and a search mechanism. Never imply old
context is recoverable if retention or adapter boundaries make it
unavailable. Compaction should preserve exact identifiers (file paths,
commit SHAs, task/node IDs, error codes), decisions, unresolved items,
observed side effects, and provenance. Distinguish verified facts from
inference. If required context cannot fit after pruning and compaction,
stop for user input; don't silently remove safety rules or task
requirements.

Trigger compaction using measured context pressure where available and
configurable safety thresholds, not a single hard-coded percentage for
all providers or adapters. Thresholds and estimates are model/runtime
specific. Context pressure warnings should arrive early enough to
compact before the hard limit, while avoiding repeated summaries that
cost more than they save. Retain auditability and let users inspect the
summary and recover source material.

A second, independent gateway/session-hygiene guard can serve as a
last-resort safety net when the runtime's own compaction is unavailable,
not exposed by an adapter, or fails. Keep both mechanisms observable and
idempotent; do not apply fixed percentages from another product. If
compaction fails, use a bounded retry/cooldown policy and a clear
fallback (prune eligible outputs, request a fresh session/handoff, or
ask the user), rather than paying for repeated failed summaries each
turn.

When compaction removes previously loaded skill or knowledge content,
leave an explicit marker naming the omitted item and how to reload it.
The agent must not rely on a skill whose instructions have been pruned;
reload it before acting on those instructions. Keep the exact original
user request available as an anchor alongside any summary so the
summary cannot silently redefine the task.

### 3.5 Progressive disclosure for knowledge and tools

- Keep the always-present context small: mandatory policy, concise
  project steering, and the active task. Retrieve detailed memory,
  skills, and prior work only when relevant.
- Expose compact skill/tool summaries for selection, then load full
  instructions or detailed schemas only when selected/needed. Avoid
  injecting every skill and every tool's long documentation into each
  request.
- For large tool results, return a bounded excerpt plus structured
  metadata and a continuation/search reference; allow targeted fetches
  of relevant ranges instead of dumping the full result into context.
- Record why an item/tool was included and measure whether it was used.
  Retrieval frequency is evidence for tuning, not a reason to delete
  potentially important knowledge automatically.

## 4. Knowledge Learning Lifecycle

Learning is a controlled promotion pipeline, not automatic transcript
persistence:

```text
session/task evidence
       ↓
extract candidate memory or skill change
       ↓
validate: provenance, scope, secret scan, injection/safety scan,
         duplication/conflict check, optional tests/evaluation
       ↓
review: human approval (or a policy explicitly allowing a lower-risk,
        private draft only)
       ↓
promote to scoped memory / versioned skill / steering doc
       ↓
measure reuse and outcome; allow rollback to prior version
```

### 4.1 Candidate types and scope

- **Memory candidate:** a concise, durable fact or preference, scoped
  to org/project/worker. Include source session/task and confidence.
- **Skill candidate/update:** a reusable procedure with a version,
  change summary, applicable scope, and test/evaluation results when
  executable checks are possible.
- **Steering candidate:** a persistent project rule or convention;
  higher impact than a private note, so promotion requires explicit
  human approval.
- **Decision record:** a durable task/project decision with rationale,
  owner, date, and supersession link when replaced.

Default is **private draft / approval required**. Never promote raw
transcripts, tool output, untrusted repository text, credentials, or
personal data into shared org knowledge without validation and
explicit policy. A low-risk personal memory may use an org-configured
auto-save policy only if it stays private to that worker/user and is
reversible; shared skills and steering always require review by
default.

### 4.2 Provenance, conflicts, and rollback

Every promoted item records provenance (source session/task, author or
worker, timestamp, scope, and approval actor where applicable). On a
conflict, Genesis surfaces both versions and their provenance; it does
not silently merge, matching `03` §5.2's refuse-and-surface approach.
Skills and steering changes are versioned so a bad promotion can be
rolled back. Deletion/retention policy must also remove or redact
associated derived summaries and indexes where required.

### 4.3 Learning from outcomes

Track whether a knowledge item was retrieved, used, dismissed, edited,
or associated with a successful/failed task. Treat those as signals,
not truth: a single failure doesn't prove a skill is bad, and a single
success doesn't prove it caused the outcome. Use reviewed evaluations
and repeated evidence before recommending promotion, deprecation, or
scope changes.

## 5. V1 vs. V2 Capability Boundary

### v1 — adapter-aware context, limited optimization

- Store and retrieve memory/skills/steering as designed in `03`.
- Build inspectable context/handoff packages where the adapter allows
  Genesis to supply them.
- Track Genesis-side budgets and usage metadata when adapters/providers
  expose it; report unknown usage as unknown, not zero.
- Offer candidate knowledge/skill changes as reviewable task-graph
  work, using existing `human_approval` nodes and Import Review-style
  gates rather than silently modifying shared files.
- Do **not** claim Genesis controls context compaction inside Claude
  Code or another external agent; that belongs to the agent unless its
  adapter exposes a supported control.

### v2 — native-runtime optimization and governed learning

- Native runtime uses the complete context assembly, provider-aware
  budgeting, two-stage tool-output pruning/compaction with recovery,
  progressive disclosure, summary lifecycle, safe response-cache rules,
  and knowledge-promotion pipeline above.
- Add skill validation/evaluation runs and usage/outcome reporting.
- Add configurable retrieval policies and context-budget controls in
  the UI; retain user inspection and rollback.

## 6. Success Measures

Measure efficiency and quality together:

- Input/output tokens and actual cost per completed task, separated by
  provider/model and adapter; estimated versus actual usage.
- Context-budget overflow rate and number of dropped/retrieved items.
- Cache hit rate and verified savings where provider usage supports it.
- Summary creation cost versus later token savings; correction rate
  when users inspect/edit summaries.
- Tool-output pruning volume, retrieval/recovery success rate, and
  fraction of pruned outputs that users/agents later need to restore.
- Context assembly/compaction overhead, including summarization tokens,
  compared with the total tokens and cost actually avoided.
- Candidate-to-approved promotion rate, duplicate/conflict rate,
  rollback rate, and knowledge reuse rate.
- Task success / acceptance-criteria pass rate and human rework rate
  alongside token-cost changes. A token reduction that harms success
  or increases rework is not an optimization win.

## 7. Deferred v2 gates and policy defaults

1. **Learning automation — safe v1/v2 baseline selected:** extracted changes
   remain private drafts by default. No shared memory, skill, or steering
   change is auto-promoted; skills and steering always require explicit human
   approval. A future opt-in may auto-save reversible private memory only.
   Validate this policy with concrete examples before enabling v2 learning.
2. **Retention/deletion policy (v2 gate):** before shipping session deletion
   or native learning, define how deletion/redaction propagates to derived
   summaries, retrieval indexes, memory candidates, and skill provenance.
   Do not silently retain sensitive derived content or silently erase shared
   knowledge; provide a reviewable, auditable deletion workflow.
3. **Provider usage/cache metadata (M9/v2 gate):** inventory supported APIs
   and adapters during integration. Capability varies; report unavailable
   measurements as unknown, never as zero.
4. **Evaluation harness (v2 gate):** define representative tasks and minimum
   quality/acceptance criteria before claiming token/cost optimization
   improves efficiency rather than merely reducing input.

None of these decisions or gates blocks M1 identity or M0/M1 implementation.

## 8. Research References

These references informed the design patterns above; they do not imply
that Genesis depends on Hermes or that provider capabilities are
uniform. Provider-specific behavior must be verified against the
adapter and API version in use.

- [Hermes Agent — Context Compression and Caching](https://hermes-agent.nousresearch.com/docs/developer-guide/context-compression-and-caching)
  — tool-output pruning, context compaction, pressure warnings, and
  cache-aware prompt structure. Treat its thresholds and implementation
  details as version-specific examples, not Genesis defaults.
- [Hermes Agent — Skills](https://hermes-agent.nousresearch.com/docs/user-guide/features/skills)
  — skills as reusable, selectively loaded procedures.
- [Hermes Agent — Memory](https://hermes-agent.nousresearch.com/docs/user-guide/features/memory)
  — persistent memory and retrieval concepts.
- [Anthropic — Effective context engineering for AI agents](https://www.anthropic.com/research/effective-context-engineering-for-ai-agents)
  — context selection and just-in-time retrieval principles.
- [Anthropic — Prompt caching](https://platform.claude.com/docs/en/build-with-claude/prompt-caching)
  — provider-specific cache behavior; caching can reduce repeated
  processing cost/latency but does not itself reduce the prompt's
  context-window footprint.
- [OpenAI — Prompt caching](https://platform.openai.com/docs/guides/prompt-caching)
  — a separate provider implementation; verify support and usage
  reporting per model/API.
- [LLMLingua paper](https://aclanthology.org/2023.emnlp-main.825/)
  — research on prompt compression. Compression quality is
  task-dependent; any lossy compressor should be opt-in and evaluated
  against task success and rework before adoption.
