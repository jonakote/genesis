const authPanel = document.getElementById('auth-panel');
const appShell = document.getElementById('app-shell');
const appStatus = document.getElementById('app-status');
const authStatus = document.getElementById('auth-status');
const viewContent = document.getElementById('view-content');
const pageTitle = document.getElementById('page-title');
const orgSelect = document.getElementById('organization-select');
const nav = document.getElementById('primary-nav');
const csrfCookieName = 'genesis_csrf';
let csrfToken = readCookie(csrfCookieName);
let currentUser = null;
let organizations = [];
let selectedOrgID = '';
let demoMode = false;
let currentView = 'overview';
let oidcProviders = [];
let oidcProvidersLoaded = false;
let oidcProviderLoadError = '';
let taskGraphRecords = [];
let selectedGraphID = '';
let selectedTaskGraph = null;
let taskGraphLoadError = '';
let taskGraphLoading = false;
let taskGraphRunRecords = [];
let taskGraphRunLoadError = '';
let taskGraphRunLoading = false;
let taskGraphsOrgID = '';
let taskGraphRequestSequence = 0;

const previewPages = {
  agents: {
    title: 'Agents',
    intro: 'Configure the workers that take part in an organization’s workflows.',
    columns: ['Agent', 'Role', 'State'],
    rows: [['Research planner', 'Planner', 'Idle'], ['Source analyst', 'Research', 'Running'], ['Quality reviewer', 'Reviewer', 'Waiting']],
    note: 'Agent configuration and execution are planned; these rows are illustrative.',
  },
  sessions: {
    title: 'Sessions',
    intro: 'Follow a conversation and the tools used to complete a task.',
    columns: ['Session', 'Workflow', 'Activity'],
    rows: [['Pricing research', 'Market scan', 'Synthetic · 8 messages'], ['Release checklist', 'Release review', 'Synthetic · 3 tool calls'], ['Docs refresh', 'Knowledge refresh', 'Synthetic · Complete']],
    note: 'Session transcripts and live event streams are planned; no real sessions are stored.',
  },
  approvals: {
    title: 'Approvals',
    intro: 'Review consequential steps before a workflow continues.',
    columns: ['Request', 'Requested by', 'Decision'],
    rows: [['Publish research summary', 'Research planner', 'Synthetic · Awaiting review'], ['Update shared knowledge', 'Source analyst', 'Synthetic · Awaiting review']],
    note: 'Approval records and resolution actions are planned. The rows above are not real requests.',
  },
  knowledge: {
    title: 'Knowledge',
    intro: 'Keep durable, reviewable context alongside the work it supports.',
    columns: ['Document', 'Scope', 'Updated'],
    rows: [['Team conventions', 'Organization', 'Synthetic · Today'], ['Research brief', 'Project', 'Synthetic · Yesterday'], ['Release checklist', 'Organization', 'Synthetic · Nov 28']],
    note: 'Knowledge storage and editing are planned; these documents are illustrative.',
  },
  audit: {
    title: 'Audit log',
    intro: 'Trace who changed a workflow, data, or organization setting.',
    columns: ['Event', 'Actor', 'Time'],
    rows: [['Workflow completed', 'Research planner', 'Synthetic · 10:42'], ['Approval requested', 'Source analyst', 'Synthetic · 10:38'], ['Knowledge updated', 'Quality reviewer', 'Synthetic · 09:17']],
    note: 'Audit events are not yet written by the running service; this is sample content.',
  },
  budgets: {
    title: 'Budgets',
    intro: 'Set limits for organizations, projects, and individual workers.',
    columns: ['Budget', 'Used', 'Limit'],
    rows: [['Research team', 'Synthetic · 62 units', '100 units'], ['Release review', 'Synthetic · 18 units', '50 units']],
    note: 'No usage or spend is being measured. Values are synthetic examples, not costs.',
  },
  archive: {
    title: 'Archive',
    intro: 'Move organization data through portable, reviewable exports.',
    columns: ['Archive', 'Scope', 'State'],
    rows: [['team-snapshot.gnx', 'Synthetic · Organization', 'Preview only'], ['research-brief.gnx', 'Synthetic · Project', 'Preview only']],
    note: 'Import and export actions are planned; no archive files are created here.',
  },
};

function readCookie(name) {
  const prefix = `${name}=`;
  const item = document.cookie.split('; ').find((entry) => entry.startsWith(prefix));
  return item ? decodeURIComponent(item.slice(prefix.length)) : '';
}

