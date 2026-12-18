// Short synthesized chimes for call presence. Your own join/leave are
// three-note runs, other participants' are softer two-note ones; joining
// rises and leaving falls.
import { loadSettings } from "./settings";

const SOUNDS = {
  selfJoin: { notes: [523.25, 659.25, 783.99], gain: 0.12 },
  selfLeave: { notes: [783.99, 659.25, 523.25], gain: 0.12 },
  peerJoin: { notes: [659.25, 987.77], gain: 0.08 },
  peerLeave: { notes: [659.25, 440], gain: 0.08 },
};
const STEP = 0.085; // seconds between note onsets
const TAIL = 0.22; // seconds each note takes to fade out

// Separate from the call's own AudioContext, which is closed when the call
// panel unmounts, i.e. right when the leave sound has to play.
let ctx = null;
let sink = "";
let idleTimer;

export async function playCallSound(name) {
  const settings = loadSettings();
  if (!settings.callSounds || !window.AudioContext) return;
  const { notes, gain } = SOUNDS[name];
  const requested = performance.now();
  try {
    ctx ||= new AudioContext();
    clearTimeout(idleTimer);
    if (ctx.setSinkId && settings.speakerId !== sink) {
      sink = settings.speakerId;
      await ctx.setSinkId(sink).catch(() => {});
    }
    await ctx.resume();
    // resume() stays pending while autoplay is blocked; a late chime is noise
    if (ctx.state !== "running" || performance.now() - requested > 1500) return;

    const t0 = ctx.currentTime + 0.02;
    notes.forEach((freq, i) => {
      const at = t0 + i * STEP;
      const osc = ctx.createOscillator();
      const env = ctx.createGain();
      osc.frequency.value = freq;
      env.gain.setValueAtTime(0, at);
      env.gain.linearRampToValueAtTime(gain, at + 0.012);
      env.gain.exponentialRampToValueAtTime(0.0001, at + TAIL);
      osc.connect(env);
      env.connect(ctx.destination);
      osc.onended = () => env.disconnect();
      osc.start(at);
      osc.stop(at + TAIL);
    });
  } catch (e) {
    console.warn("call sound failed:", e.message);
  } finally {
    // don't hold the output device open between chimes
    clearTimeout(idleTimer);
    idleTimer = setTimeout(() => ctx?.suspend().catch(() => {}), 2000);
  }
}
