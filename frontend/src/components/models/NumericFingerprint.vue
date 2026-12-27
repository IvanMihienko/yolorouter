<template>
  <section class="fingerprint">
    <header>
      <strong>{{ t('models.importFingerprint') }}</strong>
      <span>{{ t('models.importFingerprintProgress', progress) }}</span>
      <span v-if="complete">{{ t('models.importFingerprintSummary', totals) }}</span>
      <span aria-live="off">{{ complete ? displayResult.elapsed_ms : elapsed }} ms</span>
    </header>
    <details v-for="r in displayResult.rounds" :key="r.round" open>
      <summary>
        {{ t('models.importFingerprintRound', { round: r.round }) }}
        <code>{{ r.prediction || '—' }}</code>
        <b v-if="r.probability != null">{{ (r.probability * 100).toFixed(4) }}%</b>
        <span>{{ complete ? r.decision : r.samples.some(s => s.state === 'running') ? sampleState('running') : r.samples.every(s => s.state === 'done') ? sampleState('done') : sampleState('waiting') }}</span>
      </summary>
      <div class="round-progress" role="progressbar" :aria-label="t('models.importFingerprintRound', { round: r.round })" :aria-valuenow="r.samples.filter(s => s.state === 'done').length" aria-valuemin="0" :aria-valuemax="r.samples.length">
        <span v-for="s in r.samples" :key="s.index" class="segment" :class="s.category ? 'is-error' : `is-${s.state}`" :title="`${t('models.importFingerprintSample', { index: s.index })}: ${sampleState(s.state)}`"></span>
      </div>
      <div class="sample-cards">
        <div v-for="s in r.samples" :key="s.index" class="sample-card" :class="s.category ? 'is-error' : `is-${s.state}`">
          <span class="sample-indicator" aria-hidden="true"></span>
          <strong>{{ t('models.importFingerprintSample', { index: s.index }) }}</strong>
          <span class="sample-state">{{ s.category ? t(`models.importFingerprintError_${s.category}`) : sampleState(s.state) }}</span>
          <small v-if="s.state === 'done'">{{ s.status || '—' }} · {{ s.finish }} · {{ s.elapsed_ms }} ms</small>
        </div>
      </div>
      <div v-if="complete" class="samples">
        <table>
          <thead><tr>
            <th>#</th><th>{{ t('models.importFingerprintState') }}</th><th>HTTP</th><th>{{ t('models.importFingerprintFinish') }}</th>
            <th>{{ t('models.importFingerprintParsed') }}</th><th>{{ t('models.importFingerprintAccepted') }}</th>
            <th>{{ t('models.importFingerprintChars') }}</th><th>{{ t('models.importFingerprintTime') }}</th>
          </tr></thead>
          <tbody><tr v-for="(s, i) in r.samples" :key="i">
            <th scope="row">{{ i + 1 }}</th><td>{{ sampleState(s.state) }}</td><td>{{ s.status || '—' }}</td><td>{{ s.category ? t(`models.importFingerprintError_${s.category}`) : s.finish || '—' }}</td>
            <td>{{ s.parsed_numbers }} / {{ s.expected_count }}</td><td>{{ complete ? (s.accepted ? '✓' : '✗') : '—' }}</td>
            <td>{{ s.chars }}</td><td>{{ s.elapsed_ms }} ms</td>
          </tr></tbody>
        </table>
      </div>
    </details>
    <footer v-if="complete">{{ t('models.importFingerprintBank') }} · {{ displayResult.bank_built_at || '—' }}</footer>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ProviderModelFingerprint } from '../../api/models'

