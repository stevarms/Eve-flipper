import { useCallback, useEffect, useRef, useState } from "react";
import { AUTH_EXPIRED_EVENT, deleteAuthCharacter, getAuthStatus, getDesktopLoginUrl, getLoginUrl, getWebLoginUrl, invalidateOrderDeskCache, logout as apiLogout, selectAuthCharacter } from "./api";
import { trackClientTelemetry } from "./telemetry";
import type { AuthStatus } from "./types";

interface UseAuthReturn {
  authStatus: AuthStatus;
  loginPolling: boolean;
  handleLogin: () => Promise<void>;
  handleLogout: () => Promise<void>;
  handleSelectCharacter: (characterId: number) => Promise<void>;
  handleDeleteCharacter: (characterId: number) => Promise<void>;
  refreshAuthStatus: () => Promise<void>;
}

function normalizeAuthStatus(status: AuthStatus): AuthStatus {
  if (!status.logged_in) {
    return {
      ...status,
      logged_in: false,
      characters: [],
    };
  }

  const characters = [...(status.characters ?? [])];
  if (characters.length === 0 && status.character_id && status.character_name) {
    characters.push({
      character_id: status.character_id,
      character_name: status.character_name,
      active: true,
    });
  }

  return {
    ...status,
    characters,
  };
}

function authFingerprint(status: AuthStatus): string {
  const normalized = normalizeAuthStatus(status);
  const ids = (normalized.characters ?? []).map((c) => c.character_id).sort((a, b) => a - b);
  return JSON.stringify({
    logged_in: normalized.logged_in,
    character_id: normalized.character_id ?? null,
    auth_revision: normalized.auth_revision ?? 0,
    ids,
  });
}

/**
 * Manages EVE SSO authentication state, login polling (Wails desktop),
 * and logout.
 *
 * Call once at the top level of App — the hook fetches initial auth status
 * on mount and cleans up polling timers on unmount.
 */
