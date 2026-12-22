// Hidden « remise à zéro » of the whole database (administrator only), opened
// by typing « radex remise a zero » in the global search. The backend checks
// everything again (admin session, password, phrase, sync group, snapshot
// first); this dialog only asks for the password and the exact phrase.
import { useState, type FormEvent } from "react";
import { ResetDatabaseToZero } from "../wailsjs/go/main/App";
import { pt } from "./command-palette/palette-messages";
import { BusyButton, Input } from "./form-controls";
import { useFormValidation } from "./form-validation";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import "./reset-database-dialog.css";

/** Same text as ResetConfirmPhrase (app_reset.go). */
export const RESET_CONFIRM_PHRASE = "EFFACER TOUTES LES DONNÉES";

function phraseMatches(value: string) {
  return value.normalize("NFC").trim() === RESET_CONFIRM_PHRASE;
}

export default function ResetDatabaseDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [phrase, setPhrase] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const ready = password !== "" && phraseMatches(phrase);
  const form = useFormValidation();

  function close() {
    if (!busy) onClose();
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!form.validate() || !ready || busy) return;
    setBusy(true);
    setError("");
    try {
      await ResetDatabaseToZero(password, phrase.normalize("NFC").trim());
      onDone();
    } catch (caught) {
      setError(translateError(caught));
      setBusy(false);
    }
  }

  return (
    <div className="backdrop reset-backdrop" onMouseDown={close}>
      <form
        ref={form.ref}
        noValidate
        className="dialog compact reset-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby="reset-dialog-title"
        onSubmit={submit}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="dialog-head">
          <div>
            <h2 id="reset-dialog-title">{pt("reset.title")}</h2>
          </div>
          <button type="button" onClick={close} disabled={busy} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <div className="reset-danger" role="alert">
          <strong>{pt("reset.warning")}</strong>
          <span>{pt("reset.snapshot")}</span>
        </div>
        <div className="reset-fields">
          <Input name="password" label={pt("reset.password")} type="password" value={password} set={setPassword} disabled={busy} required error={form.errors.password} />
          <Input name="phrase" label={pt("reset.phrase", { phrase: RESET_CONFIRM_PHRASE })} value={phrase} set={setPhrase} disabled={busy} required error={form.errors.phrase} />
        </div>
        {error && <div className="form-error dialog-error">{error}</div>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close} disabled={busy}>
            {t("common.cancel")}
          </button>
          <BusyButton type="submit" className="button danger" busy={busy} busyText={pt("reset.busy")} disabled={!ready}>
            {pt("reset.submit")}
          </BusyButton>
        </div>
      </form>
    </div>
  );
}
