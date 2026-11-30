# Genesis — Context Efficiency & Learning Strategy v0.1 (Draft)

> Status: **Planning only — no code yet.** Extends `01` §4.4
> (knowledge, shared skills, RAG, self-improving skills), `02` §1a
> (files + SQLite), `03` §3 (memory/skill formats) and §4 (adapter
> boundary), and `08` (v1 adapters-only; native runtime in v2). This
> spec distinguishes what Genesis can optimize around an external agent
> in v1 from what requires control of the reasoning loop in v2. Learning
> means governed improvement of reusable knowledge and procedures —
> not silently training or changing a model.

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
not silently merge, matching `03` §5's refuse-and-surface approach.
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
  budgeting, summary lifecycle, safe response-cache rules, and
  knowledge-promotion pipeline above.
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
- Candidate-to-approved promotion rate, duplicate/conflict rate,
  rollback rate, and knowledge reuse rate.
- Task success / acceptance-criteria pass rate and human rework rate
  alongside token-cost changes. A token reduction that harms success
  or increases rework is not an optimization win.

## 7. Open Questions From This Pass

1. **Which learning actions can ever be auto-approved?** Draft proposes
   private, reversible low-risk memory only as an optional org policy;
   shared skills/steering remain approval-gated. Revisit before the
   native runtime ships, with concrete threat and usability examples.
2. **Knowledge retention/deletion policy** — when a source session is
   deleted or an org member leaves, determine how long derived memory,
   summaries, and skill provenance remain and who can erase them.
3. **Provider usage and cache metadata coverage** — inventory the
   selected provider APIs/adapters during implementation; capability
   varies, and the product must distinguish unavailable measurements
   from zero usage/savings.
4. **Evaluation harness and acceptance thresholds** — define representative
   tasks and minimum quality criteria before claiming token/cost
   optimization improves efficiency rather than merely reducing input.
