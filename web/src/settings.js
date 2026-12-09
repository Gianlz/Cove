// Per-user audio/video preferences, persisted in localStorage.
const KEY = "cove.settings.v1";

export const DEFAULTS = {
  micId: "", // "" = system default
  camId: "",
  threshold: 0.02, // RMS that trips the green talking ring
  noiseSuppression: true,
  echoCancellation: true,
  autoGainControl: false,
};

export function loadSettings() {
  try {
    return { ...DEFAULTS, ...JSON.parse(localStorage.getItem(KEY) || "{}") };
  } catch {
    return { ...DEFAULTS };
  }
}

export function saveSettings(s) {
  try {
    localStorage.setItem(KEY, JSON.stringify(s));
  } catch {
    // private mode etc. — settings just won't persist
  }
}