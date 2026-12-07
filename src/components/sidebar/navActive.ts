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
  // Plain paths (Library) must not light up inside a folder or a view.
  return pathname === itemPath && !activeFolderId && !viewParam;
}