function escapeHTML(value) {
  return String(value ?? '').replace(/[&<>"']/g, (character) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  })[character]);
}

function showMessage(message, isError = false, auth = false) {
  const target = auth ? authStatus : appStatus;
  target.textContent = message;
  target.dataset.kind = isError ? 'error' : 'success';
  target.hidden = !message;
}

async function request(path, { method = 'GET', body, authenticated = false } = {}) {
  const headers = {};
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  const token = csrfToken || readCookie(csrfCookieName);
  if (authenticated && token) headers['X-CSRF-Token'] = token;
  const response = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers,
    ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
  });
  if (response.status === 204) return null;
  const text = await response.text();
  let payload = null;
  if ((response.headers.get('content-type') || '').includes('application/json')) {
    try { payload = JSON.parse(text); } catch { payload = null; }
  }
  if (!response.ok) throw new Error(payload?.message || text || `Request failed (${response.status})`);
  return payload;
}

function updateOrgSelect() {
  const previous = selectedOrgID || orgSelect.value;
  orgSelect.replaceChildren(new Option('Choose an organization', ''));
  for (const org of organizations) orgSelect.add(new Option(org.name, org.id));
  selectedOrgID = organizations.some((org) => org.id === previous) ? previous : (organizations[0]?.id || '');
  orgSelect.value = selectedOrgID;
  document.getElementById('org-count').textContent = String(organizations.length);
}

function showApp() {
  authPanel.hidden = true;
  appShell.hidden = false;
  document.getElementById('demo-badge').hidden = !demoMode;
  document.getElementById('footer-mode').textContent = demoMode ? 'Demo workspace · sample data only' : 'Organization data';
  document.getElementById('account-name').textContent = demoMode ? 'Preview account' : (currentUser?.email?.split('@')[0] || 'Account');
  document.getElementById('account-email').textContent = currentUser?.email || '';
  document.getElementById('avatar').textContent = (currentUser?.email?.[0] || 'G').toUpperCase();
  document.getElementById('logout-button').hidden = demoMode;
  updateOrgSelect();
  renderView(currentView, false);
}

async function loadAccount() {
  const response = await fetch('/api/v1/account', { credentials: 'same-origin' });
  if (!response.ok) {
    appShell.hidden = true;
    authPanel.hidden = false;
    return false;
  }
  const payload = await response.json();
  currentUser = payload.user;
  organizations = payload.organizations || [];
  demoMode = payload.demo_mode === true;
  csrfToken = readCookie(csrfCookieName);
  try {
    const saved = window.localStorage.getItem('genesis.selectedOrganization');
    if (saved) selectedOrgID = saved;
  } catch { selectedOrgID = ''; }
  showApp();
  return true;
}

async function refreshOrganizations() {
  const payload = await request('/api/v1/orgs');
  organizations = payload.organizations || [];
  updateOrgSelect();
  renderView(currentView);
}

function flowDiagram() {
  return `<svg class="flow-diagram flow-diagram-wide" viewBox="0 0 720 236" role="img" aria-labelledby="flow-title flow-desc">
    <title id="flow-title">Illustrative task flow</title>
    <desc id="flow-desc">A synthetic example connecting planning, research, and review.</desc>
    <path class="flow-line" d="M130 104H286M434 104H590" />
    <circle class="flow-joint" cx="208" cy="104" r="4"/><circle class="flow-joint" cx="512" cy="104" r="4"/>
    <g class="flow-node" transform="translate(20 53)"><rect width="170" height="102" rx="10"/><circle class="node-state state-done" cx="24" cy="26" r="6"/><text class="node-kicker" x="42" y="30">STEP 01</text><text class="node-name" x="18" y="61">Plan brief</text><text class="node-caption" x="18" y="82">Synthetic · complete</text></g>
    <g class="flow-node flow-node-current" transform="translate(275 53)"><rect width="170" height="102" rx="10"/><circle class="node-state state-running" cx="24" cy="26" r="6"/><text class="node-kicker" x="42" y="30">STEP 02</text><text class="node-name" x="18" y="61">Research</text><text class="node-caption" x="18" y="82">Synthetic · in progress</text></g>
    <g class="flow-node" transform="translate(530 53)"><rect width="170" height="102" rx="10"/><circle class="node-state state-waiting" cx="24" cy="26" r="6"/><text class="node-kicker" x="42" y="30">STEP 03</text><text class="node-name" x="18" y="61">Review</text><text class="node-caption" x="18" y="82">Synthetic · awaiting</text></g>
  </svg>
  <svg class="flow-diagram flow-diagram-narrow" viewBox="0 0 360 370" role="img" aria-labelledby="flow-mobile-title flow-mobile-desc">
    <title id="flow-mobile-title">Illustrative task flow</title>
    <desc id="flow-mobile-desc">A synthetic example connecting planning, research, and review.</desc>
    <path class="flow-line" d="M180 94V145M180 224V275" />
    <circle class="flow-joint" cx="180" cy="119" r="4"/><circle class="flow-joint" cx="180" cy="250" r="4"/>
    <g class="flow-node" transform="translate(20 12)"><rect width="320" height="82" rx="10"/><circle class="node-state state-done" cx="24" cy="24" r="6"/><text class="node-kicker" x="42" y="28">STEP 01</text><text class="node-name" x="18" y="52">Plan brief</text><text class="node-caption" x="150" y="52">Synthetic · complete</text></g>
    <g class="flow-node flow-node-current" transform="translate(20 145)"><rect width="320" height="79" rx="10"/><circle class="node-state state-running" cx="24" cy="24" r="6"/><text class="node-kicker" x="42" y="28">STEP 02</text><text class="node-name" x="18" y="53">Research</text><text class="node-caption" x="150" y="53">Synthetic · in progress</text></g>
    <g class="flow-node" transform="translate(20 275)"><rect width="320" height="82" rx="10"/><circle class="node-state state-waiting" cx="24" cy="24" r="6"/><text class="node-kicker" x="42" y="28">STEP 03</text><text class="node-name" x="18" y="52">Review</text><text class="node-caption" x="150" y="52">Synthetic · awaiting</text></g>
  </svg>`;
}

