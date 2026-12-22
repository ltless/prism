// Timeline, Recent and Favorite are Library modes, not separate destinations.
const LIBRARY_MODE_VIEWS = new Set(["timeline", "recent", "favorite", "places"]);

/** Whether a sidebar nav item points at the view currently on screen. */
export function isNavActive({
  itemPath,
  pathname,
  viewParam,
  activeFolderId,
}: {
  itemPath: string;
  pathname: string;
  viewParam: string | null;
  activeFolderId: string | null;
}): boolean {
  const itemView = itemPath.split("v=")[1];
  if (itemView) return pathname === itemPath.split("?")[0] && viewParam === itemView;
  // Library stays lit for its in-page modes, but not inside a folder or an
  // unknown query view.
  if (itemPath === "/dashboard" && pathname === "/dashboard") {
    if (activeFolderId) return false;
    return !viewParam || LIBRARY_MODE_VIEWS.has(viewParam);
  }
  return pathname === itemPath && !activeFolderId && !viewParam;
}