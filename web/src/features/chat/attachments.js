// File-attachment helpers and limits for the chat composer.
export const MAX_IMAGE = 25 * 1024 * 1024;
export const MAX_FILE = 2 * 1024 * 1024 * 1024;

export const isImage = (file) => file.type.startsWith("image/");
export const isVideo = (file) => file.type.startsWith("video/");

const IMAGES = ["image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp", "image/x-icon"];
const VIDEOS = ["video/mp4", "video/webm", "video/quicktime", "video/ogg"];
const AUDIO = ["audio/mpeg", "audio/mp4", "audio/aac", "audio/wave", "audio/ogg", "audio/flac", "audio/aiff"];

// How the chat shows a stored file, from the type the server detected. Image,
// video, audio and PDF types must also be in inlineMIME (internal/node/mime.go).
export function mediaKind(mime = "") {
  if (IMAGES.includes(mime)) return "image";
  if (VIDEOS.includes(mime)) return "video";
  if (AUDIO.includes(mime)) return "audio";
  if (mime === "application/pdf") return "pdf";
  if (mime.startsWith("text/")) return "text";
  return "file";
}

// some browsers have no PDF viewer and would download the file instead
export const canPreview = (kind) => kind === "text" || (kind === "pdf" && navigator.pdfViewerEnabled !== false);

export function fmtSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(1)} GB`;
}

// clipboard images arrive nameless; give them a readable timestamped one
export function namedCopy(file) {
  if (file.name) return file;
  const ext = file.type.split("/")[1]?.replace(/\+xml$/, "") || "png";
  const iso = new Date(file.lastModified || Date.now()).toISOString();
  const stamp = iso.slice(0, 10).replaceAll("-", "") + "-" + iso.slice(11, 19).replaceAll(":", "");
  return new File([file], `pasted-${stamp}.${ext}`, { type: file.type });
}

export const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes("Files");