export function useAuth(): UseAuthReturn {
  const [authStatus, setAuthStatus] = useState<AuthStatus>({ logged_in: false, characters: [] });
  const [loginPolling, setLoginPolling] = useState(false);

  const loginPollRef = useRef<ReturnType<typeof setInterval>>(undefined);
  const loginTimeoutRef = useRef<ReturnType<typeof setTimeout>>(undefined);

  // Fetch initial auth status on mount
  useEffect(() => {
    getAuthStatus().then((s) => setAuthStatus(normalizeAuthStatus(s))).catch(() => {});
  }, []);

  // A 401 from any request means the server no longer has this sign-in; re-read
  // status so the page stops showing a character it cannot act for. Throttled,
  // since one expiry tends to fail several requests at once.
  useEffect(() => {
    let last = 0;
    const onExpired = () => {
      const now = Date.now();
      if (now - last < 5_000) return;
      last = now;
      getAuthStatus()
        .then((s) => {
          invalidateOrderDeskCache();
          setAuthStatus(normalizeAuthStatus(s));
        })
        .catch(() => {});
    };
    window.addEventListener(AUTH_EXPIRED_EVENT, onExpired);
    return () => window.removeEventListener(AUTH_EXPIRED_EVENT, onExpired);
  }, []);

  // Cleanup login polling on unmount
  useEffect(() => {
    return () => {
      clearInterval(loginPollRef.current);
      clearTimeout(loginTimeoutRef.current);
    };
  }, []);

  // The order desk is cached per query string for a minute (see api.ts), and
  // "all characters" is one of those query strings. Anything that changes the
  // roster has to drop that cache or the Orders tab keeps listing a character
  // who is no longer signed in.
  const handleLogout = useCallback(async () => {
    await apiLogout();
    invalidateOrderDeskCache();
    setAuthStatus({ logged_in: false, characters: [] });
  }, []);

  const handleSelectCharacter = useCallback(async (characterId: number) => {
    const status = await selectAuthCharacter(characterId);
    invalidateOrderDeskCache();
    setAuthStatus(normalizeAuthStatus(status));
  }, []);

  const handleDeleteCharacter = useCallback(async (characterId: number) => {
    const status = await deleteAuthCharacter(characterId);
    invalidateOrderDeskCache();
    setAuthStatus(normalizeAuthStatus(status));
  }, []);

  const refreshAuthStatus = useCallback(async () => {
    const status = await getAuthStatus();
    setAuthStatus(normalizeAuthStatus(status));
  }, []);

  // Open EVE SSO login in system browser (Wails) or same window (web)
  const handleLogin = useCallback(async () => {
    trackClientTelemetry({ event_type: "auth_clicked", module: "auth", properties: { source: "login_button" } });
    // Instant visual feedback — the polling spinner should be visible from
    // the moment the button is clicked, not two round-trips later. Users
    // reported the "login with EVE" button feeling unresponsive; most of
    // that perceived delay was the async URL fetch blocking the button's
    // "waiting" state from ever rendering.
    setLoginPolling(true);
    const baseline = normalizeAuthStatus(authStatus);
    const baselineFingerprint = authFingerprint(baseline);
    const wasLoggedIn = baseline.logged_in;
    const baseUrl = getLoginUrl();
    const runtime = window as unknown as {
      runtime?: { BrowserOpenURL?: (url: string) => void };
    };
    const isWails = typeof runtime.runtime?.BrowserOpenURL === "function";
    if (isWails) {
      // Prefer the state-bound URL from /api/auth/login?mode=json when it
      // returns quickly — that path pre-binds the SSO state to this app's
      // user scope so the polling below will actually detect completion.
      // But cap the wait: if the round-trip is slow (SQLite cold page-in,
      // Windows loopback stall, telemetry ordering), fall back to opening
      // the raw /api/auth/login?desktop=1 URL. The server still binds
      // state on that path via the browser hop; the risk is that the
      // browser's user-scope may differ from the app's, but for
      // personal-use desktop that's normally the same identity anyway.
      const fetchUrl = getDesktopLoginUrl().catch(() => `${baseUrl}?desktop=1`);
      const timeoutUrl = new Promise<string>((resolve) => {
        window.setTimeout(() => resolve(`${baseUrl}?desktop=1`), 350);
      });
      let url = "";
      try {
        url = await Promise.race([fetchUrl, timeoutUrl]);
      } catch {
        url = `${baseUrl}?desktop=1`;
      }
      try {
        runtime.runtime?.BrowserOpenURL?.(url);
      } catch {
        // Fallback if opener bridge fails
        window.open(url, "_blank", "noopener,noreferrer");
      }
    } else {
      // In regular browser: fetch the login URL via apiFetch first so that
      // the signed local user cookie is set and the OAuth state entry is
      // bound to the correct user ID. Then navigate the window to EVE SSO.
      // This prevents the race condition where the cookie is not yet set
      // when the browser navigates to /api/auth/login directly.
      let url = baseUrl;
      try {
        url = await getWebLoginUrl();
      } catch {
        // fallback: navigate directly (legacy behaviour)
      }
      window.location.href = url;
      return;
    }
    // Start polling for auth completion (desktop only)
    // Clear any previous polling first
    clearInterval(loginPollRef.current);
    clearTimeout(loginTimeoutRef.current);

    setLoginPolling(true);
    loginPollRef.current = setInterval(async () => {
      try {
        const status = normalizeAuthStatus(await getAuthStatus());
        const changed = authFingerprint(status) !== baselineFingerprint;
        if (status.logged_in && (!wasLoggedIn || changed)) {
          clearInterval(loginPollRef.current);
          clearTimeout(loginTimeoutRef.current);
          // A new character joined the roster: see the order desk note above.
          invalidateOrderDeskCache();
          setAuthStatus(normalizeAuthStatus(status));
          setLoginPolling(false);
        }
      } catch {
        // ignore, keep polling
      }
    }, 2000);
    // Stop polling after 5 minutes
    loginTimeoutRef.current = setTimeout(() => {
      clearInterval(loginPollRef.current);
      setLoginPolling(false);
    }, 5 * 60 * 1000);
  }, [authStatus]);

  return {
    authStatus,
    loginPolling,
    handleLogin,
    handleLogout,
    handleSelectCharacter,
    handleDeleteCharacter,
    refreshAuthStatus,
  };
}