function renderOverview() {
  const orgName = organizations.find((org) => org.id === selectedOrgID)?.name || 'No organization selected';
  const orgRows = organizations.length
    ? organizations.map((org) => `<tr><td><strong>${escapeHTML(org.name)}</strong><small>${escapeHTML(org.id)}</small></td><td>${escapeHTML(org.role || 'member')}</td><td><span class="state-tag state-active">${escapeHTML(org.status)}</span></td><td><button class="text-button" type="button" data-action="select-org" data-org="${escapeHTML(org.id)}">Open</button></td></tr>`).join('')
    : '<tr><td colspan="4" class="empty-cell">No organizations yet. Create one to start.</td></tr>';
  viewContent.innerHTML = `
    <section class="welcome-row">
      <div><h1>Workspace overview</h1><p>Organization access and task-graph definitions are live; workflow runs and other orchestration screens remain previews.</p></div>
      <div class="welcome-actions"><button class="button button-secondary" type="button" data-action="go-orgs">Manage organizations</button><button class="button button-primary" type="button" data-action="create-org">Create organization</button></div>
    </section>
    <section class="overview-topline" aria-label="Workspace status"><div><span>Current organization</span><strong>${escapeHTML(orgName)}</strong></div><div><span>Organizations</span><strong>${organizations.length}</strong></div><div><span>Access mode</span><strong><i class="status-indicator"></i>${demoMode ? 'Demo access' : 'Signed-in account'}</strong></div></section>
    <section class="overview-layout">
      <article class="flow-panel"><div class="panel-heading"><div><h2>A workflow, at a glance</h2><p>Illustrative task graph · synthetic data</p></div><button class="text-button" type="button" data-view="graphs">Open task graphs</button></div><div class="flow-stage">${flowDiagram()}</div><div class="flow-legend"><span><i class="legend-dot dot-done"></i>Complete</span><span><i class="legend-dot dot-running"></i>Running</span><span><i class="legend-dot dot-waiting"></i>Needs review</span><span class="synthetic-note">Example only</span></div></article>
      <aside class="available-panel"><h2>Available now</h2><p>Your account and organization controls are connected to the running service.</p><ul><li><span class="check-mark" aria-hidden="true"><svg viewBox="0 0 20 20"><path d="m4 10 4 4 8-8"/></svg></span><span><strong>Account</strong><small>Local preview identity</small></span></li><li><span class="check-mark" aria-hidden="true"><svg viewBox="0 0 20 20"><path d="m4 10 4 4 8-8"/></svg></span><span><strong>Organizations</strong><small>Create and switch workspaces</small></span></li><li><span class="check-mark" aria-hidden="true"><svg viewBox="0 0 20 20"><path d="m4 10 4 4 8-8"/></svg></span><span><strong>Invitations</strong><small>Generate a local share link</small></span></li></ul><button class="button button-primary button-full" type="button" data-action="invite">Invite a teammate</button></aside>
    </section>
    <section class="org-table-section"><div class="section-heading"><div><h2>Your organizations</h2><p>Real records stored in the local Genesis volume.</p></div><button class="text-button" type="button" data-action="go-orgs">View all</button></div><div class="table-wrap"><table><thead><tr><th>Organization</th><th>Your role</th><th>Status</th><th></th></tr></thead><tbody>${orgRows}</tbody></table></div></section>
    <section class="preview-callout"><span class="preview-callout-mark" aria-hidden="true">P</span><div><strong>More of Genesis, clearly labeled</strong><p>Task-graph definitions are saved to the selected organization. Workflow runs, agents, sessions, approvals, knowledge, budgets, audit, and archives are not yet connected to execution.</p></div><button class="text-button" type="button" data-view="graphs">Open task graphs</button></section>`;
}

