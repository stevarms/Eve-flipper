import { useEffect, useState } from "react";
import { Lock, RotateCcw } from "lucide-react";
import { Modal } from "./Modal";
import { resetSecurityVault, unlockSecurityVault, updateConfig } from "../lib/api";
import { browserEsiUiDisabled, setBrowserEsiUiDisabled } from "../lib/browserEsiUi";
import type { AuthStatus } from "../lib/types";

/* The server sets up the standard (machine-protected) vault on its own, so
 * there is no vault choice any more. This modal only appears for a private
 * vault made by an older build, which still has to be unlocked after start. */

type SecurityVaultModalProps = {
  authStatus: AuthStatus;
  onRefresh: () => Promise<void>;
};

export function SecurityVaultModal({ authStatus, onRefresh }: SecurityVaultModalProps) {
  const vault = authStatus.security_vault;
  const [passphrase, setPassphrase] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [resetConfirm, setResetConfirm] = useState("");
  const [showReset, setShowReset] = useState(false);

  const open = Boolean(vault?.available && vault.private_unlock_required);
  if (!open) return null;

  const run = async (action: () => Promise<void>) => {
    setBusy(true);
    setMessage("");
    try {
      await action();
    } catch (err) {
      setMessage(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const unlock = () =>
    run(async () => {
      await unlockSecurityVault(passphrase);
      setPassphrase("");
      await onRefresh();
    });

  const reset = () =>
    run(async () => {
      await resetSecurityVault(true);
      setResetConfirm("");
      setShowReset(false);
      await onRefresh();
    });

  return (
    <Modal open={open} onClose={() => {}} title="Unlock private vault" width="max-w-lg" closeOnBackdrop={false} showClose={false}>
      <div className="space-y-4 p-5 text-sm text-fg">
        <p className="text-fg-tertiary">Enter your vault passphrase to decrypt the stored EVE logins for this session.</p>
        <div className="flex gap-2">
          <input
            type="password"
            value={passphrase}
            onChange={(e) => setPassphrase(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter" && passphrase) void unlock(); }}
            aria-label="Vault passphrase"
            className="flex-1 rounded-md border border-eve-border bg-surface-0 px-3 py-2 text-fg outline-none focus:border-eve-accent"
            autoFocus
          />
          <button
            type="button"
            disabled={busy || passphrase.length === 0}
            onClick={unlock}
            className="inline-flex items-center gap-2 rounded-md bg-eve-accent px-4 py-2 font-semibold text-eve-on-accent disabled:opacity-50"
          >
            <Lock className="h-4 w-4" />
            {busy ? "…" : "Unlock"}
          </button>
        </div>
        {message && <div className="text-loss">{message}</div>}
        <details open={showReset} onToggle={(e) => setShowReset((e.target as HTMLDetailsElement).open)}>
          <summary className="cursor-pointer text-xs text-fg-tertiary">Lost the passphrase?</summary>
          <div className="mt-2 space-y-2 text-xs text-fg-tertiary">
            <p>Resetting deletes the encrypted logins; you then log in with EVE again. The old data cannot be recovered.</p>
            <div className="flex gap-2">
              <input
                value={resetConfirm}
                onChange={(e) => setResetConfirm(e.target.value)}
                placeholder="Type RESET"
                className="flex-1 rounded-md border border-eve-border bg-surface-0 px-3 py-1.5 text-fg outline-none"
              />
              <button
                type="button"
                disabled={busy || resetConfirm !== "RESET"}
                onClick={reset}
                className="inline-flex items-center gap-1.5 rounded-md border border-loss/60 px-3 py-1.5 text-loss disabled:opacity-50"
              >
                <RotateCcw className="h-3.5 w-3.5" />
                Reset
              </button>
            </div>
          </div>
        </details>
      </div>
    </Modal>
  );
}

/** Settings row for the in-game action buttons' token handling (moved here
 *  from the old vault setup dialog). */
export function BrowserEsiSetting() {
  const [disabled, setDisabled] = useState(browserEsiUiDisabled());
  // An opt-out saved before the server enforced it lives only in this
  // browser: hand it to the server once so the token endpoint refuses too.
  useEffect(() => {
    if (browserEsiUiDisabled()) void updateConfig({ browser_esi_tokens_disabled: true }).catch(() => {});
  }, []);
  return (
    <section className="rounded-lg bg-surface-1 p-4">
      <label className="flex items-start gap-3">
        <input
          type="checkbox"
          className="mt-0.5 h-4 w-4 accent-eve-accent"
          checked={disabled}
          onChange={(e) => {
            const off = e.target.checked;
            setBrowserEsiUiDisabled(off);
            setDisabled(off);
            // The server enforces it too: with this on, the token endpoint
            // refuses even a request the page did not mean to make.
            void updateConfig({ browser_esi_tokens_disabled: off }).catch(() => {});
          }}
        />
        <span>
          <span className="block text-sm text-fg">Keep ESI tokens out of the browser</span>
          <span
            className="mt-1 block text-xs text-fg-tertiary"
            title="By default the browser calls ESI itself for the in-game buttons (open market, set waypoint, open contract), so they reach your game client even when EVE Flipper runs on a server. The access token sits in browser memory briefly; the refresh token never leaves the server."
          >
            In-game buttons then go through the server, which only works when it shares your game client's IP (a local install, not Vanguard).
          </span>
        </span>
      </label>
    </section>
  );
}
