import { useState } from "react";
import { IconHash } from "../../components/icons";
import Modal from "../../components/Modal";

// Names are lowercase letters, numbers and dashes, so typing fixes itself.
const clean = (name) =>
  name
    .toLowerCase()
    .replace(/[\s_]+/g, "-")
    .replace(/[^a-z0-9-]/g, "");

export default function CreateChannel({ onCreate, onClose }) {
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await onCreate(name);
      onClose();
    } catch (err) {
      setError(err.message);
      setBusy(false);
    }
  }

  return (
    <Modal label="Create a channel" onClose={onClose} className="w-full max-w-md">
      <form onSubmit={submit} className="grid gap-5 p-6">
        <div>
          <h2 className="font-ui text-lg font-bold text-ink">Create a channel</h2>
          <p className="mt-1 text-sm text-soft">All your friends can see it and write in it.</p>
        </div>
        <div>
          <label htmlFor="channel-name" className="label">
            Name
          </label>
          <div className="relative mt-2">
            <IconHash className="absolute left-3 top-3 h-4 w-4 text-soft" />
            <input
              id="channel-name"
              data-autofocus
              value={name}
              onChange={(e) => setName(clean(e.target.value))}
              placeholder="weekend-plans"
              maxLength={32}
              autoComplete="off"
              className="input pl-9"
            />
          </div>
        </div>
        {error && (
          <p role="alert" className="notice">
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="btn">
            Cancel
          </button>
          <button type="submit" disabled={busy || name.length < 2} className="btn btn-main">
            {busy ? "Creating…" : "Create channel"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
