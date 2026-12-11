// Shared audio helpers used by the call panel and the settings view.

// RMS volume (0..1) of an analyser's current time-domain frame
export function level(a) {
  a.an.getByteTimeDomainData(a.buf);
  let sum = 0;
  for (let i = 0; i < a.buf.length; i++) {
    const v = (a.buf[i] - 128) / 128;
    sum += v * v;
  }
  return Math.sqrt(sum / a.buf.length);
}

// Mic constraints from user settings. "ideal" deviceId falls back to the
// system default if the chosen device disappears.
export function micConstraints(s) {
  return {
    deviceId: s.micId ? { ideal: s.micId } : undefined,
    noiseSuppression: s.noiseSuppression,
    echoCancellation: s.echoCancellation,
    autoGainControl: s.autoGainControl,
  };
}
