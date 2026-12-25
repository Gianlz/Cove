// Per-user audio/video, sound and notification preferences, persisted in localStorage.
const KEY = "cove.settings.v1";

export const DEFAULTS = {
  notifications: false, // browser notifications for new messages
  memberList: true, // show who is online beside a channel
  messageSound: true, // chime for a new message in a chat you aren't looking at
  micId: "", // "" = system default
  avoidBluetoothMic: true, // with the default mic: skip a Bluetooth headset's, it ruins its sound
  camId: "",
  speakerId: "", // "" = system default output
  threshold: 0.02, // RMS that trips the green talking ring
  noiseSuppression: true,
  echoCancellation: true,
  autoGainControl: false,
  welcomeSound: true, // play bear.mp3 each time the page loads
  callSounds: true, // chime when you or someone else joins or leaves your call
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

// Per-peer call volume (peer id -> 0..2, 1 = 100%). Its own key so the
// settings object stays a fixed shape.
const VOL_KEY = "cove.volumes.v1";

export function loadVolumes() {
  try {
    return JSON.parse(localStorage.getItem(VOL_KEY) || "{}");
  } catch {
    return {};
  }
}

export function saveVolumes(v) {
  try {
    localStorage.setItem(VOL_KEY, JSON.stringify(v));
  } catch {
    // private mode etc. — volumes just won't persist
  }
}
