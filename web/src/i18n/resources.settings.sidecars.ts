// The local model sidecars' status lines in the Backends pane (SidecarStatus.tsx): Aura stops
// a sidecar's container while the cockpit routes its backend to the cloud.

export const sidecarsEn = {
  label: 'Local model containers',
  line: '{{backend}}: {{route}} — {{state}}',
  backend: { stt: 'STT', tts: 'TTS' },
  route: { local: 'local', cloud: 'cloud' },
  state: {
    running: 'running',
    stopped: 'local container stopped',
    starting: 'starting',
    unhealthy: 'running, not ready yet',
    start_failed: 'did not start (restart Aura to try again)',
    missing: 'container missing',
    unknown: 'state unknown',
  },
} as const;

export const sidecarsIt = {
  label: 'Container dei modelli locali',
  line: '{{backend}}: {{route}} — {{state}}',
  backend: { stt: 'STT', tts: 'TTS' },
  route: { local: 'locale', cloud: 'cloud' },
  state: {
    running: 'attivo',
    stopped: 'container locale spento',
    starting: 'avvio in corso',
    unhealthy: 'attivo, non ancora pronto',
    start_failed: 'non partito (riavvia Aura per riprovare)',
    missing: 'container assente',
    unknown: 'stato sconosciuto',
  },
} as const;
