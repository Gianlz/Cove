import { IconX } from "../../components/icons";
import Modal from "../../components/Modal";
import InviteForm from "./InviteForm";

export default function InviteDialog({ onAddFriend, onClose }) {
  return (
    <Modal label="Invite a friend" onClose={onClose} className="w-full max-w-lg">
      <div className="p-6">
        <div className="mb-6 flex items-center justify-between">
          <h2 className="font-ui text-lg font-bold text-ink">Invite a friend</h2>
          <button onClick={onClose} aria-label="Close" className="icon-btn">
            <IconX className="h-4 w-4" />
          </button>
        </div>
        <InviteForm onAddFriend={onAddFriend} />
      </div>
    </Modal>
  );
}