function renderOrganizations() {
  const rows = organizations.length
    ? organizations.map((org) => `<tr><td><strong>${escapeHTML(org.name)}</strong><small>${escapeHTML(org.id)}</small></td><td>${escapeHTML(org.role || 'member')}</td><td><span class="state-tag state-active">${escapeHTML(org.status)}</span></td><td><button class="text-button" type="button" data-action="select-org" data-org="${escapeHTML(org.id)}">Select</button></td></tr>`).join('')
    : '<tr><td colspan="4" class="empty-cell">No organizations yet. Use the form to create your first workspace.</td></tr>';
  viewContent.innerHTML = `<section class="page-intro"><h1>Organizations</h1><p>Create workspaces and manage invitations. These actions use the running Genesis service.</p></section>
    <section class="org-work-area"><div class="org-main-column"><div class="section-heading"><div><h2>Organizations you belong to</h2><p>${organizations.length} active ${organizations.length === 1 ? 'organization' : 'organizations'}</p></div></div><div class="table-wrap"><table><thead><tr><th>Organization</th><th>Your role</th><th>Status</th><th></th></tr></thead><tbody>${rows}</tbody></table></div>
      <form id="create-org-form" class="inline-form"><h2>Create an organization</h2><p>New organizations start with your account as owner.</p><label>Name<input name="name" maxlength="128" placeholder="e.g. Research team" required></label><button class="button button-primary" type="submit">Create organization</button></form></div>
      <aside class="invite-panel"><h2>Invite a teammate</h2><p>${demoMode ? 'Invitation links expire after seven days. Email is off in this local demo; the token is revealed for manual sharing.' : 'Invite a verified account by email. The recipient must sign in to accept.'}</p><form id="invite-form"><label>Email<input name="email" type="email" autocomplete="email" placeholder="teammate@example.com" required></label><label>Role<select name="role"><option value="member">Member</option><option value="admin">Admin</option></select></label><button class="button button-primary button-full" type="submit" ${organizations.length ? '' : 'disabled'}>Create invitation</button></form><div id="invite-result" class="invite-result" hidden></div><div class="permission-note"><strong>Owner access</strong><span>Only organization owners and admins can invite members.</span></div></aside></section>
    ${demoMode ? '' : '<form id="accept-invite-form" class="inline-form accept-form"><h2>Accept an invitation</h2><label>Invitation token<input name="token" required></label><button class="button button-secondary" type="submit">Accept invitation</button></form>'}`;
  const tokenInput = document.querySelector('#accept-invite-form input[name="token"]');
  if (tokenInput && window.location.hash.startsWith('#invite=')) tokenInput.value = new URLSearchParams(window.location.hash.slice(1)).get('invite') || '';
}

function renderSettings() {
  const organizationRows = organizations.length
    ? organizations.map((org) => `<tr><td>${escapeHTML(org.name)}</td><td>${escapeHTML(org.role || 'member')}</td><td>${escapeHTML(org.status)}</td></tr>`).join('')
    : '<tr><td colspan="3" class="empty-cell">No organizations yet.</td></tr>';
  let providerContent;
  if (oidcProviderLoadError) {
    providerContent = '<p class="settings-note">Identity providers could not be loaded. Refresh the page to try again.</p>';
  } else if (!oidcProvidersLoaded) {
    providerContent = '<p class="settings-note">Loading operator-configured providers…</p>';
  } else if (oidcProviders.length) {
    providerContent = `<p class="settings-note">Connect an operator-configured identity to this account. Linking requires the account session.</p><div class="provider-actions">${oidcProviders.map((provider) => `<button class="button button-secondary" type="button" data-oidc-provider="${escapeHTML(provider.id)}">Connect ${escapeHTML(provider.name || provider.id)}</button>`).join('')}</div>`;
  } else {
    providerContent = `<p class="settings-note">${demoMode ? 'External identity providers are disabled in the local demo.' : 'No identity provider is configured by this deployment’s operator.'}</p>`;
  }
  viewContent.innerHTML = `<section class="page-intro"><div><h1>Settings</h1><p>Manage account access and review your organization role.</p></div></section>
    <section class="settings-grid"><article class="settings-panel"><h2>Account</h2><dl class="account-details"><div><dt>Email</dt><dd>${escapeHTML(currentUser?.email || 'Unavailable')}</dd></div><div><dt>Access</dt><dd>${demoMode ? 'Local preview identity' : 'Signed-in account'}</dd></div><div><dt>Sign-in</dt><dd>${demoMode ? 'Sign-in bypassed for this demo preview' : 'Session-based sign-in'}</dd></div></dl></article>
      <article class="settings-panel"><h2>Connected identity providers</h2>${providerContent}</article></section>
    <section class="org-table-section settings-memberships"><div class="section-heading"><div><h2>Organization access</h2><p>Membership is checked by the service for every organization action.</p></div><button class="text-button" type="button" data-action="go-orgs">Manage organizations</button></div><div class="table-wrap"><table><thead><tr><th>Organization</th><th>Your role</th><th>Status</th></tr></thead><tbody>${organizationRows}</tbody></table></div></section>`;
}

