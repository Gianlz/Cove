export default function UpdateNotice({ update, actionError, pending, oldVersion, onAction }) {
  if (!update || (!update.available && !update.error && !oldVersion)) return null;

  const { phase, available, installed, downloaded, size, error } = update;
  const label = {
    available: size ? "Update available" : "No download for this platform",
    downloading: "Downloading update",
    verifying: "Verifying download",
    ready: "Verified. Cove must stop to install the update.",
    installing: update.automatic
      ? "Installing update. Cove will restart automatically."
      : "Installing update. Start Cove again after the installer finishes.",
    error: "Update failed",
  }[phase];

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-card px-4 py-2 text-sm text-txt">
      <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-1">
        {available && <span>Cove {installed} → {available}</span>}
        {label && <span>{label}</span>}
        {phase === "downloading" && (
          <progress aria-label="Update download progress" value={downloaded || 0} max={size} />
        )}
        {(actionError || error) && <span className="text-bad">{actionError || error}</span>}
        {oldVersion && <span>Cove {installed} is running. Reload to use the updated interface.</span>}
      </div>
      <div className="flex gap-2">
        {size > 0 && (phase === "available" || phase === "error" || phase === "ready") && (
          <button
            type="button"
            disabled={pending}
            className="rounded-lg border border-line bg-pop px-3 py-1 disabled:opacity-50"
            onClick={() => onAction(phase === "ready" ? "install" : "download")}
          >
            {phase === "ready" ? "Install and stop Cove" : phase === "error" ? "Retry download" : "Download update"}
          </button>
        )}
        {oldVersion && (
          <button type="button" className="rounded-lg border border-line bg-pop px-3 py-1" onClick={() => location.reload()}>
            Reload
          </button>
        )}
      </div>
    </div>
  );
}
