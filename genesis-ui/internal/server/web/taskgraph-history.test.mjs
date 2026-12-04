import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import vm from 'node:vm';

const sourcePath = fileURLToPath(new URL('./taskgraph-history.js', import.meta.url));

function getRenderer() {
  let source = '';
  try { source = readFileSync(sourcePath, 'utf8'); } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
  const context = { window: {} };
  vm.runInNewContext(source, context, { filename: sourcePath });
  return context.window.GenesisTaskGraphHistory?.render;
}

test('run history renderer exposes a callable render function', () => {
  assert.equal(typeof getRenderer(), 'function');
});

test('run history renderer shows run metadata and escapes output HTML', () => {
  const render = getRenderer();
  assert.equal(typeof render, 'function');
  const html = render({
    runs: [{
      id: 'run_123', status: 'completed', started_at: '2026-12-04T12:00:00Z',
      steps: [{ step_id: 'node_1', title: 'Summarize', output: '<img src=x onerror=alert(1)>' }],
    }],
  });
  assert.match(html, /run_123/);
  assert.match(html, /completed/);
  assert.match(html, /Summarize/);
  assert.match(html, /&lt;img src=x onerror=alert\(1\)&gt;/);
  assert.doesNotMatch(html, /<img src=x/);
  assert.match(html, /details/);
});

test('run history renderer distinguishes loading, errors, and an empty history', () => {
  const render = getRenderer();
  assert.equal(typeof render, 'function');
  assert.match(render({ loading: true }), /Loading recent runs/);
  assert.match(render({ error: '<script>bad()<\/script>' }), /&lt;script&gt;bad\(\)&lt;\/script&gt;/);
  assert.match(render({ runs: [] }), /No run history/);
});