function renderTaskGraphs() {
  const organization = organizations.find((org) => org.id === selectedOrgID);
  const graphButtons = taskGraphRecords.map((graph) => `<button class="graph-list-item${graph.id === selectedGraphID ? ' is-selected' : ''}" type="button" data-action="select-graph" data-graph="${escapeHTML(graph.id)}"><strong>${escapeHTML(graph.name)}</strong><span>${graph.node_count} ${graph.node_count === 1 ? 'step' : 'steps'}</span></button>`).join('');
  const nodes = selectedTaskGraph?.nodes || [];
  const steps = nodes.length
    ? `<ol class="graph-step-list">${nodes.map((node) => `<li class="graph-step-card"><div class="graph-step-heading"><span class="graph-step-number">${String(node.position + 1).padStart(2, '0')}</span><div><h3>${escapeHTML(node.title)}</h3><p>Tool call · ${escapeHTML(node.status)}</p></div></div><details><summary>Step instructions</summary><pre>${escapeHTML(node.prompt)}</pre></details></li>`).join('')}</ol>`
    : '<div class="graph-empty-state"><strong>No steps yet</strong><p>Add the first instruction to begin shaping this workflow.</p></div>';
  const runHistory = window.GenesisTaskGraphHistory?.render({
    runs: taskGraphRunRecords, loading: taskGraphRunLoading, error: taskGraphRunLoadError,
  }) || '<p class="graph-error" role="alert">Run history is unavailable in this browser.</p>';
  const detail = selectedTaskGraph
    ? `<section class="graph-detail-panel"><div class="section-heading"><div><span class="eyebrow">${escapeHTML(organization?.name || 'Organization')}</span><h2>${escapeHTML(selectedTaskGraph.name)}</h2><p>${nodes.length} ordered ${nodes.length === 1 ? 'step' : 'steps'} · history below</p></div><button class="button button-secondary" type="button" disabled title="Workflow execution is not available from this UI">Run workflow</button></div>${steps}<section class="graph-run-history"><div class="section-heading"><div><h3>Recent engine runs</h3><p>Saved run status and bounded outputs; not a live stream or full audit log.</p></div><button class="text-button" type="button" data-action="refresh-task-runs" ${taskGraphRunLoading ? 'disabled' : ''}>Refresh</button></div><p class="run-history-warning">Worker output is stored unredacted. Share this workspace only with trusted organization members.</p>${runHistory}</section><form id="add-task-step-form" class="inline-form"><h3>Add a step</h3><p>Steps are saved in order; each new step depends on the one before it.</p><label>Step title<input name="title" maxlength="128" required placeholder="e.g. Summarize findings"></label><label>Instructions<textarea name="prompt" maxlength="20480" rows="5" required placeholder="Describe what this step should do."></textarea></label><button class="button button-primary" type="submit">Save step</button></form></section>`
    : '<section class="graph-detail-panel graph-empty-state"><strong>Select or create a task graph</strong><p>Your saved steps will appear here in execution order.</p></section>';
  viewContent.innerHTML = `<section class="page-intro"><div><h1 id="page-heading" tabindex="-1">Task graphs</h1><p>Build and inspect linear workflows from ordered instructions.</p></div><span class="status-tag status-live">Definitions live</span></section>
    <div class="preview-warning graph-run-notice"><span class="warning-mark" aria-hidden="true">i</span><div><strong>Definitions are live · execution is operator-controlled</strong><p>The UI does not launch runs. The engine can execute a linear graph only when its operator explicitly configures a local adapter; it is not a sandbox and runs with the engine’s OS privileges. Demo mode always blocks execution.</p></div></div>
    ${taskGraphLoadError ? `<p class="graph-error" role="alert">${escapeHTML(taskGraphLoadError)}</p>` : ''}
    <section class="graph-workspace"><aside class="graph-sidebar"><div class="section-heading"><div><h2>Your workflows</h2><p>${taskGraphRecords.length} saved</p></div></div>${taskGraphLoading ? '<p class="graph-loading" role="status">Loading saved graphs…</p>' : (graphButtons || '<p class="graph-loading">No task graphs yet.</p>')}<form id="create-task-graph-form" class="inline-form"><h3>New workflow</h3><label>Name<input name="name" maxlength="128" required placeholder="e.g. Release review"></label><button class="button button-primary" type="submit" ${selectedOrgID ? '' : 'disabled'}>Create workflow</button></form></aside>${detail}</section>`;
}