const props = defineProps<{ result?: ProviderModelFingerprint; pending?: boolean }>()
const { t } = useI18n()
const emptyResult = computed<ProviderModelFingerprint>(() => ({
  model: '',
  bank_built_at: '',
  elapsed_ms: 0,
  rounds: Array.from({ length: 2 }, (_, round) => ({
    round: round + 1,
    decision: 'running',
    prediction: '',
    probability: null,
    samples: Array.from({ length: 3 }, (_, index) => ({
      index: index + 1,
      state: 'waiting',
      status: 0,
      finish: '',
      parsed_numbers: 0,
      expected_count: 0,
      accepted: false,
      chars: 0,
      elapsed_ms: 0,
    })),
  })),
}))
const displayResult = computed(() => props.result ?? emptyResult.value)
const sampleState = (state?: string) => state === 'done'
  ? t('models.importFingerprintComplete')
  : state === 'running'
    ? t('models.importFingerprintSending')
    : t('models.importFingerprintWaiting')
const progress = computed(() => {
  const samples = displayResult.value.rounds.flatMap(r => r.samples)
  return {
    done: samples.filter(s => s.state === 'done').length,
    total: samples.length,
  }
})
const complete = computed(() => !!props.result && props.result.rounds.every(r => r.decision !== 'running'))
const elapsed = ref(0)
watch(complete, (finished, _, cleanup) => {
  if (finished) return
  const start = Date.now()
  elapsed.value = 0
  const tick = setInterval(() => { elapsed.value = Date.now() - start }, 1000)
  cleanup(() => clearInterval(tick))
}, { immediate: true })
const totals = computed(() => {
  const samples = displayResult.value.rounds.flatMap(r => r.samples)
  return {
    total: samples.length,
    accepted: samples.filter(s => s.accepted).length,
    numbers: samples.reduce((sum, s) => sum + s.parsed_numbers, 0),
  }
})
</script>

<style scoped>
.fingerprint { flex: 1 0 100%; min-width: 0; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
header, details { border-top: 1px solid var(--color-border-subtle); }
.round-progress { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 4px; padding: 0 0 var(--space-2); }
.segment { height: 5px; border-radius: 999px; background: var(--color-border-subtle); }
.segment.is-running { background: var(--color-primary); animation: pulse 1.1s ease-in-out infinite alternate; }
.segment.is-done { background: var(--color-success, #16845d); }
.segment.is-error, .sample-card.is-error .sample-indicator { background: var(--color-error, #bf3f43); }
.segment.is-running, .sample-card.is-running .sample-indicator { background: var(--color-primary, #2376cc); }
@media (prefers-reduced-motion: reduce) { .fingerprint .is-running, .fingerprint .is-running .sample-indicator { animation: none; } }
.sample-cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-2); padding: 0 0 var(--space-2); }
.sample-card { display: grid; grid-template-columns: 8px 1fr; align-items: center; gap: 4px var(--space-1); min-width: 0; padding: var(--space-2); border: 1px solid var(--color-border-subtle); border-radius: var(--radius-md); }
.sample-card strong { font-size: var(--font-size-sm); }
.sample-state, .sample-card small { grid-column: 2; }
.sample-card small { color: var(--color-text-secondary); overflow-wrap: anywhere; }
.sample-indicator { width: 7px; height: 7px; border-radius: 50%; background: var(--color-text-secondary); }
.sample-card.is-running .sample-indicator { background: var(--color-primary); animation: pulse 1.1s ease-in-out infinite alternate; }
.sample-card.is-done .sample-indicator { background: var(--color-success); }
@keyframes pulse { to { opacity: .35; } }
@media (max-width: 560px) { .sample-cards { grid-template-columns: 1fr; } }
header { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-2); padding-block: var(--space-2); }
header span:last-child { margin-inline-start: auto; }
summary { padding-block: var(--space-2); cursor: pointer; }
summary > * { margin-inline-start: var(--space-2); }
code { font-weight: 600; }
span, footer, th { color: var(--color-text-secondary); }
footer { margin-top: var(--space-1); }
.samples { max-width: 100%; overflow-x: auto; }
table { width: 100%; white-space: nowrap; border-collapse: collapse; }
th, td { padding: var(--space-1) var(--space-2); text-align: end; }
th { font-weight: 500; }
</style>
