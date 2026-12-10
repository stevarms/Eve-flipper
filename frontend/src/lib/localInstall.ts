import { getHostedAccess } from "@/lib/api";

// Some background work (price checks, EVE job syncs) is metered on hosted
// installs, so it only runs on its own locally. Asked once per page load;
// a failure counts as "not local" — the user can still click the button.
let localInstall: Promise<boolean> | null = null;

export function isLocalInstall(): Promise<boolean> {
  localInstall ??= getHostedAccess()
    .then((a) => !a.hosted)
    .catch(() => false);
  return localInstall;
}