async function refreshTaskGraphPage(moveFocus = false) {
  const requestSequence = ++taskGraphRequestSequence;
  const organizationID = selectedOrgID;
  taskGraphLoadError = '';
  taskGraphRunLoadError = '';
  taskGraphRunRecords = [];
  taskGraphRunLoading = false;
  if (!organizationID) {
    taskGraphRecords = [];
    selectedGraphID = '';
    selectedTaskGraph = null;
    taskGraphLoading = false;
    taskGraphsOrgID = '';
    renderTaskGraphs();
    if (moveFocus) viewContent.querySelector('h1')?.focus({ preventScroll: true });
    return;
  }
  if (taskGraphsOrgID !== organizationID) {
    taskGraphRecords = [];
    selectedGraphID = '';
    selectedTaskGraph = null;
    taskGraphRunRecords = [];
    taskGraphsOrgID = organizationID;
  }
  taskGraphLoading = true;
  selectedTaskGraph = null;
  renderTaskGraphs();
  const base = `/api/v1/orgs/${encodeURIComponent(organizationID)}/task-graphs`;
  try {
    const payload = await request(base);
    if (selectedOrgID !== organizationID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
    taskGraphRecords = payload.graphs || [];
    if (!taskGraphRecords.some((graph) => graph.id === selectedGraphID)) selectedGraphID = taskGraphRecords[0]?.id || '';
    const graphID = selectedGraphID;
    selectedTaskGraph = graphID ? await request(`${base}/${encodeURIComponent(graphID)}`) : null;
  } catch (error) {
    if (selectedOrgID !== organizationID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
    taskGraphLoadError = error.message;
    taskGraphRecords = [];
    selectedTaskGraph = null;
  }
  if (selectedOrgID !== organizationID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
  taskGraphLoading = false;
  if (!taskGraphLoadError && selectedGraphID && selectedTaskGraph) {
    taskGraphRunLoading = true;
    renderTaskGraphs();
    try {
      const history = await request(`${base}/${encodeURIComponent(selectedGraphID)}/runs`);
      if (selectedOrgID !== organizationID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
      taskGraphRunRecords = history.runs || [];
    } catch (error) {
      if (selectedOrgID !== organizationID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
      taskGraphRunLoadError = error.message;
    }
    if (selectedOrgID !== organizationID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
    taskGraphRunLoading = false;
  }
  renderTaskGraphs();
  if (moveFocus) viewContent.querySelector('h1')?.focus({ preventScroll: true });
}

async function refreshTaskGraphRunHistory() {
  if (!selectedOrgID || !selectedGraphID || !selectedTaskGraph) return;
  const organizationID = selectedOrgID;
  const graphID = selectedGraphID;
  const requestSequence = taskGraphRequestSequence;
  taskGraphRunLoadError = '';
  taskGraphRunLoading = true;
  renderTaskGraphs();
  try {
    const path = `/api/v1/orgs/${encodeURIComponent(organizationID)}/task-graphs/${encodeURIComponent(graphID)}/runs`;
    const history = await request(path);
    if (selectedOrgID !== organizationID || selectedGraphID !== graphID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
    taskGraphRunRecords = history.runs || [];
  } catch (error) {
    if (selectedOrgID !== organizationID || selectedGraphID !== graphID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
    taskGraphRunLoadError = error.message;
  }
  if (selectedOrgID !== organizationID || selectedGraphID !== graphID || currentView !== 'graphs' || requestSequence !== taskGraphRequestSequence) return;
  taskGraphRunLoading = false;
  renderTaskGraphs();
}

function renderPreview(view) {
  const page = previewPages[view];
  if (!page) return renderOverview();
  const headers = page.columns.map((column) => `<th>${escapeHTML(column)}</th>`).join('');
  const rows = page.rows.map((row) => `<tr>${row.map((value, index) => `<td>${index === 0 ? `<strong>${escapeHTML(value)}</strong>` : escapeHTML(value)}</td>`).join('')}</tr>`).join('');
  viewContent.innerHTML = `<section class="page-intro"><div><h1>${escapeHTML(page.title)}</h1><p>${escapeHTML(page.intro)}</p></div><span class="status-tag status-preview">UI preview</span></section>
    <div class="preview-warning"><span class="warning-mark" aria-hidden="true">i</span><div><strong>Preview only · not connected to the service</strong><p>${escapeHTML(page.note)} No changes made here are saved.</p></div></div>
    <section class="preview-content"><div class="section-heading"><div><h2>${escapeHTML(page.title)} example</h2><p>Synthetic sample rows</p></div><button class="button button-secondary" type="button" data-action="preview-refresh">Refresh example</button></div><div class="table-wrap"><table><thead><tr>${headers}</tr></thead><tbody>${rows}</tbody></table></div></section>
    <section class="preview-next-step"><h2>What works today</h2><p>Account and organization actions are live. Create an organization or generate an invitation link to try a backed feature.</p><button class="button button-primary" type="button" data-action="go-orgs">Open organizations</button></section>`;
}

function renderView(view, moveFocus = true) {
  currentView = view;
  const titles = { overview: 'Overview', organizations: 'Organizations', settings: 'Settings', graphs: 'Task graphs', ...Object.fromEntries(Object.entries(previewPages).map(([key, page]) => [key, page.title])) };
  pageTitle.textContent = titles[view] || 'Overview';
  document.querySelectorAll('.nav-item[data-view]').forEach((item) => {
    item.classList.toggle('is-active', item.dataset.view === view);
    if (item.dataset.view === view) item.setAttribute('aria-current', 'page');
    else item.removeAttribute('aria-current');
  });
  if (view === 'overview') renderOverview();
  else if (view === 'organizations') renderOrganizations();
  else if (view === 'settings') renderSettings();
  else if (view === 'graphs') refreshTaskGraphPage(moveFocus);
  else renderPreview(view);
  const heading = viewContent.querySelector('h1');
  if (heading) {
    heading.id = 'page-heading';
    heading.tabIndex = -1;
    if (moveFocus) heading.focus({ preventScroll: true });
  }
}

function focusOrgName() {
  renderView('organizations');
  document.querySelector('#create-org-form input[name="name"]')?.focus();
}

async function handleSubmit(event) {
  const form = event.target;
  if (!(form instanceof HTMLFormElement)) return;
  const data = Object.fromEntries(new FormData(form));
  event.preventDefault();
  try {
    if (form.id === 'login-form') {
      const payload = await request('/api/v1/auth/login', { method: 'POST', body: data });
      csrfToken = payload.csrf_token || readCookie(csrfCookieName);
      await loadAccount();
      showMessage('Signed in.', false);
    } else if (form.id === 'register-form') {
      const payload = await request('/api/v1/auth/register', { method: 'POST', body: data });
      showMessage(payload.message || 'Check your email for verification instructions.', false, true);
    } else if (form.id === 'verify-form') {
      await request('/api/v1/auth/verify', { method: 'POST', body: data });
      showMessage('Email verified. You can now sign in.', false, true);
    } else if (form.id === 'reset-form') {
      const payload = await request('/api/v1/auth/password-reset', { method: 'POST', body: data });
      showMessage(payload.message || 'If eligible, a reset message will be sent.', false, true);
    } else if (form.id === 'reset-complete-form') {
      await request('/api/v1/auth/password-reset/complete', { method: 'POST', body: data });
      showMessage('Password updated. Sign in with your new password.', false, true);
    } else if (form.id === 'create-org-form') {
      const created = await request('/api/v1/orgs', { method: 'POST', body: data, authenticated: true });
      await refreshOrganizations();
      selectedOrgID = created.id;
      updateOrgSelect();
      renderView('organizations');
      showMessage(`Organization “${created.name}” created.`);
    } else if (form.id === 'create-task-graph-form') {
      if (!selectedOrgID) throw new Error('Choose an organization before creating a workflow.');
      const path = `/api/v1/orgs/${encodeURIComponent(selectedOrgID)}/task-graphs`;
      const created = await request(path, { method: 'POST', body: data, authenticated: true });
      selectedGraphID = created.id;
      await refreshTaskGraphPage();
      showMessage(`Workflow “${created.name}” saved.`);
    } else if (form.id === 'add-task-step-form') {
      if (!selectedOrgID || !selectedGraphID) throw new Error('Choose a workflow before adding a step.');
      const path = `/api/v1/orgs/${encodeURIComponent(selectedOrgID)}/task-graphs/${encodeURIComponent(selectedGraphID)}/nodes`;
      const created = await request(path, { method: 'POST', body: data, authenticated: true });
      await refreshTaskGraphPage();
      showMessage(`Step “${created.title}” saved.`);
    } else if (form.id === 'invite-form') {
      if (!selectedOrgID) throw new Error('Choose an organization before creating an invitation.');
      const result = await request(`/api/v1/orgs/${encodeURIComponent(selectedOrgID)}/invitations`, { method: 'POST', body: data, authenticated: true });
      const resultBox = document.getElementById('invite-result');
      resultBox.hidden = false;
      if (demoMode) {
        if (!result.token) throw new Error('The demo invitation did not include a share token.');
        const link = `${window.location.origin}/#invite=${encodeURIComponent(result.token)}`;
        resultBox.innerHTML = `<strong>Invitation created</strong><p>${escapeHTML(result.email)} · ${escapeHTML(result.role)}</p><label for="invite-link">Share this local link</label><div class="copy-row"><input id="invite-link" readonly value="${escapeHTML(link)}"><button class="button button-secondary" type="button" data-action="copy-invite">Copy</button></div><small>${escapeHTML(result.delivery || 'Email delivery is disabled in demo mode.')}</small>`;
        showMessage('Invitation created. It is ready to share.');
      } else {
        resultBox.innerHTML = `<strong>Invitation sent</strong><p>${escapeHTML(result.email)} · ${escapeHTML(result.role)}</p><small>Ask the recipient to check their email and sign in to accept.</small>`;
        showMessage(`Invitation sent to ${result.email}.`);
      }
      form.reset();
    } else if (form.id === 'accept-invite-form') {
      await request('/api/v1/invitations/accept', { method: 'POST', body: data, authenticated: true });
      await refreshOrganizations();
      showMessage('Invitation accepted.');
    }
  } catch (error) {
    showMessage(error.message, true, !appShell.hidden ? false : true);
  }
}

async function beginOIDC(providerID, linking = false) {
  const action = linking ? 'link' : 'start';
  const result = await request(`/api/v1/auth/oidc/${action}/${encodeURIComponent(providerID)}`, {
    method: 'POST', body: {}, authenticated: linking,
  });
  window.location.assign(result.authorization_url);
}

async function loadOIDCProviders() {
  let response;
  try {
    response = await fetch('/api/v1/auth/oidc/providers', { credentials: 'same-origin' });
    if (!response.ok) throw new Error('Could not load identity providers.');
    oidcProviders = (await response.json()).providers || [];
    oidcProviderLoadError = '';
  } catch (error) {
    oidcProviderLoadError = error.message;
    oidcProvidersLoaded = true;
    if (currentView === 'settings' && !appShell.hidden) renderView('settings');
    throw error;
  }
  oidcProvidersLoaded = true;
  const host = document.getElementById('oidc-login-buttons');
  host.replaceChildren();
  for (const provider of oidcProviders) {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'button button-secondary';
    button.textContent = `Continue with ${provider.name || provider.id}`;
    button.addEventListener('click', async () => {
      try { await beginOIDC(provider.id); } catch (error) { showMessage(error.message, true, true); }
    });
    host.append(button);
  }
  document.getElementById('oidc-login-options').hidden = oidcProviders.length === 0;
  if (currentView === 'settings' && !appShell.hidden) renderView('settings');
}

function showOIDCResult() {
  const result = new URLSearchParams(window.location.search).get('oidc');
  const messages = {
    created: 'Account created and signed in.',
    'signed-in': 'Signed in with your identity provider.',
    linked: 'Identity provider connected to your account.',
    'account-exists': 'This email already has a Genesis account. Sign in to connect the provider.',
    'email-unverified': 'The provider did not verify your email. Verify it before connecting.',
    failed: 'Provider sign-in could not be completed. Try another sign-in method.',
  };
  if (!result || !messages[result]) return;
  showMessage(messages[result], result === 'failed' || result === 'account-exists' || result === 'email-unverified', true);
  window.history.replaceState({}, '', '/');
}

document.addEventListener('submit', handleSubmit);
document.addEventListener('click', async (event) => {
  const button = event.target.closest('button');
  if (!button) return;
  if (button.dataset.oidcProvider) {
    try { await beginOIDC(button.dataset.oidcProvider, true); } catch (error) { showMessage(error.message, true); }
    return;
  }
  if (button.dataset.view) {
    renderView(button.dataset.view);
    showMessage('');
    return;
  }
  switch (button.dataset.action) {
    case 'go-orgs': renderView('organizations'); break;
    case 'create-org': focusOrgName(); break;
    case 'invite':
      renderView('organizations');
      document.querySelector('#invite-form input[name="email"]')?.focus();
      break;
    case 'select-org':
      selectedOrgID = button.dataset.org;
      orgSelect.value = selectedOrgID;
      try { window.localStorage.setItem('genesis.selectedOrganization', selectedOrgID); } catch { /* storage is optional */ }
      renderView(currentView);
      break;
    case 'select-graph':
      selectedGraphID = button.dataset.graph;
      refreshTaskGraphPage();
      break;
    case 'refresh-task-runs':
      refreshTaskGraphRunHistory();
      break;
    case 'copy-invite': {
      const input = document.getElementById('invite-link');
      try {
        await navigator.clipboard.writeText(input.value);
        showMessage('Invitation link copied.');
      } catch {
        input.focus();
        input.select();
        showMessage('Select and copy the invitation link.');
      }
      break;
    }
    case 'preview-refresh':
      button.disabled = true;
      button.textContent = 'Example refreshed';
      window.setTimeout(() => { button.disabled = false; button.textContent = 'Refresh example'; }, 900);
      break;
    default: break;
  }
});

orgSelect.addEventListener('change', () => {
  selectedOrgID = orgSelect.value;
  try { window.localStorage.setItem('genesis.selectedOrganization', selectedOrgID); } catch { /* storage is optional */ }
  renderView(currentView);
});

document.getElementById('logout-button').addEventListener('click', async () => {
  try {
    await request('/api/v1/auth/logout', { method: 'POST', body: {}, authenticated: true });
    csrfToken = '';
    currentUser = null;
    organizations = [];
    authPanel.hidden = false;
    appShell.hidden = true;
    showMessage('Signed out.', false, true);
  } catch (error) { showMessage(error.message, true); }
});

showOIDCResult();
loadOIDCProviders().catch(() => {});
loadAccount().catch(() => {
  authPanel.hidden = false;
  appShell.hidden = true;
  showMessage('Could not load account state. Refresh the page to try again.', true, true);
});
