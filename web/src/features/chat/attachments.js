// File-attachment helpers and limits for the chat composer.
export const MAX_IMAGE = 25 * 1024 * 1024;
export const MAX_FILE = 2 * 1024 * 1024 * 1024;

export const isImage = (file) => file.type.startsWith("image/");

// clipboard images arrive nameless; give them a readable timestamped one
export function namedCopy(file) {
  if (file.name) return file;
  const ext = file.type.split("/")[1]?.replace(/\+xml$/, "") || "png";
  const iso = new Date(file.lastModified || Date.now()).toISOString();
  const stamp = iso.slice(0, 10).replaceAll("-", "") + "-" + iso.slice(11, 19).replaceAll(":", "");
  return new File([file], `pasted-${stamp}.${ext}`, { type: file.type });
}

export const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes("Files");
