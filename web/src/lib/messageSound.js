// A short two-note chime for a new message in a chat you aren't looking at.
import { loadSettings } from "./settings";

const NOTES = [880, 1318.5];
const GAIN = 0.1;
const STEP = 0.09; // seconds between note onsets
const TAIL = 0.2; // seconds each note takes to fade out
const MIN_GAP_MS = 1500; // a burst of messages chimes once

let ctx = null;
let sink = "";
let idleTimer;
let lastPlayed = 0;

export async function playMessageSound() {
  const now = performance.now();
  if (now - lastPlayed < MIN_GAP_MS || !window.AudioContext) return;
  lastPlayed = now;
  const settings = loadSettings();
  try {
    ctx ||= new AudioContext();
    clearTimeout(idleTimer);
    if (ctx.setSinkId && settings.speakerId !== sink) {
      sink = settings.speakerId;
      await ctx.setSinkId(sink).catch(() => {});
    }
    await ctx.resume();
    // resume() stays pending while autoplay is blocked; a late chime is noise
    if (ctx.state !== "running" || performance.now() - now > 1500) return;

    const t0 = ctx.currentTime + 0.02;
    NOTES.forEach((freq, i) => {
      const at = t0 + i * STEP;
      const osc = ctx.createOscillator();
      const env = ctx.createGain();
      osc.frequency.value = freq;
      env.gain.setValueAtTime(0, at);
      env.gain.linearRampToValueAtTime(GAIN, at + 0.01);
      env.gain.exponentialRampToValueAtTime(0.0001, at + TAIL);
      osc.connect(env);
      env.connect(ctx.destination);
      osc.onended = () => env.disconnect();
      osc.start(at);
      osc.stop(at + TAIL);
    });
  } catch (e) {
    console.warn("message sound failed:", e.message);
  } finally {
    // don't hold the output device open between chimes
    clearTimeout(idleTimer);
    idleTimer = setTimeout(() => ctx?.suspend().catch(() => {}), 2000);
  }
}
