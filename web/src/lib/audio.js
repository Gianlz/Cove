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

// A Bluetooth headset can't play full-quality sound while its own microphone
// is open: it drops to phone-call quality. So unless you picked a microphone,
// a Bluetooth default is swapped for the computer's own.
//
// Browsers don't say how a device is connected. Chrome adds "(Bluetooth)" to
// the name; elsewhere all we have is the product name.
const BLUETOOTH =
  /bluetooth|hands-?free|bluez|airpods|\bbuds|earbuds|soundcore|\bbeats\b|\bbose\b|\bwh-\d|\bwf-\d|\bjbl\b|jabra|sennheiser momentum/i;
const BUILT_IN = /built-?in|macbook|imac|internal|integrad|interno|microphone array/i;

export const isBluetooth = (label) => BLUETOOTH.test(label || "");

// The computer's microphone found last time. Firefox hides device names until
// a microphone is open, which is too late to avoid opening the wrong one.
const COMPUTER_MIC_KEY = "cove.computermic.v1";

function rememberComputerMic(id) {
  try {
    if (id) localStorage.setItem(COMPUTER_MIC_KEY, id);
    else localStorage.removeItem(COMPUTER_MIC_KEY);
  } catch {
    // private mode etc. — looked up again next time
  }
}

function recallComputerMic() {
  try {
    return localStorage.getItem(COMPUTER_MIC_KEY) || "";
  } catch {
    return "";
  }
}

const listMics = async () =>
  (await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === "audioinput" && d.deviceId);

const findComputerMic = (mics) =>
  mics.find((d) => d.deviceId !== "default" && BUILT_IN.test(d.label) && !isBluetooth(d.label))?.deviceId || "";

// Opens the microphone chosen in settings, or the system default with the
// Bluetooth swap above. Rejects like getUserMedia.
export async function openMic(settings) {
  const open = (micId) => navigator.mediaDevices.getUserMedia({ audio: micConstraints({ ...settings, micId }) });
  if (settings.micId || !settings.avoidBluetoothMic) return open(settings.micId);

  const known = await listMics().catch(() => []);
  let instead = "";
  if (known.some((d) => d.label)) {
    // the default comes first: Chrome lists it as "default", others by order
    if (isBluetooth(known[0].label)) instead = findComputerMic(known);
  } else {
    instead = recallComputerMic();
  }

  const stream = await open(instead);
  const mics = await listMics().catch(() => []); // names are visible now
  if (instead) {
    // no headset any more: go back to the real default next time
    if (mics.some((d) => d.label) && !mics.some((d) => isBluetooth(d.label))) rememberComputerMic("");
    else rememberComputerMic(instead);
    return stream;
  }
  if (!isBluetooth(stream.getAudioTracks()[0]?.label)) return stream;
  const computer = findComputerMic(mics);
  if (!computer) return stream;
  rememberComputerMic(computer);
  stream.getTracks().forEach((t) => t.stop());
  return open(computer).catch(() => open(""));
}
