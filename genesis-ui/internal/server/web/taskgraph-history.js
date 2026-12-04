(() => {
  function escapeHTML(value) {
    return String(value ?? '').replace(/[&<>"']/g, (character) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
    })[character]);
  }

  function render({ runs = [], loading = false, error = '' } = {}) {
    if (loading) return '<p class="graph-loading" role="status">Loading recent runs…</p>';
    if (error) return `<p class="graph-error" role="alert">Could not load run history: ${escapeHTML(error)}</p>`;
    if (!Array.isArray(runs) || runs.length === 0) {
      return '<div class="graph-empty-state"><strong>No run history</strong><p>Authorized engine runs for this graph will appear here. The UI does not start runs.</p></div>';
    }

    const entries = runs.map((run) => {
      const status = ['running', 'completed', 'failed'].includes(run.status) ? run.status : 'unknown';
      const steps = Array.isArray(run.steps) ? run.steps : [];
      const errorNote = run.error ? `<p class="run-error">${escapeHTML(run.error)}</p>` : '';
      const stepContent = steps.length
        ? `<details><summary>Step output (${steps.length})</summary><ol class="run-step-list">${steps.map((step) => `<li><strong>${escapeHTML(step.title || step.step_id || 'Unnamed step')}</strong><pre>${escapeHTML(step.output || 'No output recorded.')}</pre></li>`).join('')}</ol></details>`
        : `<p class="run-empty-steps">${status === 'running' ? 'This run is still active; step checkpoints are not recorded.' : 'No step output was recorded.'}</p>`;
      const startedAt = escapeHTML(run.started_at || 'Start time unavailable');
      return `<li class="run-history-item"><div class="run-history-heading"><div><strong>${escapeHTML(run.id || 'Run')}</strong><time datetime="${startedAt}">${startedAt}</time></div><span class="run-status run-status-${status}">${escapeHTML(status)}</span></div>${errorNote}${stepContent}</li>`;
    }).join('');

    return `<ol class="run-history-list">${entries}</ol>`;
  }

  window.GenesisTaskGraphHistory = Object.freeze({ render });
})();
