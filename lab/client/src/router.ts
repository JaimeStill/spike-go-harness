// The app's router, which main makes and every view reads, as the config is.

import type { Router } from "@standards-lab/web-app-sdk/router.js";

let current: Router | undefined;

/** Sets the router every view reads; main calls it before the router starts. */
export function useRouter(router: Router): void {
  current = router;
}

/** The router main set; throws when a view mounts before useRouter was called. */
export function appRouter(): Router {
  if (!current) throw new Error("useRouter wasn't called before a view mounted");
  return current;
}
